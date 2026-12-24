//go:build linux

package route

import (
	"net"

	"github.com/vishvananda/netlink"
)

// ViewsFromNetlink converts kernel default routes into portable views.
func ViewsFromNetlink(routes []netlink.Route) []DefaultRouteView {
	out := make([]DefaultRouteView, 0, len(routes))
	for _, r := range routes {
		if !isDefault(r) {
			continue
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
	if err != nil {
		return nil
	}
	return GatewayForLink(ViewsFromNetlink(routes), linkIndex)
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
