//go:build linux

package route

import (
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/vishvananda/netlink"
)

// SavedDefault is a default route the daemon must be able to put back.
type SavedDefault struct {
	Iface    string
	Gateway  net.IP
	Metric   int
	Protocol int
}

// ListSavedDefaults snapshots main-table unicast IPv4 defaults.
func ListSavedDefaults() []SavedDefault {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return procSavedDefaults()
	}
	var out []SavedDefault
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) > 0 {
			continue
		}
		if r.Table != 0 && r.Table != 254 {
			continue
		}
		if r.LinkIndex <= 0 || r.Gw == nil {
			continue
		}
		link, err := netlink.LinkByIndex(r.LinkIndex)
		if err != nil || link.Attrs() == nil {
			continue
		}
		out = append(out, SavedDefault{
			Iface:    link.Attrs().Name,
			Gateway:  append(net.IP(nil), r.Gw.To4()...),
			Metric:   r.Priority,
			Protocol: int(r.Protocol),
		})
	}
	if len(out) == 0 {
		return procSavedDefaults()
	}
	return out
}

func procSavedDefaults() []SavedDefault {
	var out []SavedDefault
	for _, row := range ProcDefaults() {
		if row.Gateway == nil {
			continue
		}
		out = append(out, SavedDefault{Iface: row.Iface, Gateway: row.Gateway, Metric: row.Metric})
	}
	return out
}

// InstallDesktopDefault adds a default route without deleting any existing one.
func InstallDesktopDefault(iface string, gw net.IP, metric int) error {
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return err
	}
	v4 := ipv4Gateway(gw)
	if v4 == nil {
		return fmt.Errorf("no gateway for %s", iface)
	}
	route := netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       defaultDst(),
		Gw:        v4,
		Priority:  metric,
	}
	if err := netlink.RouteReplace(&route); err != nil {
		return fmt.Errorf("install desktop default on %s metric %d: %w", iface, metric, err)
	}
	return nil
}

// DeleteDesktopDefault removes only the route netshift itself added.
func DeleteDesktopDefault(iface string, gw net.IP, metric int) error {
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return nil
	}
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) > 0 {
			continue
		}
		if r.Priority != metric || !gwEqual(r.Gw, gw) {
			continue
		}
		// NetworkManager DHCP defaults stay owned by NetworkManager.
		if int(r.Protocol) == dhcpRouteProtocol {
			continue
		}
		// Never delete the last default route on the host.
		if onlyDefaultLeft(r) {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return err
		}
	}
	return nil
}

// RaiseDefaultMetric installs gw at metric and removes better defaults on the
// same interface, so a backup lease cannot beat a healthy primary.
func RaiseDefaultMetric(iface string, gw net.IP, metric int) error {
	if err := InstallDesktopDefault(iface, gw, metric); err != nil {
		return err
	}
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return nil
	}
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) > 0 {
			continue
		}
		if r.Priority >= metric {
			continue
		}
		if int(r.Protocol) == dhcpRouteProtocol {
			continue
		}
		if onlyDefaultLeft(r) {
			continue
		}
		if err := netlink.RouteDel(&r); err != nil {
			return err
		}
	}
	return nil
}

// RestoreSavedDefault puts back a route that was present before netshift acted.
func RestoreSavedDefault(saved SavedDefault) error {
	if saved.Iface == "" || saved.Gateway == nil {
		return fmt.Errorf("incomplete saved default route")
	}
	link, err := netlink.LinkByName(saved.Iface)
	if err != nil {
		return err
	}
	route := netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       defaultDst(),
		Gw:        saved.Gateway.To4(),
		Priority:  saved.Metric,
	}
	if saved.Protocol > 0 {
		route.Protocol = netlink.RouteProtocol(saved.Protocol)
	}
	if err := netlink.RouteReplace(&route); err != nil {
		return fmt.Errorf("restore default route on %s: %w", saved.Iface, err)
	}
	return nil
}

// IfaceCarrier reports whether the kernel says the link has carrier.
func IfaceCarrier(iface string) bool {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return false
	}
	data, err := os.ReadFile("/sys/class/net/" + iface + "/carrier")
	if err != nil {
		link, linkErr := netlink.LinkByName(iface)
		if linkErr != nil || link.Attrs() == nil {
			return false
		}
		return link.Attrs().OperState == netlink.OperUp
	}
	return strings.TrimSpace(string(data)) == "1"
}

// LowestDefaultMetric returns the lowest metric among current defaults, or 0.
func LowestDefaultMetric() int {
	return LowestDefaultMetricExcept("", nil, 0)
}

const dhcpRouteProtocol = 16

// LowestDefaultMetricExcept ignores every default on iface so a backup route
// cannot hide the primary metric or climb by one on each commit.
func LowestDefaultMetricExcept(iface string, gw net.IP, metric int) int {
	best := 0
	for _, row := range ListSavedDefaults() {
		if iface != "" && row.Iface == iface {
			continue
		}
		if best == 0 || (row.Metric > 0 && row.Metric < best) {
			best = row.Metric
		}
	}
	return best
}

// GatewayOnLink reports whether gw is on a subnet currently assigned to iface.
func GatewayOnLink(iface string, gw net.IP) bool {
	if iface == "" || gw == nil {
		return false
	}
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return false
	}
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return false
	}
	v4 := gw.To4()
	for _, addr := range addrs {
		if addr.IPNet != nil && addr.IPNet.Contains(v4) {
			return true
		}
	}
	return false
}

// BackupDefaultIsOSOwned reports whether iface has a NetworkManager DHCP default.
func BackupDefaultIsOSOwned(iface string) bool {
	for _, row := range ListSavedDefaults() {
		if row.Iface == iface && row.Protocol == dhcpRouteProtocol {
			return true
		}
	}
	return false
}

// RetargetOwnedDefault moves a default route netshift installed onto a new gateway.
// NetworkManager DHCP routes are left unchanged.
func RetargetOwnedDefault(iface string, oldGW, newGW net.IP, metric int) error {
	if iface == "" || newGW == nil {
		return nil
	}
	link, err := netlink.LinkByName(iface)
	if err != nil {
		return err
	}
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if !isDefault(r) || len(r.MultiPath) > 0 {
			continue
		}
		if metric > 0 && r.Priority != metric {
			continue
		}
		if oldGW != nil && !gwEqual(r.Gw, oldGW) {
			continue
		}
		if int(r.Protocol) == dhcpRouteProtocol {
			continue
		}
		if gwEqual(r.Gw, newGW) {
			continue
		}
		updated := r
		updated.Gw = append(net.IP(nil), newGW.To4()...)
		if err := netlink.RouteReplace(&updated); err != nil {
			return err
		}
	}
	return nil
}
