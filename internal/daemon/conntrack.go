package daemon

import (
	"fmt"
	"net"
	"strings"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/conntrack"
	"github.com/MatanBoo/netshift/internal/failover"
)

func defaultConntrackManager() *conntrack.Manager { return conntrack.New() }

// SetConntrackManager overrides live conntrack cleanup. Used by tests.
func (d *Daemon) SetConntrackManager(mgr *conntrack.Manager) {
	d.mu.Lock()
	d.ctMgr = mgr
	d.mu.Unlock()
}

func (d *Daemon) conntrackManagerLocked() *conntrack.Manager {
	if d.ctMgr == nil {
		d.ctMgr = defaultConntrackManager()
	}
	d.ctMgr.SetMode(d.cfg.Conntrack.Mode)
	return d.ctMgr
}

func (d *Daemon) conntrackStatusLocked() api.ConntrackStatus {
	mgr := d.conntrackManagerLocked()
	st := mgr.Status()
	bridges := st.DetectedBridges
	if bridges == nil {
		bridges = []string{}
	}
	return api.ConntrackStatus{
		Mode:             st.Mode,
		Available:        st.Available,
		DetectedBridges:  bridges,
		LastFlushAt:      st.LastFlushAt,
		LastFlushIP:      st.LastFlushIP,
		LastFlushedCount: st.LastFlushedCount,
		LastError:        st.LastError,
	}
}

func (d *Daemon) rememberWANIPsLocked(snaps []failover.Snapshot) {
	if d.lastWANIP == nil {
		d.lastWANIP = map[string]string{}
	}
	for _, snap := range snaps {
		ip := ipv4String(snap.Address)
		if ip == "" {
			continue
		}
		d.lastWANIP[snap.Name] = ip
	}
}

func ipv4String(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	v4 := ip.To4()
	if v4 == nil {
		return ""
	}
	return v4.String()
}

func snapshotIPv4(snaps []failover.Snapshot, name string) string {
	for _, snap := range snaps {
		if snap.Name == name {
			return ipv4String(snap.Address)
		}
	}
	return ""
}

func (d *Daemon) oldWANIPLocked(from string, snaps []failover.Snapshot) string {
	if ip := snapshotIPv4(snaps, from); ip != "" {
		return ip
	}
	if d.lastWANIP != nil {
		return d.lastWANIP[from]
	}
	return ""
}

// flushConntrackOnSwitch deletes NAT entries pinned to the previous WAN IP.
// The work runs asynchronously with a bounded timeout so failover is never stalled.
func (d *Daemon) flushConntrackOnSwitch(from string, snaps []failover.Snapshot) {
	d.mu.Lock()
	mode := d.cfg.Conntrack.Mode
	d.cfg.NormalizeConntrack()
	mode = d.cfg.Conntrack.Mode
	ip := d.oldWANIPLocked(from, snaps)
	mgr := d.conntrackManagerLocked()
	d.mu.Unlock()
	if mode != conntrack.ModeAuto || ip == "" || mgr == nil {
		return
	}
	go func() {
		if _, err := mgr.FlushNAT(ip); err != nil {
			d.log.Debug("conntrack NAT cleanup skipped", "ip", ip, "err", err)
		}
	}()
}

func (d *Daemon) inactiveWANIPsLocked() []string {
	active := d.engine.Active()
	activeIP := ""
	if d.lastWANIP != nil {
		activeIP = d.lastWANIP[active]
	}
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, iface := range d.ifaces {
		if iface == nil || iface.cfg.Name == active {
			continue
		}
		ip := ""
		if iface.link.Address != nil {
			ip = ipv4String(iface.link.Address.String())
		}
		if ip == "" && d.lastWANIP != nil {
			ip = d.lastWANIP[iface.cfg.Name]
		}
		if ip == "" || ip == activeIP || seen[ip] {
			continue
		}
		seen[ip] = true
		out = append(out, ip)
	}
	return out
}

// Conntrack returns live Docker / NAT conntrack compatibility status.
func (d *Daemon) Conntrack() api.ConntrackStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.conntrackStatusLocked()
}

// UpdateConntrack updates conntrack.mode and optionally flushes stale NAT entries
// for inactive WAN IPs.
func (d *Daemon) UpdateConntrack(req api.ConntrackRequest) error {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if mode != "" && mode != conntrack.ModeAuto && mode != conntrack.ModeOff {
		return fmt.Errorf("conntrack.mode must be auto or off")
	}
	if action != "" && action != "flush" {
		return fmt.Errorf("conntrack.action must be flush")
	}

	d.mu.Lock()
	if mode != "" {
		d.cfg.Conntrack.Mode = mode
		d.cfg.NormalizeConntrack()
	}
	path := d.cfgPath
	ctCfg := d.cfg.Conntrack
	mgr := d.conntrackManagerLocked()
	ips := d.inactiveWANIPsLocked()
	d.mu.Unlock()

	if mode != "" && path != "" {
		if err := config.UpdateConntrack(path, ctCfg); err != nil {
			d.log.Warn("could not persist conntrack.mode to config.yaml; keeping the runtime setting", "path", path, "err", err)
		}
	}
	if action == "flush" && mgr != nil {
		for _, ip := range ips {
			if _, err := mgr.FlushNAT(ip); err != nil {
				d.log.Debug("conntrack flush skipped", "ip", ip, "err", err)
			}
		}
	}
	return d.persistRuntimeState()
}
