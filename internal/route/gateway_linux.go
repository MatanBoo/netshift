//go:build linux

package route

import (
	"net"
	"strings"

	"github.com/MatanBoo/netshift/internal/vpn"
	"github.com/vishvananda/netlink"
)

// ViewsFromNetlink converts kernel default routes into portable views.
func ViewsFromNetlink(routes []netlink.Route) []DefaultRouteView {
	out := make([]DefaultRouteView, 0, len(routes))
	for _, r := range routes {
		if !isDefault(r) {
			continue
		}
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		if vpn.IsSplitDefault(r.Dst) {
			continue
		}
		if r.LinkIndex > 0 {
			if link, err := netlink.LinkByIndex(r.LinkIndex); err == nil && link.Attrs() != nil {
				if vpn.IsVPNInterface(link.Attrs().Name, link.Type(), "") {
					continue
				}
			}
		}
		view := DefaultRouteView{LinkIndex: r.LinkIndex, Gateway: r.Gw}
		for _, nh := range r.MultiPath {
			if nh == nil {
				continue
			}
			view.Multipath = append(view.Multipath, PathHop{LinkIndex: nh.LinkIndex, Gateway: nh.Gw})
		}
		out = append(out, view)
	}
	return out
}

// LookupDefaultGateway finds the IPv4 default gateway for a link index.
// The dump lists every main-table route so ECMP defaults (LinkIndex 0) are visible.
func LookupDefaultGateway(linkIndex int) net.IP {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err == nil {
		if gw := GatewayForLink(ViewsFromNetlink(routes), linkIndex); gw != nil {
			return gw
		}
	}
	// NetworkManager DHCP/RA/static defaults are visible in /proc/net/route
	// even when a netlink dump omits the gateway.
	if linkIndex > 0 {
		if link, linkErr := netlink.LinkByIndex(linkIndex); linkErr == nil && link.Attrs() != nil {
			return ProcGateway(link.Attrs().Name)
		}
	}
	return nil
}

// RefreshLinkGateway records gw and rewrites this link's default nexthop when
// DHCP renews onto a different router address. Unicast defaults keep their
// metric; ECMP members update the matching multipath hop.
func RefreshLinkGateway(iface string, gw net.IP) error {
	iface = strings.TrimSpace(iface)
	v4 := ipv4Gateway(gw)
	if iface == "" || v4 == nil {
		return nil
	}
	if vpn.IsVPNInterface(iface, "", "") {
		return nil
	}
	RememberGateway(iface, v4)
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return nil
	}
	idx := link.Attrs().Index
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if !isDefault(r) {
			continue
		}
		if vpn.ProtectedRoute(r.Table, r.Dst, "", "", "") && (r.Table != 0 && r.Table != 254) {
			continue
		}
		if vpn.IsSplitDefault(r.Dst) {
			continue
		}
		if len(r.MultiPath) > 0 {
			changed := false
			next := r
			next.MultiPath = make([]*netlink.NexthopInfo, 0, len(r.MultiPath))
			for _, nh := range r.MultiPath {
				if nh == nil {
					continue
				}
				cp := *nh
				if cp.LinkIndex == idx && !gwEqual(cp.Gw, v4) {
					cp.Gw = append(net.IP(nil), v4...)
					changed = true
				}
				next.MultiPath = append(next.MultiPath, &cp)
			}
			if !changed {
				continue
			}
			if err := netlink.RouteReplace(&next); err != nil {
				return err
			}
			continue
		}
		if r.LinkIndex != idx || gwEqual(r.Gw, v4) {
			continue
		}
		updated := r
		updated.Gw = append(net.IP(nil), v4...)
		if err := netlink.RouteReplace(&updated); err != nil {
			return err
		}
	}
	return nil
}

func lookupGateway(link netlink.Link) net.IP {
	if link == nil || link.Attrs() == nil {
		return nil
	}
	name := link.Attrs().Name
	if gw := LookupDefaultGateway(link.Attrs().Index); gw != nil {
		RememberGateway(name, gw)
		return gw
	}
	return CachedGateway(name)
}
