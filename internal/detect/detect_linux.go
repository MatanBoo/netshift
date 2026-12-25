//go:build linux

package detect

import (
	"net"
	"sort"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/MatanBoo/netshift/internal/vpn"
	"github.com/vishvananda/netlink"
)

type candidate struct {
	name    string
	gateway string
	score   int
}

// Interfaces inspects live Linux links and picks likely primary/backup WANs.
func Interfaces() Result {
	links, err := netlink.LinkList()
	if err != nil {
		return fallback()
	}

	var found []candidate
	for _, link := range links {
		attrs := link.Attrs()
		if attrs == nil || attrs.Flags&net.FlagLoopback != 0 {
			continue
		}
		if attrs.Flags&net.FlagUp == 0 {
			continue
		}
		if skipInterface(attrs.Name) || vpn.SkipWANDiscovery(attrs.Name, link.Type(), "") {
			continue
		}
		gw := defaultGateway(link)
		if gw == "" {
			continue
		}
		found = append(found, candidate{
			name:    attrs.Name,
			gateway: gw,
			score:   roleScore(attrs.Name),
		})
	}
	if len(found) == 0 {
		return fallback()
	}

	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score == found[j].score {
			return found[i].name < found[j].name
		}
		return found[i].score > found[j].score
	})

	res := fallback()
	res.Primary = config.DetectedLink{Name: found[0].name, Gateway: found[0].gateway, Role: "primary"}
	if len(found) > 1 {
		backup := found[len(found)-1]
		// Prefer a USB/tether-looking name for backup when present.
		for _, c := range found[1:] {
			if isBackupName(c.name) {
				backup = c
				break
			}
		}
		if backup.name != res.Primary.Name {
			res.Backup = config.DetectedLink{Name: backup.name, Gateway: backup.gateway, Role: "backup"}
		}
	}
	return res
}

func defaultGateway(link netlink.Link) string {
	if link == nil || link.Attrs() == nil {
		return ""
	}
	if gw := route.LookupDefaultGateway(link.Attrs().Index); gw != nil {
		return gw.String()
	}
	return ""
}

func skipInterface(name string) bool {
	if virtif.IsVirtualContainerOrVMInterface(name) {
		return true
	}
	n := strings.ToLower(name)
	prefixes := []string{"tun", "tap", "wg", "tailscale", "nordlynx", "proton", "pvpn", "mullvad", "zt", "ppp", "ipsec", "xfrm", "utun", "kube", "dummy", "ifb", "vnet"}
	for _, p := range prefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

func roleScore(name string) int {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, "eth"), strings.HasPrefix(n, "enp"), strings.HasPrefix(n, "eno"), strings.HasPrefix(n, "ens"):
		return 100
	case strings.HasPrefix(n, "wl"):
		return 90
	case strings.HasPrefix(n, "enx"), strings.HasPrefix(n, "usb"), strings.Contains(n, "rndis"):
		return 20
	default:
		return 50
	}
}

func isBackupName(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "usb") || strings.HasPrefix(n, "enx") || strings.Contains(n, "rndis")
}
