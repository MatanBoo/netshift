package tether

import (
	"net"
	"net/http"
	"strings"
	"sync"
)

// USBNet is one IPv4 network attached to a USB tethering interface.
type USBNet struct {
	Name string
	IP   net.IP
	Net  *net.IPNet
}

var (
	usbNetsMu   sync.RWMutex
	usbNetsFn   = liveUSBNets
	proxyHeader = []string{
		"X-Forwarded-For",
		"X-Forwarded-Host",
		"X-Forwarded-Proto",
		"X-Forwarded-Port",
		"X-Real-IP",
		"Forwarded",
		"X-Client-IP",
		"CF-Connecting-IP",
		"True-Client-IP",
		"X-Original-Forwarded-For",
	}
)

// CurrentUSBNets returns the live USB tethering IPv4 networks.
func CurrentUSBNets() []USBNet {
	usbNetsMu.RLock()
	fn := usbNetsFn
	usbNetsMu.RUnlock()
	if fn == nil {
		return liveUSBNets()
	}
	return fn()
}

// SetUSBNetsForTest overrides USB network discovery. Pass nil to restore live lookup.
func SetUSBNetsForTest(fn func() []USBNet) {
	usbNetsMu.Lock()
	defer usbNetsMu.Unlock()
	if fn == nil {
		usbNetsFn = liveUSBNets
		return
	}
	usbNetsFn = fn
}

// IsUSBTetherIface reports whether name/driver identify a USB tethering netdev.
// USB Wi-Fi and Ethernet dongles named enx* are included only when the kernel
// driver is a known tethering driver, so a WAN USB NIC cannot skip the password.
func IsUSBTetherIface(name, driver string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || SkipName(n, "") {
		return false
	}
	if _, ok := KnownDrivers[strings.TrimSpace(driver)]; ok {
		return true
	}
	for _, prefix := range []string{"usb", "rndis", "ncm"} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

func liveUSBNets() []USBNet {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	det := System()
	var out []USBNet
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if !IsUSBTetherIface(iface.Name, det.Driver(iface.Name)) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			mask := ipNet.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			cloned := &net.IPNet{IP: ip.Mask(mask), Mask: append(net.IPMask(nil), mask...)}
			out = append(out, USBNet{Name: iface.Name, IP: append(net.IP(nil), ip...), Net: cloned})
		}
	}
	return out
}

// HasProxyHeaders reports forwarding headers that must never grant USB trust.
func HasProxyHeaders(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, key := range proxyHeader {
		if strings.TrimSpace(r.Header.Get(key)) != "" {
			return true
		}
	}
	return false
}

// RequestFromUSB reports whether r arrived from a USB tethering peer.
// Only the TCP RemoteAddr is considered. Proxy headers always deny trust.
func RequestFromUSB(r *http.Request, nets []USBNet) bool {
	if r == nil || HasProxyHeaders(r) {
		return false
	}
	remote := parseHostIP(r.RemoteAddr)
	if remote == nil || remote.IsLoopback() || remote.IsUnspecified() {
		return false
	}
	local := requestLocalIP(r)
	for _, n := range nets {
		if n.Net == nil || !n.Net.Contains(remote) {
			continue
		}
		if local != nil && !localOnUSBNet(local, n, nets) {
			continue
		}
		return true
	}
	return false
}

func localOnUSBNet(local net.IP, matched USBNet, nets []USBNet) bool {
	if matched.Net != nil && matched.Net.Contains(local) {
		return true
	}
	if matched.IP != nil && matched.IP.Equal(local) {
		return true
	}
	for _, n := range nets {
		if n.IP != nil && n.IP.Equal(local) {
			return true
		}
		if n.Net != nil && n.Net.Contains(local) {
			return true
		}
	}
	return false
}

func requestLocalIP(r *http.Request) net.IP {
	if r == nil {
		return nil
	}
	addr, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if addr == nil {
		return nil
	}
	return parseHostIP(addr.String())
}

func parseHostIP(addr string) net.IP {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return ip
}

// MustParseUSBNet is a test helper that builds a USBNet from CIDR notation.
func MustParseUSBNet(name, cidr string) USBNet {
	ip, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	v4 := ip.To4()
	if v4 == nil {
		v4 = ip
	}
	return USBNet{Name: name, IP: v4, Net: ipNet}
}
