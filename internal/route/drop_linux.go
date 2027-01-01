//go:build linux

package route

import (
	"fmt"

	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/MatanBoo/netshift/internal/vpn"
	"github.com/vishvananda/netlink"
)

// DropDefaults deletes unicast IPv4 default routes on ifaces that netshift
// no longer manages. VPN, multipath, and container routes are left alone.
func (NetlinkManager) DropDefaults(ifaces ...string) error {
	var first error
	for _, iface := range uniqueDropNames(ifaces) {
		if err := dropIfaceDefaults(iface); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func dropIfaceDefaults(iface string) error {
	if iface == "" || virtif.IsVirtualContainerOrVMInterface(iface) {
		return nil
	}
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return nil
	}
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes on %s: %w", iface, err)
	}
	for _, r := range routes {
		if vpn.ProtectedRoute(r.Table, r.Dst, iface, link.Type(), "") {
			continue
		}
		if !isDefault(r) || len(r.MultiPath) > 0 {
			continue
		}
		// Never delete the last default route. A disappearing backup must
		// not take the primary WAN offline.
		if onlyDefaultLeft(r) {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete stale default route on %s metric %d: %w", iface, r.Priority, err)
		}
	}
	ForgetGateway(iface)
	return nil
}

func onlyDefaultLeft(netlink.Route) bool {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return true
	}
	count := 0
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) > 0 {
			continue
		}
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		count++
	}
	return count <= 1
}
