package dhcp

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// LinkAdmin brings a backup interface up and applies or inspects IPv4 state.
type LinkAdmin interface {
	Inspect(iface string) (LinkView, error)
	BringUp(iface string) error
	HardwareAddr(iface string) ([]byte, error)
	ApplyLease(iface, primary string, lease Lease, metric int) error
}

// Dialer opens a DHCP transport bound to iface.
type Dialer interface {
	Dial(iface string) (Transport, error)
}

// Maintainer keeps one backup interface addressed while Auto-DHCP is enabled.
type Maintainer struct {
	Admin  LinkAdmin
	Dialer Dialer
	Log    *slog.Logger
	Now    func() time.Time

	mu           sync.Mutex
	cancel       context.CancelFunc
	iface        string
	primary      string
	metric       int
	managed      bool
	lease        Lease
	running      bool
	managedByOS  func(string) bool
	leaseApplied func(string, Lease)
	skipReason   string
}

// SetLeaseApplied notifies the daemon after a lease address is applied.
// The daemon route guard installs any default route.
func (m *Maintainer) SetLeaseApplied(fn func(string, Lease)) {
	m.mu.Lock()
	m.leaseApplied = fn
	m.mu.Unlock()
}

// SetManagedByOS skips Auto-DHCP when another OS manager already owns iface.
func (m *Maintainer) SetManagedByOS(fn func(string) bool) {
	m.mu.Lock()
	m.managedByOS = fn
	m.mu.Unlock()
}

func (m *Maintainer) osManaged(iface string) bool {
	m.mu.Lock()
	fn := m.managedByOS
	m.mu.Unlock()
	return fn != nil && fn(iface)
}

func (m *Maintainer) log() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}
	return slog.Default()
}

func (m *Maintainer) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Managed reports whether this process currently owns the backup lease.
func (m *Maintainer) Managed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.managed
}

// Stop ends DHCP management and renewal immediately.
func (m *Maintainer) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.iface = ""
	m.running = false
	m.managed = false
	m.lease = Lease{}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Ensure starts or refreshes management of iface. It never blocks on DHCP.
func (m *Maintainer) Ensure(iface, primary string, metric int) {
	if err := CanManage(iface, primary); err != nil {
		m.Stop()
		return
	}
	if metric <= 0 {
		metric = SafeBackupMetric(100, 500)
	}

	m.mu.Lock()
	if m.running && m.iface == iface && m.primary == primary && m.metric == metric {
		m.mu.Unlock()
		return
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.iface = iface
	m.primary = primary
	m.metric = metric
	m.running = true
	m.managed = false
	m.mu.Unlock()

	go m.loop(ctx, iface, primary, metric)
}

func (m *Maintainer) loop(ctx context.Context, iface, primary string, metric int) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	m.tick(ctx, iface, primary, metric)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.tick(ctx, iface, primary, metric)
		}
	}
}

func (m *Maintainer) tick(ctx context.Context, iface, primary string, metric int) {
	if ctx.Err() != nil {
		return
	}
	if err := CanManage(iface, primary); err != nil {
		m.logSkip(iface, err.Error())
		return
	}
	if m.osManaged(iface) {
		m.logSkip(iface, "interface already managed")
		m.setManaged(false, Lease{})
		return
	}
	if m.Admin == nil {
		return
	}
	view, err := m.Admin.Inspect(iface)
	if err != nil {
		m.log().Debug("auto-dhcp inspect failed", "iface", iface, "err", err)
		return
	}
	if !view.Exists {
		m.logSkip(iface, "interface does not exist")
		m.setManaged(false, Lease{})
		return
	}
	// No carrier means the cable or phone is absent. Do not bring the NIC
	// up and do not send DHCPDiscover into a dead link, even if the NIC is
	// administratively up.
	if !view.Carrier {
		m.logSkip(iface, "interface has no carrier")
		m.setManaged(false, Lease{})
		return
	}
	if !view.Up {
		if err := m.Admin.BringUp(iface); err != nil {
			m.log().Warn("auto-dhcp failed to bring link up", "iface", iface, "err", err)
			return
		}
		view, err = m.Admin.Inspect(iface)
		if err != nil {
			return
		}
	}

	m.mu.Lock()
	managed := m.managed
	lease := m.lease
	m.mu.Unlock()

	if AlreadyConfigured(view) && !managed {
		// NetworkManager, dhcpcd, or another client already owns this link.
		m.logSkip(iface, "interface already has an address and default route")
		return
	}
	m.logSkip(iface, "")
	if managed && !lease.RenewDue(m.now()) && view.HasIPv4 && view.HasDefaultRoute {
		return
	}
	if err := m.obtainAndApply(ctx, iface, primary, metric, lease, managed); err != nil {
		m.log().Warn("auto-dhcp lease failed", "iface", iface, "err", err)
	}
}

func (m *Maintainer) obtainAndApply(ctx context.Context, iface, primary string, metric int, current Lease, managed bool) error {
	if m.Dialer == nil {
		return nil
	}
	mac, err := m.Admin.HardwareAddr(iface)
	if err != nil {
		return err
	}
	tr, err := m.Dialer.Dial(iface)
	if err != nil {
		return err
	}
	defer tr.Close()

	client := &Client{MAC: mac, Transport: tr, Now: m.Now}
	var lease Lease
	if managed && current.IP != nil && !current.Expired(m.now()) {
		lease, err = client.Renew(ctx, current)
		if err != nil {
			lease, err = client.Acquire(ctx)
		}
	} else {
		lease, err = client.Acquire(ctx)
	}
	if err != nil {
		return err
	}

	view, err := m.Admin.Inspect(iface)
	if err != nil {
		return err
	}
	if AlreadyConfigured(view) && !managed {
		return nil
	}
	if err := CanManage(iface, primary); err != nil {
		return err
	}
	if view.Exists && view.HasIPv4 && view.HasDefaultRoute && !managed {
		return nil
	}
	if err := m.Admin.ApplyLease(iface, primary, lease, metric); err != nil {
		return err
	}
	m.setManaged(true, lease)
	m.mu.Lock()
	hook := m.leaseApplied
	m.mu.Unlock()
	if hook != nil {
		hook(iface, lease)
	}
	gw := ""
	if lease.Gateway != nil {
		gw = lease.Gateway.String()
	}
	m.log().Info("auto-dhcp lease applied", "iface", iface, "address", lease.IP.String(), "gateway", gw, "metric", metric)
	return nil
}

func (m *Maintainer) logSkip(iface, reason string) {
	m.mu.Lock()
	prev := m.skipReason
	m.skipReason = reason
	m.mu.Unlock()
	if reason == "" || reason == prev {
		return
	}
	m.log().Info("dhcp skipped", "iface", iface, "reason", reason)
}

func (m *Maintainer) setManaged(managed bool, lease Lease) {
	m.mu.Lock()
	m.managed = managed
	m.lease = lease
	m.mu.Unlock()
}
