//go:build linux

package route

import (
	"bufio"
	"os"
	"strings"
)

// HasGlobalIPv6 reports whether any interface has a non-link-local IPv6 address.
// The check reads /proc/net/if_inet6 and avoids a netlink dump on IPv4-only hosts.
func HasGlobalIPv6() bool {
	f, err := os.Open("/proc/net/if_inet6")
	if err != nil {
		return true
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 1 {
			continue
		}
		addr := fields[0]
		if len(addr) != 32 {
			continue
		}
		// fe80::/10 is link-local.
		if strings.HasPrefix(addr, "fe8") || strings.HasPrefix(addr, "fe9") || strings.HasPrefix(addr, "fea") || strings.HasPrefix(addr, "feb") {
			continue
		}
		if addr == "00000000000000000000000000000001" {
			continue
		}
		return true
	}
	return false
}
