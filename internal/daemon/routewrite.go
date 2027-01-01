package daemon

import (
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
	d.ensureDefaultRoute(reason)
	return err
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
	d.applyIPv6()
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

func (d *Daemon) dropRemovedInterfaceRoutes(ifaces []string) {
	if len(ifaces) == 0 {
		return
	}
	d.mu.Lock()
	desktop := d.desktop
	d.mu.Unlock()
	if desktop {
		// NetworkManager owns these defaults. Desktop mode never deletes them.
		return
	}
	if err := route.DropRemoved(d.routes, ifaces...); err != nil {
		d.log.Warn("could not remove stale default route after interface change", "interfaces", strings.Join(ifaces, ","), "err", err)
	}
	d.ensureDefaultRoute("interface-removed")
}
