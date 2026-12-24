//go:build linux

package route

import (
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
)

func (NetlinkManager) ReconcilePlan(plan Plan) error {
	hops := NormalizeHops(plan.Multipath)
	if MultipathReady(hops) {
		if err := installMultipath(plan.Metric, hops); err != nil {
			return err
		}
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
	if err := deleteMultipathDefaults(); err != nil {
		return err
	}
	return NetlinkManager{}.Reconcile(plan.Specs...)
}

func installMultipath(metric int, hops []Hop) error {
	resolved := make([]Hop, 0, len(hops))
	mp := make([]*netlink.NexthopInfo, 0, len(hops))
	for _, hop := range hops {
		link, err := netlink.LinkByName(hop.Iface)
		if err != nil {
			continue
		}
		gw := hop.Gateway
		if gw == nil {
			gw = lookupGateway(link)
		}
		if gw == nil {
			continue
		}
		weight := hop.Weight
		if weight < 1 {
			weight = 1
		}
		resolved = append(resolved, Hop{Iface: hop.Iface, Gateway: gw, Weight: weight})
		mp = append(mp, &netlink.NexthopInfo{
			LinkIndex: link.Attrs().Index,
			Gw:        gw.To4(),
			Hops:      weight - 1, // kernel reports weight as hops+1
		})
	}
	if len(mp) < 2 {
		return deleteMultipathDefaults()
	}
	desired := netlink.Route{
		Dst:       defaultDst(),
		Priority:  metric,
		MultiPath: mp,
	}
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes for multipath: %w", err)
	}
	have := false
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) == 0 {
			continue
		}
		if r.Priority == metric && multipathEqual(r.MultiPath, mp) {
			have = true
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete stale multipath default: %w", err)
		}
	}
	if !have {
		if err := netlink.RouteReplace(&desired); err != nil {
			return fmt.Errorf("install multipath default metric %d: %w", metric, err)
		}
	}
	return nil
}

func clearPoolUnicastDefaults(hops []Hop, metric int) error {
	for _, hop := range hops {
		link, err := netlink.LinkByName(hop.Iface)
		if err != nil {
			continue
		}
		routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
		if err != nil {
			return fmt.Errorf("list routes on %s: %w", hop.Iface, err)
		}
		for _, r := range routes {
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

func deleteMultipathDefaults() error {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list routes to clear multipath: %w", err)
	}
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) == 0 {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return fmt.Errorf("delete multipath default: %w", err)
		}
	}
	return nil
}

func lookupGateway(link netlink.Link) (gw net.IP) {
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return nil
	}
	for _, r := range routes {
		if isDefault(r) && r.Gw != nil {
			return r.Gw
		}
	}
	return nil
}

func multipathEqual(have []*netlink.NexthopInfo, want []*netlink.NexthopInfo) bool {
	if len(have) != len(want) {
		return false
	}
	for i := range want {
		if have[i] == nil || want[i] == nil {
			return false
		}
		if have[i].LinkIndex != want[i].LinkIndex || have[i].Hops != want[i].Hops || !gwEqual(have[i].Gw, want[i].Gw) {
			return false
		}
	}
	return true
}

// BuildMultipathNexthops converts hops into netlink nexthop records. Tests use
// this to assert RTA_MULTIPATH construction without touching the kernel.
func BuildMultipathNexthops(indexes map[string]int, hops []Hop) []*netlink.NexthopInfo {
	hops = NormalizeHops(hops)
	out := make([]*netlink.NexthopInfo, 0, len(hops))
	for _, hop := range hops {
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
