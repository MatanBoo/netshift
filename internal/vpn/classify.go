package vpn

import (
	"net"
	"strings"
)

var vpnNamePrefixes = []string{
	"wg", "tun", "tap", "tailscale", "nordlynx", "proton", "pvpn",
	"mullvad", "zt", "ipsec", "xfrm", "utun",
}

var vpnExactNames = map[string]struct{}{
	"nordlynx":   {},
	"wg-mullvad": {},
}

var vpnLinkTypes = map[string]struct{}{
	"wireguard": {},
	"tuntap":    {},
	"tun":       {},
	"tap":       {},
	"xfrm":      {},
	"vti":       {},
	"vti6":      {},
	"ipsec":     {},
}

var meshNamePrefixes = []string{"tailscale", "ts", "zt"}

// IsVPNInterface reports whether name, netlink type, or driver belongs to a
// VPN, overlay, or tunnel device that netshift must never treat as a WAN.
func IsVPNInterface(name, linkType, driver string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || n == "lo" {
		return false
	}
	if _, ok := vpnExactNames[n]; ok {
		return true
	}
	if isTSInterface(n) {
		return true
	}
	for _, p := range vpnNamePrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	t := strings.ToLower(strings.TrimSpace(linkType))
	if _, ok := vpnLinkTypes[t]; ok {
		return true
	}
	d := strings.ToLower(strings.TrimSpace(driver))
	switch d {
	case "wireguard", "tun", "tap", "xfrm", "vti", "ipsec":
		return true
	}
	return false
}

// Kind classifies a VPN interface for status output.
func Kind(name, linkType, driver string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	t := strings.ToLower(strings.TrimSpace(linkType))
	d := strings.ToLower(strings.TrimSpace(driver))
	switch {
	case strings.HasPrefix(n, "tailscale") || isTSInterface(n) || t == "wireguard" && strings.Contains(n, "tailscale"):
		return KindTailscale
	case strings.HasPrefix(n, "wg") || n == "nordlynx" || n == "wg-mullvad" || strings.HasPrefix(n, "mullvad") || t == "wireguard" || d == "wireguard":
		return KindWireGuard
	case strings.HasPrefix(n, "tun") || strings.HasPrefix(n, "tap") || strings.HasPrefix(n, "proton") || strings.HasPrefix(n, "pvpn") || t == "tuntap" || d == "tun":
		return KindOpenVPN
	default:
		return KindTunnel
	}
}

// IsMeshInterface reports overlay/mesh VPNs that are not a full-tunnel exit
// unless routing actually sends default traffic through them.
func IsMeshInterface(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if isTSInterface(n) {
		return true
	}
	for _, p := range meshNamePrefixes {
		if p == "ts" {
			continue
		}
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

func isTSInterface(name string) bool {
	if name == "ts" {
		return true
	}
	if !strings.HasPrefix(name, "ts") || len(name) < 3 {
		return false
	}
	c := name[2]
	return c >= '0' && c <= '9'
}

// IsMainTable reports whether table is the kernel main table.
func IsMainTable(table int) bool {
	return table == 0 || table == TableMain
}

// IsSplitDefault reports the WireGuard/OpenVPN def1 pair 0.0.0.0/1 and
// 128.0.0.0/1. Those prefixes must never be rewritten by failover or ECMP.
func IsSplitDefault(dst *net.IPNet) bool {
	if dst == nil || dst.IP == nil {
		return false
	}
	ones, bits := dst.Mask.Size()
	if bits != 32 || ones != 1 {
		return false
	}
	ip := dst.IP.To4()
	if ip == nil {
		return false
	}
	return ip.Equal(net.IPv4zero) || ip.Equal(net.IPv4(128, 0, 0, 0))
}

// IsSplitDefaultCIDR is the string form of IsSplitDefault.
func IsSplitDefaultCIDR(cidr string) bool {
	_, dst, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return false
	}
	return IsSplitDefault(dst)
}

// IsSplitDefault6 reports the IPv6 WireGuard/OpenVPN def1 pair ::/1 and
// 8000::/1. Those prefixes must never be rewritten by IPv6 failover.
func IsSplitDefault6(dst *net.IPNet) bool {
	if dst == nil || dst.IP == nil {
		return false
	}
	ones, bits := dst.Mask.Size()
	if bits != 128 || ones != 1 {
		return false
	}
	ip := dst.IP.To16()
	if ip == nil || ip.To4() != nil {
		return false
	}
	return ip.Equal(net.IPv6zero) || ip.Equal(net.ParseIP("8000::"))
}

// IsHostRoute reports an IPv4 /32 destination.
func IsHostRoute(dst *net.IPNet) bool {
	if dst == nil {
		return false
	}
	ones, bits := dst.Mask.Size()
	return bits == 32 && ones == 32
}

// ProtectedRoute reports routes netshift must never add, delete, or rewrite:
// non-main tables, VPN outgoing devices, and VPN split-defaults.
func ProtectedRoute(table int, dst *net.IPNet, iface, linkType, driver string) bool {
	if !IsMainTable(table) {
		return true
	}
	if IsVPNInterface(iface, linkType, driver) {
		return true
	}
	return IsSplitDefault(dst)
}

// SkipWANDiscovery reports interfaces that must never be chosen as a WAN.
func SkipWANDiscovery(name, linkType, driver string) bool {
	return IsVPNInterface(name, linkType, driver)
}
