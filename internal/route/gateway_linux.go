//go:build linux

package route

import (
	"net"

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
			if link, err := LinkByIndex(r.LinkIndex); err == nil && link.Attrs() != nil {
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
	routes, err := RouteList(nil, netlink.FAMILY_V4)
	if err == nil {
		if gw := GatewayForLink(ViewsFromNetlink(routes), linkIndex); gw != nil {
			return gw
		}
	}
	// NetworkManager DHCP/RA/static defaults are visible in /proc/net/route
	// even when a netlink dump omits the gateway.
	if linkIndex > 0 {
		if link, linkErr := LinkByIndex(linkIndex); linkErr == nil && link.Attrs() != nil {
			return ProcGateway(link.Attrs().Name)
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
