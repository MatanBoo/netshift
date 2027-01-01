package daemon

import (
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/ipv6"
	"github.com/MatanBoo/netshift/internal/route"
)

func defaultIPv6Manager() *ipv6.Manager { return ipv6.New() }

// SetIPv6Manager overrides live IPv6 default-route management. Used by tests.
func (d *Daemon) SetIPv6Manager(mgr *ipv6.Manager) {
	d.mu.Lock()
	d.v6Mgr = mgr
	d.mu.Unlock()
}

func (d *Daemon) ipv6ManagerLocked() *ipv6.Manager {
	if d.v6Mgr == nil {
		d.v6Mgr = defaultIPv6Manager()
	}
	d.cfg.NormalizeIPv6()
	d.v6Mgr.SetMode(d.cfg.IPv6.Mode)
	return d.v6Mgr
}

func ipv6RequestFromPlan(mode, active string, plan route.Plan) ipv6.ApplyRequest {
	wans := make([]ipv6.WANMetric, 0, len(plan.Specs))
	for _, spec := range plan.Specs {
		wans = append(wans, ipv6.WANMetric{Name: spec.Iface, Metric: spec.Metric})
	}
	return ipv6.ApplyRequest{Mode: mode, Active: active, WANs: wans}
}

func (d *Daemon) applyIPv6() {
	d.ipv6Mu.Lock()
	defer d.ipv6Mu.Unlock()
	d.mu.Lock()
	if d.ipv6Stopping {
		d.mu.Unlock()
		return
	}
	mgr := d.ipv6ManagerLocked()
	active := d.engine.Active()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	usable := snapshotUsableCount(snaps)
	desktop := d.desktop
	plan := d.buildRoutePlanLocked(active, snaps)
	req := ipv6RequestFromPlan(d.cfg.IPv6.Mode, active, plan)
	if desktop {
		kept := req.WANs[:0]
		for _, wan := range req.WANs {
			if d.nmSnap.Managed(wan.Name) || route.BackupDefaultIsOSOwned(wan.Name) {
				continue
			}
			kept = append(kept, wan)
		}
		req.WANs = kept
	}
	d.mu.Unlock()
	if mgr == nil {
		return
	}
	// A laptop with one usable link stays monitor-only. Do not inspect or
	// rewrite IPv6 defaults on that host.
	if desktop && usable < 2 {
		mgr.SetMode(req.Mode)
		return
	}
	if len(req.WANs) == 0 {
		mgr.SetMode(req.Mode)
		return
	}
	if err := mgr.Apply(req); err != nil {
		d.log.Warn("ipv6 route reconcile failed", "err", err)
	}
}

func (d *Daemon) restoreIPv6() {
	d.ipv6Mu.Lock()
	defer d.ipv6Mu.Unlock()
	d.mu.Lock()
	d.ipv6Stopping = true
	mgr := d.v6Mgr
	d.mu.Unlock()
	if mgr == nil {
		return
	}
	if err := mgr.Restore(); err != nil {
		d.log.Warn("ipv6 default-route restore failed", "err", err)
	}
}

func (d *Daemon) ipv6DriftedLocked() bool {
	mgr := d.ipv6ManagerLocked()
	active := d.engine.Active()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	plan := d.buildRoutePlanLocked(active, snaps)
	return mgr.Drifted(ipv6RequestFromPlan(d.cfg.IPv6.Mode, active, plan))
}

func (d *Daemon) ipv6StatusLocked() api.IPv6Status {
	mgr := d.ipv6ManagerLocked()
	st := mgr.Status()
	out := api.IPv6Status{
		Mode:       st.Mode,
		Available:  st.Available,
		Interfaces: []api.IPv6InterfaceStatus{},
	}
	if out.Mode == "" {
		out.Mode = ipv6.ModeAuto
	}
	for _, iface := range st.Interfaces {
		out.Interfaces = append(out.Interfaces, api.IPv6InterfaceStatus{
			Name:          iface.Name,
			Address:       iface.Address,
			Gateway:       iface.Gateway,
			DefaultActive: iface.DefaultActive,
			Suppressed:    iface.Suppressed,
			Metric:        iface.Metric,
		})
	}
	return out
}

func applyIPv6ToInterfaces(views []api.InterfaceStatus, st api.IPv6Status) {
	byName := map[string]api.IPv6InterfaceStatus{}
	for _, iface := range st.Interfaces {
		byName[iface.Name] = iface
	}
	for i := range views {
		got, ok := byName[views[i].Name]
		if !ok {
			continue
		}
		views[i].IPv6Address = got.Address
		views[i].IPv6Gateway = got.Gateway
		views[i].IPv6Default = got.DefaultActive
		views[i].IPv6Suppressed = got.Suppressed
	}
}

// IPv6 returns live dual-stack failover status.
func (d *Daemon) IPv6() api.IPv6Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ipv6StatusLocked()
}

// UpdateIPv6 updates ipv6.mode and immediately reconciles IPv6 defaults.
func (d *Daemon) UpdateIPv6(req api.IPv6Request) error {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		return fmt.Errorf("mode is required")
	}
	if mode != ipv6.ModeAuto && mode != ipv6.ModeOff {
		return fmt.Errorf("ipv6.mode must be auto or off")
	}
	d.mu.Lock()
	d.cfg.IPv6.Mode = mode
	d.cfg.NormalizeIPv6()
	path := d.cfgPath
	v6Cfg := d.cfg.IPv6
	d.mu.Unlock()
	if path != "" {
		if err := config.UpdateIPv6(path, v6Cfg); err != nil {
			d.log.Warn("could not persist ipv6.mode to config.yaml; keeping the runtime setting", "path", path, "err", err)
		}
	}
	if err := d.commitRoutes("ipv6-mode"); err != nil {
		d.log.Warn("route reconcile failed after ipv6 mode update", "err", err)
	}
	return d.persistRuntimeState()
}
