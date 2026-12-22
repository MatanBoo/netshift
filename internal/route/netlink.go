//go:build linux

package route

import (
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
)

// NetlinkManager adjusts default-route metrics without bringing links down.
type NetlinkManager struct{}

func (NetlinkManager) Apply(active Spec, standby Spec) error {
	return NetlinkManager{}.Reconcile(active, standby)
}

func (NetlinkManager) Reconcile(active Spec, standby Spec) error {
	if err := ensureDefault(active); err != nil {
		return err
	}
	if err := ensureDefault(standby); err != nil {
		return err
	}
	return nil
}

func ensureDefault(spec Spec) error {
	if spec.Iface == "" {
		return nil
	}
	link, err := netlink.LinkByName(spec.Iface)
	if err != nil {
		// Interface may disappear during USB tether flaps; retry on the next reconcile.
		return nil
	}
	gw := spec.Gateway
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes on %s: %w", spec.Iface, err)
	}

	var defaults []netlink.Route
	for _, r := range routes {
		if isDefault(r) {
			defaults = append(defaults, r)
			if gw == nil && r.Gw != nil {
				gw = r.Gw
			}
		}
	}
	if gw == nil {
		return nil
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
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete stale default route on %s metric %d: %w", spec.Iface, r.Priority, err)
		}
	}
	if !haveDesired {
		if err := netlink.RouteReplace(&desired); err != nil {
			return fmt.Errorf("install default route on %s metric %d: %w", spec.Iface, spec.Metric, err)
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
