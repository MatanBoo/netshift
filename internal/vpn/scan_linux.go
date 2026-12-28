//go:build linux

package vpn

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// LiveScanner reads interfaces, routes, and rules from the running kernel.
type LiveScanner struct{}

func DefaultScanner() Scanner { return LiveScanner{} }

const scanTTL = 3 * time.Second

var scanCache struct {
	mu   sync.Mutex
	at   time.Time
	snap Snapshot
}

func (LiveScanner) Scan() Snapshot {
	scanCache.mu.Lock()
	defer scanCache.mu.Unlock()
	if !scanCache.at.IsZero() && time.Since(scanCache.at) < scanTTL {
		return scanCache.snap
	}
	links, _ := listLinks()
	names := make(map[int]string, len(links))
	for _, link := range links {
		names[link.Index] = link.Name
	}
	routes, _ := listAllRoutes(names)
	rules, _ := listRules()
	scanCache.snap = Analyze(links, routes, rules)
	scanCache.at = time.Now()
	return scanCache.snap
}

func listLinks() ([]LinkInfo, error) {
	raw, err := netlink.LinkList()
	if err != nil {
		return nil, err
	}
	out := make([]LinkInfo, 0, len(raw))
	for _, link := range raw {
		attrs := link.Attrs()
		if attrs == nil {
			continue
		}
		out = append(out, LinkInfo{
			Name:   attrs.Name,
			Type:   link.Type(),
			Driver: linkDriver(attrs.Name),
			Up:     attrs.Flags&net.FlagUp != 0,
			Index:  attrs.Index,
		})
	}
	return out, nil
}

func listAllRoutes(names map[int]string) ([]RouteInfo, error) {
	filter := &netlink.Route{Table: unix.RT_TABLE_UNSPEC}
	raw, err := netlink.RouteListFiltered(netlink.FAMILY_V4, filter, netlink.RT_FILTER_TABLE)
	if err != nil {
		return nil, err
	}
	out := make([]RouteInfo, 0, len(raw))
	for _, r := range raw {
		info := RouteInfo{Table: r.Table, Gateway: ipString(r.Gw)}
		if r.Dst == nil {
			info.Default = true
			info.Dst = "0.0.0.0/0"
			info.Prefix = 0
		} else {
			info.Dst = r.Dst.String()
			ones, _ := r.Dst.Mask.Size()
			info.Prefix = ones
			info.Default = ones == 0
		}
		if r.LinkIndex > 0 {
			info.Iface = names[r.LinkIndex]
		}
		out = append(out, info)
	}
	return out, nil
}

func listRules() ([]RuleInfo, error) {
	raw, err := netlink.RuleList(netlink.FAMILY_V4)
	if err != nil {
		return nil, err
	}
	out := make([]RuleInfo, 0, len(raw))
	for _, rule := range raw {
		out = append(out, RuleInfo{Table: rule.Table, Priority: rule.Priority, Mark: rule.Mark})
	}
	return out, nil
}

func linkDriver(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	target, err := os.Readlink(filepath.Join("/sys/class/net", name, "device", "driver"))
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}

func ipString(ip net.IP) string {
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// LiveTable rewrites main-table /32 routes through netlink.
type LiveTable struct{}

func DefaultTable() Table { return LiveTable{} }

func (LiveTable) ListHostRoutes() ([]HostRoute, error) {
	raw, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return nil, err
	}
	out := make([]HostRoute, 0)
	for _, r := range raw {
		if !IsMainTable(r.Table) || r.Dst == nil || !IsHostRoute(r.Dst) {
			continue
		}
		rt := HostRoute{
			Dest:    append(net.IP(nil), r.Dst.IP.To4()...),
			Gateway: append(net.IP(nil), r.Gw.To4()...),
			Metric:  r.Priority,
			Table:   r.Table,
		}
		if r.LinkIndex > 0 {
			if link, err := netlink.LinkByIndex(r.LinkIndex); err == nil && link.Attrs() != nil {
				rt.Iface = link.Attrs().Name
			}
		}
		if IsVPNInterface(rt.Iface, "", "") {
			continue
		}
		if UnsafeHostDest(rt.Dest, Scope{}) {
			continue
		}
		out = append(out, rt)
	}
	return out, nil
}

func (LiveTable) ReplaceHostRoute(next HostRoute) error {
	if next.Dest == nil || next.Dest.To4() == nil || strings.TrimSpace(next.Iface) == "" {
		return nil
	}
	if UnsafeHostDest(next.Dest, Scope{}) {
		return nil
	}
	if IsVPNInterface(next.Iface, "", "") {
		return nil
	}
	link, err := netlink.LinkByName(next.Iface)
	if err != nil {
		return err
	}
	dst := &net.IPNet{IP: next.Dest.To4(), Mask: net.CIDRMask(32, 32)}
	existing, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	for _, r := range existing {
		if !IsMainTable(r.Table) || r.Dst == nil || !IsHostRoute(r.Dst) {
			continue
		}
		if r.Dst.IP.To4() == nil || !r.Dst.IP.To4().Equal(next.Dest.To4()) {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return err
		}
	}
	route := netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       dst,
		Priority:  next.Metric,
		Table:     unix.RT_TABLE_MAIN,
	}
	if next.Gateway != nil {
		route.Gw = next.Gateway.To4()
	}
	return netlink.RouteReplace(&route)
}
