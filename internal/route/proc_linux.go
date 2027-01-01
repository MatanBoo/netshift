//go:build linux

package route

import (
	"bufio"
	"encoding/hex"
	"net"
	"os"
	"strconv"
	"strings"
)

// ProcRoutePath is the kernel IPv4 route table. Tests may override it.
var ProcRoutePath = "/proc/net/route"

// ProcDefault is one main-table IPv4 default route read from /proc/net/route.
// The kernel lists routes from every protocol here, including DHCP, RA, and static.
type ProcDefault struct {
	Iface   string
	Gateway net.IP
	Metric  int
}

// ProcDefaults returns IPv4 default routes from the main table dump.
func ProcDefaults() []ProcDefault {
	f, err := os.Open(ProcRoutePath)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []ProcDefault
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if strings.HasPrefix(strings.ToLower(line), "iface") {
				continue
			}
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		if fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		gw := parseProcIPv4(fields[2])
		metric, err := strconv.Atoi(fields[6])
		if err != nil {
			metric = 0
		}
		out = append(out, ProcDefault{Iface: fields[0], Gateway: gw, Metric: metric})
	}
	return out
}

// ProcGateway returns the default gateway for iface from /proc/net/route.
func ProcGateway(iface string) net.IP {
	iface = strings.TrimSpace(iface)
	var best net.IP
	bestMetric := int(^uint(0) >> 1)
	for _, row := range ProcDefaults() {
		if row.Iface != iface || row.Gateway == nil {
			continue
		}
		if best == nil || row.Metric < bestMetric {
			best = row.Gateway
			bestMetric = row.Metric
		}
	}
	return best
}

// ProcHasDefault reports whether /proc/net/route lists any IPv4 default route.
func ProcHasDefault() bool {
	return len(ProcDefaults()) > 0
}

func parseProcIPv4(hexIP string) net.IP {
	raw, err := hex.DecodeString(hexIP)
	if err != nil || len(raw) != 4 {
		return nil
	}
	ip := net.IPv4(raw[3], raw[2], raw[1], raw[0]).To4()
	if ip == nil || ip.IsUnspecified() {
		return nil
	}
	return append(net.IP(nil), ip...)
}
