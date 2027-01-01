//go:build linux

package ipv6

import (
	"fmt"
	"net"

	"github.com/MatanBoo/netshift/internal/route"
	"github.com/vishvananda/netlink"
)

type netlinkTable struct{}

func defaultTable() Table { return netlinkTable{} }

func tableIsLive(t Table) bool {
	_, ok := t.(netlinkTable)
	return ok
}

func (netlinkTable) Inspect(names []string) ([]LinkState, error) {
	out := make([]LinkState, 0, len(names))
	for _, name := range names {
		st, err := inspectLink(name)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func inspectLink(name string) (LinkState, error) {
	st := LinkState{Name: name}
	if ProtectedInterface(name, "", "") {
		return st, nil
	}
	link, err := route.LinkByName(name)
	if err != nil {
		return st, nil
	}
	if link.Attrs() != nil {
		st.LinkType = link.Type()
		if ProtectedInterface(name, st.LinkType, "") {
			return st, nil
		}
	}
	addrs, err := route.AddrList(link, netlink.FAMILY_V6)
	if err == nil {
		st.GlobalAddr = pickGlobalAddr(addrs)
	}
	routes, err := route.RouteList(link, netlink.FAMILY_V6)
	if err != nil {
		return st, fmt.Errorf("list ipv6 routes on %s: %w", name, err)
	}
	for _, r := range routes {
		if ProtectedRoute(r.Table, r.Dst, name, st.LinkType, "") {
			continue
		}
		if !isDefault6(r) || len(r.MultiPath) > 0 {
			continue
		}
		st.HasDefault = true
		st.Gateway = cloneIP(r.Gw)
		st.Metric = r.Priority
		st.Protocol = int(r.Protocol)
		st.Flags = int(r.Flags)
		st.Table = r.Table
		if st.Gateway != nil {
			route.RememberGateway6(name, st.Gateway)
		} else if cached := route.CachedGateway6(name); cached != nil {
			st.Gateway = cached
		}
		break
	}
	if !st.HasDefault {
		if cached := route.CachedGateway6(name); cached != nil {
			st.Gateway = cached
		}
	}
	return st, nil
}

func (netlinkTable) SetDefault(iface string, gw net.IP, metric int) error {
	if ProtectedInterface(iface, "", "") {
		return nil
	}
	link, err := route.LinkByName(iface)
	if err != nil {
		return nil
	}
	if ProtectedInterface(iface, link.Type(), "") {
		return nil
	}
	if gw == nil {
		gw = lookupGateway6(link)
	}
	if gw == nil {
		gw = route.CachedGateway6(iface)
	}
	if gw == nil {
		return nil
	}
	route.RememberGateway6(iface, gw)

	routes, err := route.RouteList(link, netlink.FAMILY_V6)
	if err != nil {
		return fmt.Errorf("list ipv6 routes on %s: %w", iface, err)
	}
	desired := netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       defaultDst6(),
		Gw:        cloneIP(gw),
		Priority:  metric,
	}
	haveDesired := false
	for _, r := range routes {
		if ProtectedRoute(r.Table, r.Dst, iface, link.Type(), "") {
			continue
		}
		if !isDefault6(r) || len(r.MultiPath) > 0 {
			continue
		}
		if r.Priority == metric && route.Gateway6Equal(r.Gw, gw) {
			haveDesired = true
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete stale ipv6 default route on %s metric %d: %w", iface, r.Priority, err)
		}
	}
	if !haveDesired {
		if err := netlink.RouteReplace(&desired); err != nil {
			return fmt.Errorf("install ipv6 default route on %s metric %d: %w", iface, metric, err)
		}
	}
	return nil
}

func (netlinkTable) DeleteDefault(iface string) error {
	if ProtectedInterface(iface, "", "") {
		return nil
	}
	link, err := route.LinkByName(iface)
	if err != nil {
		return nil
	}
	if ProtectedInterface(iface, link.Type(), "") {
		return nil
	}
	routes, err := route.RouteList(link, netlink.FAMILY_V6)
	if err != nil {
		return fmt.Errorf("list ipv6 routes on %s: %w", iface, err)
	}
	for _, r := range routes {
		if ProtectedRoute(r.Table, r.Dst, iface, link.Type(), "") {
			continue
		}
		if !isDefault6(r) || len(r.MultiPath) > 0 {
			continue
		}
		if r.Gw != nil {
			route.RememberGateway6(iface, r.Gw)
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("suppress ipv6 default route on %s: %w", iface, err)
		}
	}
	return nil
}

func (netlinkTable) RestoreDefault(saved SavedDefault) error {
	if ProtectedInterface(saved.Iface, "", "") {
		return nil
	}
	gw := saved.Gateway
	if gw == nil {
		gw = route.CachedGateway6(saved.Iface)
	}
	metric := saved.Metric
	if metric < 0 {
		metric = 0
	}
	return netlinkTable{}.SetDefault(saved.Iface, gw, metric)
}

func lookupGateway6(link netlink.Link) net.IP {
	if link == nil || link.Attrs() == nil {
		return nil
	}
	name := link.Attrs().Name
	routes, err := route.RouteList(link, netlink.FAMILY_V6)
	if err == nil {
		for _, r := range routes {
			if ProtectedRoute(r.Table, r.Dst, name, link.Type(), "") {
				continue
			}
			if isDefault6(r) && r.Gw != nil {
				route.RememberGateway6(name, r.Gw)
				return cloneIP(r.Gw)
			}
		}
	}
	return route.CachedGateway6(name)
}

func pickGlobalAddr(addrs []netlink.Addr) net.IP {
	var ula net.IP
	for _, addr := range addrs {
		if addr.IP == nil {
			continue
		}
		ip := addr.IP
		if ip.To4() != nil {
			continue
		}
		if route.IsGlobalIPv6(ip) {
			if ip.IsGlobalUnicast() && ip[0]&0xfe != 0xfc {
				return cloneIP(ip)
			}
			if ula == nil {
				ula = cloneIP(ip)
			}
		}
	}
	return ula
}

func isDefault6(r netlink.Route) bool {
	if r.Dst == nil {
		return r.Gw == nil || r.Gw.To4() == nil
	}
	return route.IsIPv6Default(r.Dst)
}

func defaultDst6() *net.IPNet {
	return &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)}
}
