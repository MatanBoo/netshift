package daemon

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/route"
)

func (d *Daemon) desktopProfileLocked() bool {
	path := d.cfgPath
	if path == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(filepath.Dir(path), "desktop-profile"))
	return err == nil
}

func (d *Daemon) applyDesktopProfile() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.desktopProfileLocked() {
		return
	}
	d.desktop = true
	d.resolveDirty = true
	if d.maintainer != nil {
		d.maintainer.Stop()
	}
}

func (d *Daemon) desktopMode() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.desktop
}

func (d *Daemon) markDesktopResolve() {
	d.mu.Lock()
	d.resolveDirty = true
	d.mu.Unlock()
}

// refreshDesktopResolution re-resolves auto interface names. Desktop mode does
// this only after a link, address, or route event. Server installs keep the
// existing once-per-tick maintenance.
func (d *Daemon) refreshDesktopResolution() {
	d.mu.Lock()
	desktop := d.desktop
	dirty := d.resolveDirty
	d.resolveDirty = false
	d.mu.Unlock()
	auto := false
	d.mu.Lock()
	auto = strings.EqualFold(d.configuredPrimary, "auto") || strings.EqualFold(d.configuredBackup, "auto")
	d.mu.Unlock()
	if (desktop || auto) && !dirty {
		d.desktopSafetyNet("tick")
		if !desktop {
			// Explicit server names still need backup DHCP maintenance, but
			// auto names stay put until a link, address, or route event.
			d.maintainBackup()
		}
		return
	}
	if !desktop {
		d.desktopSafetyNet("tick")
	}
	d.maintainPrimary()
	d.maintainBackup()
}

func (d *Daemon) rememberHostDefaults() {
	d.refreshSavedDefaults()
}

// refreshSavedDefaults replaces the restore snapshot with the routes that
// are live now. A roaming laptop must not put back a previous network's gateway.
func (d *Daemon) refreshSavedDefaults() {
	saved := route.ListSavedDefaults()
	if len(saved) == 0 {
		return
	}
	d.mu.Lock()
	d.savedDefaults = saved
	d.mu.Unlock()
}

func usableConnection(snap failover.Snapshot) bool {
	return snap.LinkUp && snap.HasIP && snap.HasGateway && snap.Name != "" && !strings.EqualFold(snap.Name, "auto")
}

func (d *Daemon) statusBackupLocked() string {
	name := ""
	if d.backup != nil {
		name = d.backup.cfg.Name
	}
	if name == "" || strings.EqualFold(name, "auto") {
		return ""
	}
	if d.primary != nil && name == d.primary.cfg.Name {
		return ""
	}
	// A configured backup stays visible while the port is temporarily down.
	if d.desktop {
		return name
	}
	now := d.clock()
	for _, snap := range d.snapshotsLocked(now) {
		if snap.Name == name && usableConnection(snap) {
			return name
		}
	}
	if d.checker != nil {
		st, _ := d.checker.Inspect(name, "")
		if st.LinkUp && st.HasIP && st.HasGW {
			return name
		}
	}
	return ""
}

func (d *Daemon) primaryUsable() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	primary, _ := d.primaryBackupSnapsLocked(d.snapshotsLocked(d.clock()))
	return usableConnection(primary)
}

func (d *Daemon) usableCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, snap := range d.snapshotsLocked(d.clock()) {
		if usableConnection(snap) {
			n++
		}
	}
	return n
}

func (d *Daemon) multipathActive() bool {
	insp, ok := d.routes.(route.MultipathInspector)
	if !ok {
		return false
	}
	_, hops := insp.ObserveMultipath()
	return len(hops) > 0
}

func (d *Daemon) clearOwnedDesktopRoute() {
	d.mu.Lock()
	added := d.desktopRoute
	d.mu.Unlock()
	_ = d.clearDesktopRoute(added)
}

func (d *Daemon) usableSnapshotsLocked(now time.Time) []failover.Snapshot {
	var out []failover.Snapshot
	for _, snap := range d.snapshotsLocked(now) {
		if usableConnection(snap) {
			out = append(out, snap)
		}
	}
	return out
}

func (d *Daemon) applyDesktopRoutes() error {
	d.mu.Lock()
	now := d.clock()
	usable := d.usableSnapshotsLocked(now)
	active := ""
	if d.engine != nil {
		active = d.engine.Active()
	}
	primary := ""
	if d.primary != nil {
		primary = d.primary.cfg.Name
	}
	backup := ""
	if d.backup != nil {
		backup = d.backup.cfg.Name
	}
	added := d.desktopRoute
	backoff := d.routeBackoffUntil
	d.mu.Unlock()

	if time.Now().Before(backoff) {
		return nil
	}
	backupSnap := failover.Snapshot{}
	primaryUsable := false
	for _, snap := range usable {
		if snap.Name == backup {
			backupSnap = snap
		}
		if snap.Name == primary {
			primaryUsable = true
		}
	}
	// One usable primary and no backup: monitor only. Remove a route we
	// added earlier, and leave every NetworkManager default route alone.
	if backup == "" || strings.EqualFold(backup, "auto") || backup == primary || !usableConnection(backupSnap) {
		return d.clearDesktopRoute(added)
	}
	if primaryUsable && len(usable) < 2 {
		return d.clearDesktopRoute(added)
	}
	if !usableConnection(backupSnap) || !backupSnap.LastSuccess {
		return d.clearDesktopRoute(added)
	}
	gw := parseIP(backupSnap.Gateway)
	if gw == nil {
		gw = route.CachedGateway(backup)
	}
	if gw == nil {
		gw = route.ProcGateway(backup)
	}
	if gw == nil {
		return nil
	}
	primaryMetric := route.LowestDefaultMetricExcept(backup, nil, 0)
	d.mu.Lock()
	role := d.desktopRouteRole
	d.mu.Unlock()
	if active != backup {
		// Failback restores a preferred route to standby above the primary.
		// A standby route stays put so the healthy primary remains preferred.
		if added.Iface == backup && role == desktopRoutePreferred {
			// Keep the preferred backup route until the primary has a metric
			// to stand above. Clearing it first would drop the only path.
			if primaryMetric <= 0 {
				return nil
			}
			if err := d.clearDesktopRoute(added); err != nil {
				return err
			}
			return d.installDesktopRoute(backup, gw, primaryMetric+1, desktopRouteStandby)
		}
		if added.Iface == backup && (role == desktopRouteStandby || (primaryMetric > 0 && added.Metric > primaryMetric)) {
			return nil
		}
		return d.clearDesktopRoute(added)
	}
	metric := primaryMetric - 1
	if primaryMetric <= 1 {
		metric = 50
	}
	// A recorded standby route still has metric >= primary. Replace it.
	// An already preferred route is left alone so the metric does not walk down.
	if added.Iface == backup && added.Gateway != nil && added.Gateway.Equal(gw) && role == desktopRoutePreferred && added.Metric > 0 && (primaryMetric <= 0 || added.Metric < primaryMetric) {
		return nil
	}
	if err := d.clearDesktopRoute(added); err != nil {
		return err
	}
	if err := d.installDesktopRoute(backup, gw, metric, desktopRoutePreferred); err != nil {
		return err
	}
	d.log.Info("desktop failover route added", "iface", backup, "metric", metric)
	return nil
}

const (
	desktopRouteStandby   = "standby"
	desktopRoutePreferred = "preferred"
)

func (d *Daemon) installDesktopRoute(iface string, gw net.IP, metric int, role string) error {
	if err := route.InstallDesktopDefault(iface, gw, metric); err != nil {
		return err
	}
	d.mu.Lock()
	d.desktopRoute = route.Spec{Iface: iface, Gateway: append(net.IP(nil), gw...), Metric: metric}
	d.desktopRouteRole = role
	d.mu.Unlock()
	return nil
}

func (d *Daemon) clearDesktopRoute(added route.Spec) error {
	if added.Iface == "" || added.Gateway == nil {
		return nil
	}
	if err := route.DeleteDesktopDefault(added.Iface, added.Gateway, added.Metric); err != nil {
		return err
	}
	d.mu.Lock()
	d.desktopRoute = route.Spec{}
	d.desktopRouteRole = ""
	d.mu.Unlock()
	return nil
}

func (d *Daemon) desktopSafetyNet(reason string) {
	if route.HasIPv4Default() {
		return
	}
	// Last-route restore is the documented emergency exception. It writes
	// only when the host currently has no IPv4 default route.
	d.ensureDefaultRoute(reason)
}

func (d *Daemon) restoreDesktopDefaults(reason string) {
	if route.HasIPv4Default() {
		return
	}
	d.mu.Lock()
	saved := append([]route.SavedDefault(nil), d.savedDefaults...)
	d.mu.Unlock()
	if len(saved) == 0 {
		saved = route.ListSavedDefaults()
	}
	restored := false
	for _, item := range saved {
		if item.Iface == "" || item.Gateway == nil {
			continue
		}
		if !route.IfaceCarrier(item.Iface) {
			continue
		}
		if !route.GatewayOnLink(item.Iface, item.Gateway) {
			continue
		}
		if err := route.RestoreSavedDefault(item); err != nil {
			d.log.Warn("could not restore NetworkManager default route", "iface", item.Iface, "reason", reason, "err", err)
			continue
		}
		restored = true
		d.log.Warn("restored NetworkManager default route", "iface", item.Iface, "gateway", item.Gateway.String(), "metric", item.Metric, "reason", reason)
	}
	if restored {
		d.mu.Lock()
		d.routeBackoffUntil = time.Now().Add(30 * time.Second)
		d.desktopRoute = route.Spec{}
		d.desktopRouteRole = ""
		d.mu.Unlock()
		return
	}
	if !route.HasIPv4Default() {
		d.log.Warn("default-route fail-safe could not restore a default route", "reason", reason, "err", "no usable WAN gateway available to restore a default route")
	}
}

// ProcGateway is used when a snapshot has no gateway yet.
func desktopGateway(name string, current net.IP) net.IP {
	if current != nil {
		return current
	}
	return route.ProcGateway(name)
}
