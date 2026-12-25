package tether

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/MatanBoo/netshift/internal/virtif"
)

// KnownDrivers are Linux USB tethering / mobile-broadband netdev drivers.
var KnownDrivers = map[string]struct{}{
	"rndis_host": {},
	"cdc_ether":  {},
	"cdc_ncm":    {},
	"ipheth":     {},
	"qmi_wwan":   {},
	"cdc_mbim":   {},
}

// Detector inspects sysfs to find USB tethering interfaces.
type Detector struct {
	SysRoot string
}

func System() Detector {
	return Detector{SysRoot: "/sys"}
}

func (d Detector) sysRoot() string {
	if strings.TrimSpace(d.SysRoot) == "" {
		return "/sys"
	}
	return d.SysRoot
}

func (d Detector) netDir() string {
	return filepath.Join(d.sysRoot(), "class", "net")
}

// Driver returns the kernel driver name for iface, or empty if unknown.
func (d Detector) Driver(iface string) string {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return ""
	}
	link := filepath.Join(d.netDir(), iface, "device", "driver")
	target, err := os.Readlink(link)
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}

// Exists reports whether iface is present under sysfs class/net.
func (d Detector) Exists(iface string) bool {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(d.netDir(), iface))
	return err == nil
}

// LinkUp reports whether sysfs operstate looks usable.
func (d Detector) LinkUp(iface string) bool {
	data, err := os.ReadFile(filepath.Join(d.netDir(), iface, "operstate"))
	if err != nil {
		return false
	}
	state := strings.ToLower(strings.TrimSpace(string(data)))
	return state == "up" || state == "unknown"
}

// IsTether reports whether iface is a USB tethering netdev that is safe to manage.
func (d Detector) IsTether(iface, primary string) bool {
	if SkipName(iface, primary) {
		return false
	}
	_, ok := KnownDrivers[d.Driver(iface)]
	return ok
}

// List returns USB tethering interfaces, preferring an UP link, then name order.
func (d Detector) List(primary string) []string {
	entries, err := os.ReadDir(d.netDir())
	if err != nil {
		return nil
	}
	var up, down []string
	for _, ent := range entries {
		name := ent.Name()
		if !d.IsTether(name, primary) {
			continue
		}
		if d.LinkUp(name) {
			up = append(up, name)
		} else {
			down = append(down, name)
		}
	}
	sort.Strings(up)
	sort.Strings(down)
	return append(up, down...)
}

// Detect returns the best USB tethering interface, or empty if none is present.
func (d Detector) Detect(primary string) string {
	found := d.List(primary)
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

// SkipName reports interfaces that Auto-DHCP and USB detection must never touch.
func SkipName(name, primary string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || n == "lo" || n == "auto" {
		return true
	}
	if primary != "" && n == strings.ToLower(strings.TrimSpace(primary)) {
		return true
	}
	if virtif.IsVirtualContainerOrVMInterface(n) {
		return true
	}
	prefixes := []string{
		"tailscale", "tun", "tap",
		"wg", "nordlynx", "proton", "pvpn", "mullvad", "zt", "ppp", "ipsec", "xfrm", "utun",
		"kube", "dummy", "ifb", "vnet",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// ResolveBackup chooses the live backup interface name.
// configured may be "auto". inspectExists/inspectUp describe the configured link.
func ResolveBackup(configured, primary string, autoDetect bool, configuredExists, configuredUp bool, detected string) string {
	configured = strings.TrimSpace(configured)
	detected = strings.TrimSpace(detected)
	if detected != "" && SkipName(detected, primary) {
		detected = ""
	}
	if strings.EqualFold(configured, "auto") {
		if detected != "" {
			return detected
		}
		return configured
	}
	missingOrDown := !configuredExists || !configuredUp
	if missingOrDown && autoDetect && detected != "" {
		return detected
	}
	return configured
}
