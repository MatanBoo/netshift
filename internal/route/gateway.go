package route

import (
	"net"
	"strings"
	"sync"
)

// PathHop is one nexthop on a default route, including ECMP multipath members.
type PathHop struct {
	LinkIndex int
	Gateway   net.IP
}

// DefaultRouteView is a portable snapshot of one IPv4 default route.
// Multipath defaults have LinkIndex 0 and Gateway nil; nexthops live in Multipath.
type DefaultRouteView struct {
	LinkIndex int
	Gateway   net.IP
	Multipath []PathHop
}

var gatewayCache sync.Map      // iface name -> net.IP
var leaseGatewayCache sync.Map // iface name -> gateway from our DHCP lease

// GatewayForLink returns the IPv4 default gateway for linkIndex.
// Unicast defaults are preferred; ECMP multipath nexthops are consulted next
// because those routes report Gw == nil and LinkIndex == 0.
func GatewayForLink(routes []DefaultRouteView, linkIndex int) net.IP {
	if linkIndex <= 0 {
		return nil
	}
	for _, r := range routes {
		if len(r.Multipath) > 0 {
			continue
		}
		if r.LinkIndex == linkIndex {
			if gw := ipv4Gateway(r.Gateway); gw != nil {
				return gw
			}
		}
	}
	for _, r := range routes {
		for _, hop := range r.Multipath {
			if hop.LinkIndex != linkIndex {
				continue
			}
			if gw := ipv4Gateway(hop.Gateway); gw != nil {
				return gw
			}
		}
	}
	return nil
}

// RememberGateway stores the last known default gateway for iface.
func RememberGateway(iface string, gw net.IP) {
	if iface == "" {
		return
	}
	if v4 := ipv4Gateway(gw); v4 != nil {
		gatewayCache.Store(iface, v4)
	}
}

// CachedGateway returns the last remembered gateway for iface.
func CachedGateway(iface string) net.IP {
	if iface == "" {
		return nil
	}
	v, ok := gatewayCache.Load(iface)
	if !ok {
		return nil
	}
	gw, _ := v.(net.IP)
	return ipv4Gateway(gw)
}

// RememberLeaseGateway records the router from a lease this process obtained.
// Inspect must prefer it over a default route that still names the previous router.
func RememberLeaseGateway(iface string, gw net.IP) {
	if iface == "" {
		return
	}
	if v4 := ipv4Gateway(gw); v4 != nil {
		leaseGatewayCache.Store(iface, v4)
		gatewayCache.Store(iface, v4)
	}
}

// LeaseGateway returns the router from the latest lease applied by this process.
func LeaseGateway(iface string) net.IP {
	if iface == "" {
		return nil
	}
	v, ok := leaseGatewayCache.Load(iface)
	if !ok {
		return nil
	}
	gw, _ := v.(net.IP)
	return ipv4Gateway(gw)
}

// ForgetGateway drops a cached gateway, for example after link or address loss.
func ForgetGateway(iface string) {
	if iface == "" {
		return
	}
	gatewayCache.Delete(iface)
	leaseGatewayCache.Delete(iface)
}

// ResetGatewayCache clears every remembered gateway. Tests use this to isolate cases.
func ResetGatewayCache() {
	gatewayCache.Range(func(key, _ any) bool {
		gatewayCache.Delete(key)
		return true
	})
	leaseGatewayCache.Range(func(key, _ any) bool {
		leaseGatewayCache.Delete(key)
		return true
	})
}

// GatewayChanged reports whether a DHCP lease advertises a different IPv4 router
// than the currently observed default gateway.
func GatewayChanged(current string, next net.IP) bool {
	want := ipv4Gateway(next)
	if want == nil {
		return false
	}
	got := ipv4Gateway(net.ParseIP(strings.TrimSpace(current)))
	if got == nil {
		return true
	}
	return !got.Equal(want)
}

func ipv4Gateway(gw net.IP) net.IP {
	if gw == nil {
		return nil
	}
	v4 := gw.To4()
	if v4 == nil {
		return nil
	}
	return append(net.IP(nil), v4...)
}
