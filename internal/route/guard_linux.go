//go:build linux

package route

import (
	"fmt"

	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/vishvananda/netlink"
)

// HasIPv4Default reports whether the main table currently has a usable IPv4 default.
func HasIPv4Default() bool {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return false
	}
	for _, view := range ViewsFromNetlink(routes) {
		if view.Gateway != nil || len(view.Multipath) > 0 || view.LinkIndex > 0 {
			return true
		}
	}
	return ProcHasDefault()
}

func (NetlinkManager) HasDefault() bool {
	return HasIPv4Default()
}

func (NetlinkManager) EnsureDefault(specs ...Spec) error {
	return EnsureHostDefault(specs...)
}

// EnsureHostDefault installs a default route on the first usable spec when the
// host currently has none. Existing defaults are left untouched.
func EnsureHostDefault(specs ...Spec) error {
	if HasIPv4Default() {
		return nil
	}
	var last error
	for _, spec := range usableSpecs(specs) {
		if virtif.IsVirtualContainerOrVMInterface(spec.Iface) {
			continue
		}
		if spec.Gateway == nil {
			spec.Gateway = CachedGateway(spec.Iface)
		}
		if spec.Gateway == nil {
			spec.Gateway = ProcGateway(spec.Iface)
		}
		if spec.Metric <= 0 {
			spec.Metric = 100
		}
		if err := ensureDefault(spec); err != nil {
			last = err
			continue
		}
		if HasIPv4Default() {
			return nil
		}
	}
	if last != nil {
		return last
	}
	if HasIPv4Default() {
		return nil
	}
	return fmt.Errorf("no usable WAN gateway available to restore a default route")
}
