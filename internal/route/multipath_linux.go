//go:build linux

package route

import (
	"fmt"

	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/MatanBoo/netshift/internal/vpn"
	"github.com/vishvananda/netlink"
)

func (NetlinkManager) ReconcilePlan(plan Plan) error {
	hops := NormalizeHops(plan.Multipath)
	if MultipathReady(hops) {
		installed, err := installMultipath(plan.Metric, hops)
		if err != nil {
			return err
		}
		if installed {
			if err := clearPoolUnicastDefaults(hops, plan.Metric); err != nil {
				return err
			}
			for _, spec := range StandbySpecs(plan) {
				if err := ensureDefault(spec); err != nil {
					return err
				}
			}
			return nil
		}
		// Fewer than two nexthops resolved (USB flap, DHCP gap). Keep unicast
		// defaults instead of deleting the healthy WAN's active-metric route.
	}
	// Restore per-interface unicast defaults before deleting the ECMP route so
	// nexthop gateways remain discoverable during the transition.
	if err := (NetlinkManager{}).Reconcile(plan.Specs...); err != nil {
		return err
	}
	return deleteMultipathDefaults(plan.Metric)
}

func installMultipath(metric int, hops []Hop) (bool, error) {
	mp := make([]*netlink.NexthopInfo, 0, len(hops))
	for _, hop := range hops {
		if virtif.IsVirtualContainerOrVMInterface(hop.Iface) {
			continue
		}
		link, err := netlink.LinkByName(hop.Iface)
		if err != nil {
			continue
		}
		gw := hop.Gateway
		if gw == nil {
			gw = lookupGateway(link)
		}
		if gw == nil {
			gw = CachedGateway(hop.Iface)
		}
		if gw == nil {
			continue
		}
		RememberGateway(hop.Iface, gw)
		weight := hop.Weight
		if weight < 1 {
			weight = 1
		}
		mp = append(mp, &netlink.NexthopInfo{
			LinkIndex: link.Attrs().Index,
			Gw:        gw.To4(),
			Hops:      weight - 1, // kernel reports weight as hops+1
		})
	}
	if len(mp) < 2 {
		return false, nil
	}
	desired := netlink.Route{
		Dst:       defaultDst(),
		Priority:  metric,
		MultiPath: mp,
	}
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return false, fmt.Errorf("list routes for multipath: %w", err)
	}
	have := false
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) == 0 {
			continue
		}
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		if vpn.IsSplitDefault(r.Dst) || multipathHasVPN(r.MultiPath) {
			continue
		}
		if r.Priority != metric {
			continue
		}
		if multipathEqual(r.MultiPath, mp) {
			have = true
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return false, fmt.Errorf("delete stale multipath default: %w", err)
		}
	}
	if !have {
		if err := netlink.RouteReplace(&desired); err != nil {
			return false, fmt.Errorf("install multipath default metric %d: %w", metric, err)
		}
	}
	return true, nil
}

func clearPoolUnicastDefaults(hops []Hop, metric int) error {
	for _, hop := range hops {
		if virtif.IsVirtualContainerOrVMInterface(hop.Iface) {
			continue
		}
		link, err := netlink.LinkByName(hop.Iface)
		if err != nil {
			continue
		}
		routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
		if err != nil {
			return fmt.Errorf("list routes on %s: %w", hop.Iface, err)
		}
		for _, r := range routes {
			if vpn.ProtectedRoute(r.Table, r.Dst, hop.Iface, link.Type(), "") {
				continue
			}
			if !isDefault(r) || len(r.MultiPath) > 0 {
				continue
			}
			// Pool members must not keep a competing unicast default at the
			// active metric; the multipath route owns that priority.
			if r.Priority == metric || r.Priority < metric {
				if err := netlink.RouteDel(&r); err != nil {
					return fmt.Errorf("delete pool unicast default on %s: %w", hop.Iface, err)
				}
			}
		}
	}
	return nil
}

func deleteMultipathDefaults(metric int) error {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes to clear multipath: %w", err)
	}
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) == 0 {
			continue
		}
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		if vpn.IsSplitDefault(r.Dst) || multipathHasVPN(r.MultiPath) {
			continue
		}
		if metric > 0 && r.Priority != metric {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete multipath default: %w", err)
		}
	}
	return nil
}

func multipathHasVPN(hops []*netlink.NexthopInfo) bool {
	for _, hop := range hops {
		if hop == nil {
			continue
		}
		link, err := netlink.LinkByIndex(hop.LinkIndex)
		if err != nil || link.Attrs() == nil {
			continue
		}
		if vpn.IsVPNInterface(link.Attrs().Name, link.Type(), "") {
			return true
		}
	}
	return false
}

func multipathEqual(have []*netlink.NexthopInfo, want []*netlink.NexthopInfo) bool {
	if len(have) != len(want) {
		return false
	}
	used := make([]bool, len(have))
	for _, wantHop := range want {
		if wantHop == nil {
			return false
		}
		found := false
		for i, haveHop := range have {
			if used[i] || haveHop == nil {
				continue
			}
			if haveHop.LinkIndex == wantHop.LinkIndex && haveHop.Hops == wantHop.Hops && gwEqual(haveHop.Gw, wantHop.Gw) {
				used[i] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// ObserveMultipath returns the live IPv4 ECMP default route managed at any metric.
func (NetlinkManager) ObserveMultipath() (int, []Hop) {
	return observeMultipath(0)
}

// ObserveMultipathAt returns the live IPv4 ECMP default at metric.
func (NetlinkManager) ObserveMultipathAt(metric int) []Hop {
	_, hops := observeMultipath(metric)
	return hops
}

func observeMultipath(metric int) (int, []Hop) {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return 0, nil
	}
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) == 0 {
			continue
		}
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		if vpn.IsSplitDefault(r.Dst) || multipathHasVPN(r.MultiPath) {
			continue
		}
		if metric > 0 && r.Priority != metric {
			continue
		}
		hops := make([]Hop, 0, len(r.MultiPath))
		for _, nh := range r.MultiPath {
			if nh == nil {
				continue
			}
			link, err := netlink.LinkByIndex(nh.LinkIndex)
			if err != nil || link.Attrs() == nil {
				continue
			}
			weight := nh.Hops + 1
			if weight < 1 {
				weight = 1
			}
			hops = append(hops, Hop{Iface: link.Attrs().Name, Gateway: nh.Gw, Weight: weight})
		}
		if len(hops) > 0 {
			return r.Priority, hops
		}
	}
	return 0, nil
}

// BuildMultipathNexthops converts hops into netlink nexthop records. Tests use
// this to assert RTA_MULTIPATH construction without touching the kernel.
func BuildMultipathNexthops(indexes map[string]int, hops []Hop) []*netlink.NexthopInfo {
	hops = NormalizeHops(hops)
	out := make([]*netlink.NexthopInfo, 0, len(hops))
	for _, hop := range hops {
		if virtif.IsVirtualContainerOrVMInterface(hop.Iface) {
			continue
		}
		idx, ok := indexes[hop.Iface]
		if !ok {
			continue
		}
		weight := hop.Weight
		if weight < 1 {
			weight = 1
		}
		info := &netlink.NexthopInfo{LinkIndex: idx, Hops: weight - 1}
		if hop.Gateway != nil {
			info.Gw = hop.Gateway.To4()
		}
		out = append(out, info)
	}
	return out
}
