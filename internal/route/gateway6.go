package route

import (
	"net"
	"sync"
)

var gateway6Cache sync.Map // iface name -> net.IP

// RememberGateway6 stores the last known IPv6 default gateway for iface.
// Link-local next-hops such as fe80::1 are valid and must be cached.
func RememberGateway6(iface string, gw net.IP) {
	if iface == "" {
		return
	}
	if v6 := ipv6Gateway(gw); v6 != nil {
		gateway6Cache.Store(iface, v6)
	}
}

// CachedGateway6 returns the last remembered IPv6 gateway for iface.
func CachedGateway6(iface string) net.IP {
	if iface == "" {
		return nil
	}
	v, ok := gateway6Cache.Load(iface)
	if !ok {
		return nil
	}
	gw, _ := v.(net.IP)
	return ipv6Gateway(gw)
}

// ForgetGateway6 drops a cached IPv6 gateway.
func ForgetGateway6(iface string) {
	if iface == "" {
		return
	}
	gateway6Cache.Delete(iface)
}

// ResetGateway6Cache clears every remembered IPv6 gateway. Tests use this.
func ResetGateway6Cache() {
	gateway6Cache.Range(func(key, _ any) bool {
		gateway6Cache.Delete(key)
		return true
	})
}

func ipv6Gateway(gw net.IP) net.IP {
	if gw == nil {
		return nil
	}
	if gw.To4() != nil {
		return nil
	}
	v6 := gw.To16()
	if v6 == nil {
		return nil
	}
	return append(net.IP(nil), v6...)
}

// IsIPv6Default reports an IPv6 ::/0 default route, including a nil Dst.
func IsIPv6Default(dst *net.IPNet) bool {
	if dst == nil {
		return true
	}
	ones, bits := dst.Mask.Size()
	if bits != 128 || ones != 0 {
		return false
	}
	ip := dst.IP.To16()
	return ip != nil && ip.To4() == nil && ip.Equal(net.IPv6zero)
}

// IsIPv6LinkLocalRoute reports fe80::/10 prefixes that failover must never touch.
func IsIPv6LinkLocalRoute(dst *net.IPNet) bool {
	if dst == nil || dst.IP == nil {
		return false
	}
	ip := dst.IP.To16()
	if ip == nil || ip.To4() != nil {
		return false
	}
	return ip.IsLinkLocalUnicast()
}

// IsGlobalIPv6 reports a unicast IPv6 address that is not link-local or loopback.
func IsGlobalIPv6(ip net.IP) bool {
	if ip == nil {
		return false
	}
	v6 := ip.To16()
	if v6 == nil || ip.To4() != nil {
		return false
	}
	if v6.IsLoopback() || v6.IsLinkLocalUnicast() || v6.IsMulticast() || v6.IsUnspecified() {
		return false
	}
	return v6.IsGlobalUnicast() || isULA(v6)
}

func isULA(ip net.IP) bool {
	return len(ip) == net.IPv6len && ip[0] == 0xfd
}

// Gateway6Equal compares two IPv6 next-hops, including link-local addresses.
func Gateway6Equal(a, b net.IP) bool {
	aa, bb := ipv6Gateway(a), ipv6Gateway(b)
	if aa == nil || bb == nil {
		return aa == nil && bb == nil
	}
	return aa.Equal(bb)
}
