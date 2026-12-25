package vpn

import (
	"net"
	"strings"
)

// Analyze classifies links, routes, and rules into a VPN snapshot.
// It never mutates kernel state.
func Analyze(links []LinkInfo, routes []RouteInfo, rules []RuleInfo) Snapshot {
	byName := map[string]LinkInfo{}
	vpnIfaces := map[string]Interface{}
	for _, link := range links {
		name := strings.TrimSpace(link.Name)
		if name == "" {
			continue
		}
		byName[name] = link
		if !IsVPNInterface(name, link.Type, link.Driver) {
			continue
		}
		vpnIfaces[name] = Interface{
			Name:   name,
			Kind:   Kind(name, link.Type, link.Driver),
			Path:   PathOverlay,
			Driver: link.Driver,
			Up:     link.Up,
		}
	}

	split := false
	full := false
	vpnDefault := map[string]bool{}
	endpoints := make([]EndpointRoute, 0)

	for _, rt := range routes {
		iface := strings.TrimSpace(rt.Iface)
		link := byName[iface]
		isVPN := IsVPNInterface(iface, link.Type, link.Driver)
		dst := parseDst(rt)

		if IsMainTable(rt.Table) && IsSplitDefault(dst) {
			split = true
			full = true
			if isVPN {
				vpnDefault[iface] = true
			}
		}
		if rt.Default || isDefaultDst(dst) {
			if isVPN {
				vpnDefault[iface] = true
				full = true
			}
			if !IsMainTable(rt.Table) && isVPN {
				full = true
			}
		}
		if IsMainTable(rt.Table) && isHostDst(dst, rt.Prefix) && !isVPN && iface != "" {
			dest := hostIP(dst, rt.Dst)
			if dest != "" && !UnsafeHostDest(net.ParseIP(dest), Scope{}) {
				endpoints = append(endpoints, EndpointRoute{
					Dest:    dest,
					Iface:   iface,
					Gateway: rt.Gateway,
				})
			}
		}
	}

	for _, rule := range rules {
		if IsMainTable(rule.Table) {
			continue
		}
		if rule.Table == TableTailscale || rule.Table == TableWireGuard || rule.Mark != 0 {
			for _, rt := range routes {
				if rt.Table != rule.Table {
					continue
				}
				link := byName[rt.Iface]
				if (rt.Default || isDefaultDst(parseDst(rt))) && IsVPNInterface(rt.Iface, link.Type, link.Driver) {
					full = true
					vpnDefault[rt.Iface] = true
				}
			}
		}
	}

	ifaces := make([]Interface, 0, len(vpnIfaces))
	for _, iface := range vpnIfaces {
		mesh := IsMeshInterface(iface.Name)
		switch {
		case vpnDefault[iface.Name] || (!mesh && iface.Up):
			iface.Path = PathFullTunnel
			full = true
		case mesh:
			iface.Path = PathOverlay
		default:
			iface.Path = PathOverlay
		}
		ifaces = append(ifaces, iface)
	}

	overlayOnly := len(ifaces) > 0 && !full
	if full {
		for i := range ifaces {
			if ifaces[i].Path != PathFullTunnel && !IsMeshInterface(ifaces[i].Name) {
				ifaces[i].Path = PathFullTunnel
			}
		}
	}

	if len(ifaces) == 0 {
		endpoints = nil
	}

	return Snapshot{
		Interfaces:   ifaces,
		FullTunnel:   full,
		OverlayOnly:  overlayOnly && !full,
		SplitDefault: split,
		Endpoints:    endpoints,
	}
}

func parseDst(rt RouteInfo) *net.IPNet {
	if rt.Default {
		return &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)}
	}
	raw := strings.TrimSpace(rt.Dst)
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "/") {
		if ip := net.ParseIP(raw); ip != nil && ip.To4() != nil {
			prefix := rt.Prefix
			if prefix <= 0 {
				prefix = 32
			}
			return &net.IPNet{IP: ip.To4(), Mask: net.CIDRMask(prefix, 32)}
		}
		return nil
	}
	_, dst, err := net.ParseCIDR(raw)
	if err != nil {
		return nil
	}
	return dst
}

func isDefaultDst(dst *net.IPNet) bool {
	if dst == nil {
		return false
	}
	ones, bits := dst.Mask.Size()
	return bits == 32 && ones == 0
}

func isHostDst(dst *net.IPNet, prefix int) bool {
	if prefix == 32 {
		return true
	}
	return IsHostRoute(dst)
}

func hostIP(dst *net.IPNet, raw string) string {
	if dst != nil && dst.IP != nil {
		if v4 := dst.IP.To4(); v4 != nil {
			return v4.String()
		}
	}
	raw = strings.TrimSpace(raw)
	if i := strings.IndexByte(raw, '/'); i >= 0 {
		raw = raw[:i]
	}
	if ip := net.ParseIP(raw); ip != nil && ip.To4() != nil {
		return ip.To4().String()
	}
	return ""
}
