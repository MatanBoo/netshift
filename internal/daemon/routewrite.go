package daemon

import (
	"net"
	"strings"

	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/route"
)

// commitRoutes is the only daemon path that may change default routes.
// Every caller — evaluate, NetworkManager drift, config reload, manual
// switch, interface edits, load balancing, and VPN — must come through
// here so monitor-only, desktop, no-carrier, and last-route rules apply.
func (d *Daemon) commitRoutes(reason string) error {
	d.refreshSavedDefaults()

	d.mu.Lock()
	d.refreshLinksLocked()
	desktop := d.desktop
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	primary, _ := d.primaryBackupSnapsLocked(snaps)
	usable := 0
	for _, snap := range snaps {
		if usableConnection(snap) {
			usable++
		}
	}
	primaryOK := usableConnection(primary)
	d.mu.Unlock()

	var err error
	switch {
	case desktop:
		// Desktop stays passive: never install metric 100/500 and never
		// replace a NetworkManager default route.
		err = d.applyDesktopRoutes()
	case usable >= 2 || (!primaryOK && usable == 1) || d.multipathActive():
		err = d.reconcileServerRoutes()
	default:
		// One healthy primary and no usable backup: monitor only.
		d.clearOwnedDesktopRoute()
	}
	if err != nil {
		d.log.Warn("route update failed", "reason", reason, "err", err)
	}
	d.applyRemovedInterfaceRoutes()
	d.retargetLeaseGateway()
	d.keepPrimaryPreferred()
	d.applyIPv6()
	if reason == "shutdown" {
		d.clearOwnedDesktopRoute()
	}
	d.ensureDefaultRoute(reason)
	return err
}

// keepPrimaryPreferred raises a backup default whose metric would beat a
// healthy primary. Desktop NetworkManager Wi-Fi often uses metric 600, so a
// backup lease at 500 must be moved above that primary metric.
func (d *Daemon) keepPrimaryPreferred() {
	if _, memory := d.routes.(*route.Memory); memory {
		return
	}
	d.mu.Lock()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	primary, backup := d.primaryBackupSnapsLocked(snaps)
	active := ""
	if d.engine != nil {
		active = d.engine.Active()
	}
	d.mu.Unlock()
	if !usableConnection(backup) || !usableConnection(primary) {
		return
	}
	// A real failover may install a better backup metric. While the primary
	// is still the active uplink, the backup must stay worse than the primary.
	if active == backup.Name {
		return
	}
	// Exclude the whole backup interface. Passing metric 0 only hid a route
	// whose metric was already 0, so a backup at 500 climbed by one per commit.
	primaryMetric := route.LowestDefaultMetricExcept(backup.Name, nil, 0)
	if primaryMetric <= 0 {
		return
	}
	d.mu.Lock()
	desktop := d.desktop
	managed := d.nmSnap.Managed(backup.Name)
	d.mu.Unlock()
	if desktop && (managed || route.BackupDefaultIsOSOwned(backup.Name)) {
		// Desktop mode never rewrites a NetworkManager default route.
		d.noteOSManagedBackup(backup.Name, primaryMetric)
		return
	}
	backupMetric := 0
	for _, row := range route.ListSavedDefaults() {
		if row.Iface != backup.Name {
			continue
		}
		if backupMetric == 0 || (row.Metric > 0 && row.Metric < backupMetric) {
			backupMetric = row.Metric
		}
	}
	if backupMetric > primaryMetric {
		if desktop {
			d.mu.Lock()
			d.routeNote = ""
			d.mu.Unlock()
		}
		return
	}
	gw := parseIP(backup.Gateway)
	if gw == nil {
		gw = route.LeaseGateway(backup.Name)
	}
	if gw == nil {
		gw = route.CachedGateway(backup.Name)
	}
	if gw == nil {
		return
	}
	metric := primaryMetric + 1
	if err := route.RaiseDefaultMetric(backup.Name, gw, metric); err != nil {
		d.log.Warn("could not keep backup metric above the primary", "iface", backup.Name, "metric", metric, "err", err)
		return
	}
	if desktop {
		d.mu.Lock()
		d.desktopRoute = route.Spec{Iface: backup.Name, Gateway: append(net.IP(nil), gw...), Metric: metric}
		d.desktopRouteRole = desktopRouteStandby
		d.routeNote = ""
		d.mu.Unlock()
	}
}

// noteOSManagedBackup leaves an OS-owned backup route alone and records why
// a lower backup metric was not raised. Desktop mode must not rewrite it.
func (d *Daemon) noteOSManagedBackup(iface string, primaryMetric int) {
	metric := 0
	for _, row := range route.ListSavedDefaults() {
		if row.Iface != iface {
			continue
		}
		if metric == 0 || (row.Metric > 0 && row.Metric < metric) {
			metric = row.Metric
		}
	}
	if metric <= 0 || primaryMetric <= 0 || metric > primaryMetric {
		d.mu.Lock()
		d.routeNote = ""
		d.mu.Unlock()
		return
	}
	note := "OS-managed backup " + iface + " has a default route at or below the primary metric; leaving it unchanged"
	d.mu.Lock()
	prev := d.routeNote
	d.routeNote = note
	d.mu.Unlock()
	if prev != note {
		d.log.Info("desktop backup route left unchanged", "iface", iface, "metric", metric, "primary_metric", primaryMetric, "reason", note)
	}
}

// retargetLeaseGateway points a netshift-owned backup default at a renewed
// lease gateway. Call only from commitRoutes.
func (d *Daemon) retargetLeaseGateway() {
	if _, memory := d.routes.(*route.Memory); memory {
		return
	}
	d.mu.Lock()
	backup := ""
	if d.backup != nil {
		backup = d.backup.cfg.Name
	}
	owned := d.desktopRoute
	desktop := d.desktop
	managed := backup != "" && d.nmSnap.Managed(backup)
	d.mu.Unlock()
	if backup == "" || strings.EqualFold(backup, "auto") {
		return
	}
	next := route.LeaseGateway(backup)
	if next == nil {
		return
	}
	if desktop && (managed || route.BackupDefaultIsOSOwned(backup)) {
		return
	}
	oldGW := owned.Gateway
	metric := owned.Metric
	if owned.Iface != backup {
		oldGW = nil
		metric = 0
	}
	if err := route.RetargetOwnedDefault(backup, oldGW, next, metric); err != nil {
		d.log.Warn("could not update backup gateway after DHCP renewal", "iface", backup, "err", err)
		return
	}
	if desktop && owned.Iface == backup {
		d.mu.Lock()
		d.desktopRoute.Gateway = append(net.IP(nil), next...)
		d.mu.Unlock()
	}
}

func (d *Daemon) refreshLinksLocked() {
	if d.checker == nil {
		return
	}
	for _, iface := range d.ifaces {
		if iface == nil {
			continue
		}
		name := iface.cfg.Name
		if name == "" || strings.EqualFold(name, "auto") {
			continue
		}
		link, err := d.checker.Inspect(name, iface.cfg.Gateway)
		if err != nil {
			continue
		}
		// Unit tests inject link state without teaching the fake checker.
		// Keep that state when the checker has no record and nothing has
		// been probed yet. A live checker that reports the NIC gone still
		// clears a previously probed link.
		if !link.Exists && iface.link.Exists && !iface.linkInit {
			continue
		}
		iface.link = d.rememberGatewayLocked(iface, link)
	}
}

// reconcileServerRoutes writes the server metric plan. Call only from commitRoutes.
func (d *Daemon) reconcileServerRoutes() error {
	d.mu.Lock()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	d.refreshVPNLocked()
	d.evaluateLoadBalanceLocked(now, snaps)
	active := d.engine.Active()
	plan := d.buildRoutePlanLocked(active, snaps)
	d.mu.Unlock()
	plan = d.excludeUnusableRouteTargets(plan, snaps)
	err := d.applyRoutePlan(plan)
	d.applyRPFilter()
	return err
}

func (d *Daemon) excludeUnusableRouteTargets(plan route.Plan, snaps []failover.Snapshot) route.Plan {
	usable := map[string]bool{}
	for _, snap := range snaps {
		if !usableConnection(snap) {
			continue
		}
		if snap.Name != "" && !route.IfaceCarrier(snap.Name) && !snap.LinkUp {
			continue
		}
		usable[snap.Name] = true
	}
	specs := plan.Specs[:0]
	for _, spec := range plan.Specs {
		if spec.Iface == "" || strings.EqualFold(spec.Iface, "auto") {
			continue
		}
		if len(usable) > 0 && !usable[spec.Iface] {
			continue
		}
		specs = append(specs, spec)
	}
	plan.Specs = specs
	if len(plan.Multipath) > 0 {
		hops := plan.Multipath[:0]
		for _, hop := range plan.Multipath {
			if usable[hop.Iface] {
				hops = append(hops, hop)
			}
		}
		plan.Multipath = hops
	}
	return plan
}

// applyRoutePlan is the low-level writer. Call only from reconcileServerRoutes.
func (d *Daemon) applyRoutePlan(plan route.Plan) error {
	d.routeMu.Lock()
	defer d.routeMu.Unlock()
	err := route.ReconcilePlan(d.routes, plan)
	if err != nil {
		if guardErr := route.GuardPlan(d.routes, plan.Specs...); guardErr != nil {
			d.log.Warn("route reconcile failed and default-route fail-safe could not recover", "err", err, "guard", guardErr)
		} else {
			d.log.Warn("route reconcile failed; default-route fail-safe kept a working default", "err", err)
		}
	}
	return err
}

func (d *Daemon) queueRemovedInterfaceRoutes(ifaces []string) {
	if len(ifaces) == 0 {
		return
	}
	d.mu.Lock()
	d.removedIfaces = append(d.removedIfaces, ifaces...)
	d.mu.Unlock()
	_ = d.commitRoutes("interface-removed")
}

// dropRemovedInterfaceRoutes deletes defaults for removed interfaces.
// Call only from commitRoutes.
func (d *Daemon) dropRemovedInterfaceRoutes(ifaces []string) {
	d.applyRemovedInterfaceRoutes()
	_ = ifaces
}

// applyRemovedInterfaceRoutes deletes defaults for interfaces the daemon no
// longer manages. Call only from commitRoutes.
func (d *Daemon) applyRemovedInterfaceRoutes() {
	d.mu.Lock()
	ifaces := append([]string(nil), d.removedIfaces...)
	d.removedIfaces = nil
	desktop := d.desktop
	d.mu.Unlock()
	if desktop || len(ifaces) == 0 {
		// NetworkManager owns these defaults. Desktop mode never deletes them.
		return
	}
	if err := route.DropRemoved(d.routes, ifaces...); err != nil {
		d.log.Warn("could not remove stale default route after interface change", "interfaces", strings.Join(ifaces, ","), "err", err)
	}
}
