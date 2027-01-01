package daemon

import (
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/vpn"
)

const (
	routeAuditEvery  = 30 * time.Second
	vpnRefreshEvery  = 15 * time.Second
	monitorEvalEvery = 2 * time.Second
	idleUsageEvery   = 10 * time.Second
	activeUsageEvery = 2 * time.Second
	defaultEvalEvery = time.Second
)

func (d *Daemon) markRoutesDirty() {
	d.mu.Lock()
	d.routesDirty = true
	d.vpnDirty = true
	d.mu.Unlock()
}

func (d *Daemon) wakeRouteLoop() {
	if d.routeWake == nil {
		return
	}
	select {
	case d.routeWake <- struct{}{}:
	default:
	}
}

func (d *Daemon) routeCommitDue(now time.Time, switched bool) bool {
	if switched {
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.routesDirty || d.lastRouteCommit.IsZero() {
		return true
	}
	if d.routeStateKeyLocked(now) != d.lastRouteKey {
		return true
	}
	return now.Sub(d.lastRouteCommit) >= routeAuditEvery
}

func (d *Daemon) routeStateKeyLocked(now time.Time) string {
	var b strings.Builder
	if d.engine != nil {
		b.WriteString(d.engine.Active())
		b.WriteByte('|')
		b.WriteString(string(d.engine.Mode()))
	}
	b.WriteByte('|')
	if d.lb.decision.Splitting {
		b.WriteString("split")
	}
	for _, snap := range d.snapshotsLocked(now) {
		b.WriteByte('|')
		b.WriteString(snap.Name)
		if usableConnection(snap) {
			b.WriteString(":up:")
			b.WriteString(snap.Gateway)
		} else {
			b.WriteString(":down")
		}
	}
	return b.String()
}

func (d *Daemon) usableCountCached() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	now := d.clock()
	for _, snap := range d.snapshotsLocked(now) {
		if usableConnection(snap) {
			n++
		}
	}
	return n
}

func (d *Daemon) singleLinkMonitorOnly() bool {
	return d.usableCountCached() < 2
}

func (d *Daemon) currentEvalInterval() time.Duration {
	d.mu.Lock()
	interval := d.cfg.Probes.Interval.Duration()
	d.mu.Unlock()
	every := defaultEvalEvery
	if interval > 0 && interval < every {
		every = interval
	}
	if d.singleLinkMonitorOnly() && every < monitorEvalEvery {
		return monitorEvalEvery
	}
	return every
}

func (d *Daemon) currentUsageInterval() time.Duration {
	d.mu.Lock()
	capped := d.dataCap.enabled
	d.mu.Unlock()
	if capped {
		return activeUsageEvery
	}
	return idleUsageEvery
}

// refreshLinks inspects WAN links without holding d.mu during netlink I/O.
func (d *Daemon) refreshLinks() {
	type target struct {
		iface *ifaceRuntime
		name  string
		gw    string
	}
	d.mu.Lock()
	checker := d.checker
	items := make([]target, 0, len(d.ifaces))
	for _, iface := range d.ifaces {
		if iface == nil {
			continue
		}
		name := iface.cfg.Name
		if name == "" || strings.EqualFold(name, "auto") {
			continue
		}
		items = append(items, target{iface: iface, name: name, gw: iface.cfg.Gateway})
	}
	d.mu.Unlock()
	if checker == nil {
		return
	}
	type result struct {
		item target
		link probe.LinkStatus
		err  error
	}
	out := make([]result, 0, len(items))
	for _, item := range items {
		link, err := checker.Inspect(item.name, item.gw)
		out = append(out, result{item: item, link: link, err: err})
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, got := range out {
		if got.err != nil {
			continue
		}
		iface := got.item.iface
		if iface == nil || iface.cfg.Name != got.item.name {
			continue
		}
		link := got.link
		if !link.Exists && iface.link.Exists && !iface.linkInit {
			continue
		}
		iface.link = d.rememberGatewayLocked(iface, link)
	}
}

func (d *Daemon) refreshVPN() vpn.Snapshot {
	d.mu.Lock()
	scanner := d.vpnScan
	if scanner == nil {
		scanner = defaultVPNScanner()
	}
	last := d.lastVPNRefresh
	dirty := d.vpnDirty
	now := d.clock()
	cached := d.vpnSnap
	d.mu.Unlock()
	if !dirty && !last.IsZero() && now.Sub(last) < vpnRefreshEvery {
		return cached
	}
	snap := scanner.Scan()
	d.mu.Lock()
	d.vpnSnap = snap
	d.lastVPNRefresh = now
	d.vpnDirty = false
	d.mu.Unlock()
	return snap
}

func linkChanged(prev, next probe.LinkStatus) bool {
	if prev.Exists != next.Exists || prev.LinkUp != next.LinkUp || prev.HasIP != next.HasIP || prev.HasGW != next.HasGW {
		return true
	}
	if (prev.Address == nil) != (next.Address == nil) {
		return true
	}
	if prev.Address != nil && next.Address != nil && !prev.Address.Equal(next.Address) {
		return true
	}
	if (prev.Gateway == nil) != (next.Gateway == nil) {
		return true
	}
	if prev.Gateway != nil && next.Gateway != nil && !prev.Gateway.Equal(next.Gateway) {
		return true
	}
	return false
}

func (d *Daemon) noteLinkSnapshot(iface *ifaceRuntime, prev probe.LinkStatus, inited bool) {
	if iface == nil {
		return
	}
	if !inited || linkChanged(prev, iface.link) {
		d.markRoutesDirty()
		d.wakeRouteLoop()
	}
}

func snapshotUsableCount(snaps []failover.Snapshot) int {
	n := 0
	for _, snap := range snaps {
		if usableConnection(snap) {
			n++
		}
	}
	return n
}
