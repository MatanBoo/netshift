package daemon

import (
	"fmt"
	"net"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/vpn"
)

func defaultVPNScanner() vpn.Scanner { return vpn.DefaultScanner() }

func defaultVPNTable() vpn.Table { return vpn.DefaultTable() }

// SetVPNScanner overrides live VPN detection. Used by tests.
func (d *Daemon) SetVPNScanner(scanner vpn.Scanner) {
	d.mu.Lock()
	d.vpnScan = scanner
	d.mu.Unlock()
}

// SetVPNTable overrides host-route migration. Used by tests.
func (d *Daemon) SetVPNTable(table vpn.Table) {
	d.mu.Lock()
	d.vpnTable = table
	d.mu.Unlock()
}

func (d *Daemon) refreshVPNLocked() vpn.Snapshot {
	scanner := d.vpnScan
	if scanner == nil {
		scanner = defaultVPNScanner()
	}
	d.vpnSnap = scanner.Scan()
	return d.vpnSnap
}

func (d *Daemon) vpnModeLocked() string {
	mode := vpn.NormalizeMode(d.cfg.VPN.Mode)
	if !vpn.ValidMode(mode) {
		return vpn.ModeAuto
	}
	return mode
}

func (d *Daemon) vpnPauseECMPLocked() bool {
	return vpn.ShouldPauseECMP(d.vpnModeLocked(), d.vpnSnap)
}

func (d *Daemon) vpnStatusLocked() api.VPNStatus {
	mode := d.vpnModeLocked()
	snap := d.vpnSnap
	st := api.VPNStatus{
		Mode:         mode,
		FullTunnel:   snap.FullTunnel,
		OverlayOnly:  snap.OverlayOnly,
		SplitDefault: snap.SplitDefault,
		PauseECMP:    vpn.ShouldPauseECMP(mode, snap),
		Interfaces:   []api.VPNInterface{},
		Endpoints:    []api.VPNEndpoint{},
	}
	if st.PauseECMP {
		st.Reason = vpn.ReasonProtect
		st.Protection = "protected"
	} else if snap.AnyTunnel() {
		st.Protection = "detected"
	} else {
		st.Protection = "none"
	}
	if mode == vpn.ModeOff {
		st.Protection = "off"
		st.Reason = ""
		st.PauseECMP = false
	}
	for _, iface := range snap.Interfaces {
		st.Interfaces = append(st.Interfaces, api.VPNInterface{
			Name: iface.Name,
			Kind: iface.Kind,
			Path: iface.Path,
			Up:   iface.Up,
		})
	}
	seen := map[string]bool{}
	for _, ep := range d.vpnMigrated {
		st.Endpoints = append(st.Endpoints, api.VPNEndpoint{
			Dest: ep.Dest, Iface: ep.Iface, Gateway: ep.Gateway, Migrated: true,
		})
		seen[ep.Dest] = true
	}
	for _, ep := range snap.Endpoints {
		if seen[ep.Dest] {
			continue
		}
		st.Endpoints = append(st.Endpoints, api.VPNEndpoint{
			Dest: ep.Dest, Iface: ep.Iface, Gateway: ep.Gateway,
		})
	}
	return st
}

func (d *Daemon) roamVPNEndpoints(from, to string) {
	d.mu.Lock()
	mode := d.vpnModeLocked()
	snap := d.refreshVPNLocked()
	table := d.vpnTable
	if table == nil {
		table = defaultVPNTable()
	}
	gw := d.gatewayForLocked(to)
	wans := d.cfg.ChainNames()
	d.mu.Unlock()

	if !vpn.ShouldMigrateEndpoints(mode, snap) {
		return
	}
	routes, err := table.ListHostRoutes()
	if err != nil {
		d.log.Debug("vpn endpoint scan failed", "err", err)
		return
	}
	planned := vpn.PlanMigration(mode, snap, from, to, routes, wans)
	if len(planned) == 0 {
		return
	}
	migrated, err := vpn.ApplyMigration(table, planned, gw)
	if err != nil {
		d.log.Warn("vpn endpoint route migrate failed", "from", from, "to", to, "err", err)
		return
	}
	d.mu.Lock()
	d.vpnMigrated = migrated
	d.mu.Unlock()
	d.log.Info("migrated VPN endpoint routes", "from", from, "to", to, "count", len(migrated))
}

func (d *Daemon) gatewayForLocked(name string) net.IP {
	for _, iface := range d.ifaces {
		if iface.cfg.Name != name {
			continue
		}
		if iface.link.Gateway != nil {
			return iface.link.Gateway.To4()
		}
		if iface.lastGW != nil {
			return iface.lastGW.To4()
		}
	}
	return nil
}

// VPN returns the live VPN coexistence status.
func (d *Daemon) VPN() api.VPNStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.refreshVPNLocked()
	return d.vpnStatusLocked()
}

// SetVPNMode updates vpn.mode and persists it.
func (d *Daemon) SetVPNMode(mode string) error {
	mode = vpn.NormalizeMode(mode)
	if !vpn.ValidMode(mode) {
		return fmt.Errorf("vpn.mode must be auto, protect, or off")
	}
	d.mu.Lock()
	d.cfg.VPN.Mode = mode
	d.cfg.NormalizeVPN()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	d.refreshVPNLocked()
	d.evaluateLoadBalanceLocked(now, snaps)
	active := d.engine.Active()
	plan := d.buildRoutePlanLocked(active, snaps)
	d.mu.Unlock()
	if err := d.applyRoutePlan(plan); err != nil {
		d.log.Warn("route reconcile failed after vpn mode update", "err", err)
	}
	return d.persistRuntimeState()
}
