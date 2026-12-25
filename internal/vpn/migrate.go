package vpn

import (
	"net"
	"strings"
)

// HostRoute is one IPv4 /32 route in the main table.
type HostRoute struct {
	Dest    net.IP
	Iface   string
	Gateway net.IP
	Metric  int
	Table   int
}

// Scope is the local address space that endpoint migration must never touch.
type Scope struct {
	Local []net.IP
	Nets  []*net.IPNet
}

// Table lists and rewrites main-table host routes. Tests inject MemoryTable.
type Table interface {
	ListHostRoutes() ([]HostRoute, error)
	ReplaceHostRoute(HostRoute) error
}

// MemoryTable is an in-process host-route table for unit tests.
type MemoryTable struct {
	Routes []HostRoute
	Err    error
}

func (m *MemoryTable) ListHostRoutes() ([]HostRoute, error) {
	if m.Err != nil {
		return nil, m.Err
	}
	out := make([]HostRoute, len(m.Routes))
	copy(out, m.Routes)
	return out, nil
}

func (m *MemoryTable) ReplaceHostRoute(next HostRoute) error {
	if m.Err != nil {
		return m.Err
	}
	if UnsafeHostDest(next.Dest, Scope{}) {
		return nil
	}
	kept := m.Routes[:0]
	replaced := false
	for _, rt := range m.Routes {
		if rt.Dest != nil && next.Dest != nil && rt.Dest.Equal(next.Dest) {
			if !replaced {
				kept = append(kept, next)
				replaced = true
			}
			continue
		}
		kept = append(kept, rt)
	}
	if !replaced {
		kept = append(kept, next)
	}
	m.Routes = kept
	return nil
}

// UnsafeHostDest reports destinations that must never be rewritten as VPN
// endpoints: loopback, unspecified, multicast, broadcast, link-local, and any
// address that belongs to a local WAN, gateway, or connected subnet.
func UnsafeHostDest(ip net.IP, scope Scope) bool {
	v4 := ip.To4()
	if v4 == nil {
		return true
	}
	if v4.IsLoopback() || v4.IsUnspecified() || v4.IsMulticast() || v4.IsLinkLocalUnicast() || v4.Equal(net.IPv4bcast) {
		return true
	}
	for _, local := range scope.Local {
		if local != nil && local.To4() != nil && local.To4().Equal(v4) {
			return true
		}
	}
	for _, n := range scope.Nets {
		if n != nil && n.Contains(v4) {
			return true
		}
	}
	return false
}

// PlanMigration returns VPN endpoint /32 routes that currently pin a tunnel
// server via a physical WAN other than activeWAN and must follow failover.
func PlanMigration(mode string, snap Snapshot, activeWAN string, routes []HostRoute, wanNames []string, scope Scope) []HostRoute {
	activeWAN = strings.TrimSpace(activeWAN)
	if activeWAN == "" {
		return nil
	}
	if !ShouldMigrateEndpoints(mode, snap) {
		return nil
	}
	wan := map[string]bool{}
	for _, name := range wanNames {
		name = strings.TrimSpace(name)
		if name != "" {
			wan[name] = true
		}
	}
	if len(wan) > 0 && !wan[activeWAN] {
		return nil
	}
	allowed := map[string]bool{}
	for _, ep := range snap.Endpoints {
		dest := strings.TrimSpace(ep.Dest)
		if dest == "" {
			continue
		}
		ip := net.ParseIP(dest)
		if ip == nil || UnsafeHostDest(ip, scope) {
			continue
		}
		allowed[ip.To4().String()] = true
	}
	if len(allowed) == 0 {
		return nil
	}
	out := make([]HostRoute, 0)
	seen := map[string]bool{}
	for _, rt := range routes {
		if !IsMainTable(rt.Table) {
			continue
		}
		iface := strings.TrimSpace(rt.Iface)
		if iface == "" || iface == activeWAN {
			continue
		}
		if len(wan) > 0 && !wan[iface] {
			continue
		}
		if rt.Dest == nil || rt.Dest.To4() == nil {
			continue
		}
		if IsVPNInterface(iface, "", "") {
			continue
		}
		if UnsafeHostDest(rt.Dest, scope) {
			continue
		}
		key := rt.Dest.To4().String()
		if !allowed[key] || seen[key] {
			continue
		}
		seen[key] = true
		next := rt
		next.Iface = activeWAN
		next.Dest = append(net.IP(nil), rt.Dest.To4()...)
		out = append(out, next)
	}
	return out
}

// ApplyMigration rewrites planned /32 routes onto the new WAN and gateway.
func ApplyMigration(table Table, planned []HostRoute, gateway net.IP) ([]EndpointRoute, error) {
	if table == nil || len(planned) == 0 {
		return nil, nil
	}
	migrated := make([]EndpointRoute, 0, len(planned))
	for _, rt := range planned {
		next := rt
		if gateway != nil {
			next.Gateway = gateway.To4()
		}
		if err := table.ReplaceHostRoute(next); err != nil {
			return migrated, err
		}
		ep := EndpointRoute{Iface: next.Iface, Migrated: true, Metric: next.Metric}
		if next.Dest != nil {
			ep.Dest = next.Dest.String()
		}
		if next.Gateway != nil {
			ep.Gateway = next.Gateway.String()
		}
		migrated = append(migrated, ep)
	}
	return migrated, nil
}
