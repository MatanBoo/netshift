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
	for i, rt := range m.Routes {
		if rt.Dest != nil && next.Dest != nil && rt.Dest.Equal(next.Dest) {
			m.Routes[i] = next
			return nil
		}
	}
	m.Routes = append(m.Routes, next)
	return nil
}

// PlanMigration returns /32 routes that currently pin a VPN endpoint via
// fromWAN and must move to toWAN.
func PlanMigration(mode string, snap Snapshot, fromWAN, toWAN string, routes []HostRoute, wanNames []string) []HostRoute {
	fromWAN = strings.TrimSpace(fromWAN)
	toWAN = strings.TrimSpace(toWAN)
	if fromWAN == "" || toWAN == "" || fromWAN == toWAN {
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
	if len(wan) > 0 && !wan[fromWAN] {
		return nil
	}
	out := make([]HostRoute, 0)
	seen := map[string]bool{}
	for _, rt := range routes {
		if !IsMainTable(rt.Table) {
			continue
		}
		if strings.TrimSpace(rt.Iface) != fromWAN {
			continue
		}
		if rt.Dest == nil || rt.Dest.To4() == nil {
			continue
		}
		if IsVPNInterface(rt.Iface, "", "") {
			continue
		}
		key := rt.Dest.To4().String()
		if seen[key] {
			continue
		}
		seen[key] = true
		next := rt
		next.Iface = toWAN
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
