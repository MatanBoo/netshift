//go:build linux

package route

import (
	"fmt"
	"net"

	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/MatanBoo/netshift/internal/vpn"
	"github.com/vishvananda/netlink"
)

// NetlinkManager adjusts default-route metrics without bringing links down.
type NetlinkManager struct{}

func (NetlinkManager) Apply(specs ...Spec) error {
	return NetlinkManager{}.Reconcile(specs...)
}

func (NetlinkManager) Reconcile(specs ...Spec) error {
	for _, spec := range specs {
		if err := ensureDefault(spec); err != nil {
			return err
		}
	}
	return nil
}

func ensureDefault(spec Spec) error {
	if spec.Iface == "" {
		return nil
	}
	if virtif.IsVirtualContainerOrVMInterface(spec.Iface) {
		return nil
	}
	link, err := netlink.LinkByName(spec.Iface)
	if err != nil {
		// Interface may disappear during USB tether flaps; retry on the next reconcile.
		return nil
	}
	gw := spec.Gateway
	if gw == nil {
		gw = lookupGateway(link)
	}
	if gw == nil {
		gw = CachedGateway(spec.Iface)
	}
	if gw == nil {
		return nil
	}
	RememberGateway(spec.Iface, gw)

	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes on %s: %w", spec.Iface, err)
	}

	var defaults []netlink.Route
	for _, r := range routes {
		if vpn.ProtectedRoute(r.Table, r.Dst, spec.Iface, link.Type(), "") {
			continue
		}
		if isDefault(r) && len(r.MultiPath) == 0 {
			defaults = append(defaults, r)
		}
	}

	desired := netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       defaultDst(),
		Gw:        gw.To4(),
		Priority:  spec.Metric,
	}

	haveDesired := false
	for _, r := range defaults {
		if r.Priority == spec.Metric && gwEqual(r.Gw, gw) {
			haveDesired = true
			break
		}
	}
	// Install the desired default before deleting stale ones so a failed
	// replace cannot leave the host without a working default route.
	if !haveDesired {
		if err := netlink.RouteReplace(&desired); err != nil {
			return fmt.Errorf("install default route on %s metric %d: %w", spec.Iface, spec.Metric, err)
		}
	}
	for _, r := range defaults {
		if r.Priority == spec.Metric && gwEqual(r.Gw, gw) {
			continue
		}
		// Keep the last default route on the host. Metric changes must not
		// take the primary WAN offline while a replacement is installed.
		if onlyDefaultLeft(r) {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete stale default route on %s metric %d: %w", spec.Iface, r.Priority, err)
		}
	}
	return nil
}

func isDefault(r netlink.Route) bool {
	if r.Dst == nil {
		return true
	}
	ones, bits := r.Dst.Mask.Size()
	return bits == 32 && ones == 0
}

func defaultDst() *net.IPNet {
	return &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)}
}

func gwEqual(a, b net.IP) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.To4().Equal(b.To4())
}
