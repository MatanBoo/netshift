package daemon

import (
	"github.com/MatanBoo/netshift/internal/route"
)

// ensureDefaultRoute is the guarded emergency restore. It may install a
// default route only when the host currently has none. Normal route changes
// go through commitRoutes.
func (d *Daemon) ensureDefaultRoute(reason string) {
	d.mu.Lock()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	active := ""
	if d.engine != nil {
		active = d.engine.Active()
	}
	specs := routeSpecs(active, snaps, d.cfg.ChainNames(), d.cfg.Routing.ActiveMetric, d.cfg.Routing.StandbyMetric)
	if len(specs) == 0 {
		specs = fallbackSpecsFromIfacesLocked(d)
	}
	mgr := d.routes
	d.mu.Unlock()
	// Memory managers used by unit tests are not the host routing table.
	if _, memory := mgr.(*route.Memory); !memory && !route.HasIPv4Default() {
		d.restoreDesktopDefaults(reason)
		if route.HasIPv4Default() {
			return
		}
	}
	if err := route.GuardPlan(mgr, specs...); err != nil {
		d.log.Warn("default-route fail-safe could not restore a default route", "reason", reason, "err", err)
		return
	}
}

func fallbackSpecsFromIfacesLocked(d *Daemon) []route.Spec {
	specs := make([]route.Spec, 0, len(d.ifaces))
	metric := d.cfg.Routing.ActiveMetric
	if metric <= 0 {
		metric = 100
	}
	for i, iface := range d.ifaces {
		if iface == nil {
			continue
		}
		gw := iface.lastGW
		if gw == nil {
			gw = route.CachedGateway(iface.cfg.Name)
		}
		if gw == nil && iface.cfg.Gateway != "" {
			gw = parseIP(iface.cfg.Gateway)
		}
		if gw == nil {
			continue
		}
		specs = append(specs, route.Spec{Iface: iface.cfg.Name, Gateway: gw, Metric: metric + i*100})
	}
	return specs
}
