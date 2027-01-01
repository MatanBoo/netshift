package tether

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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
	"bnep":       {},
}

// Detector inspects sysfs to find USB tethering interfaces.
type Detector struct {
	SysRoot   string
	RoutePath string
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

func (d Detector) routePath() string {
	if strings.TrimSpace(d.RoutePath) == "" {
		return "/proc/net/route"
	}
	return d.RoutePath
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

// Carrier reports whether the kernel says the cable or phone is present.
// A missing carrier file falls back to LinkUp so mock sysfs tests still work.
func (d Detector) Carrier(iface string) bool {
	data, err := os.ReadFile(filepath.Join(d.netDir(), iface, "carrier"))
	if err != nil {
		return d.LinkUp(iface)
	}
	return strings.TrimSpace(string(data)) == "1"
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
		} else if d.Carrier(name) {
			// Admin-down with carrier is a plugged phone that Auto-DHCP may bring up.
			down = append(down, name)
		}
	}
	sort.Strings(up)
	sort.Strings(down)
	return append(up, down...)
}

// Detect returns the best USB or Bluetooth tethering interface, or empty if none is present.
func (d Detector) Detect(primary string) string {
	found := d.List(primary)
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

// DetectPrimary returns the laptop primary WAN: current default-route
// Wi-Fi or Ethernet when present, otherwise another home adapter, then any
// remaining physical WAN such as a phone tether.
func (d Detector) DetectPrimary() string {
	def := d.DefaultRouteIface()
	if def != "" && !SkipName(def, "") && isHomeWANName(def) {
		return def
	}
	if home := d.pickHomeWAN(); home != "" {
		return home
	}
	if def != "" && !SkipName(def, "") && isPhysicalWANName(def) {
		return def
	}
	return d.pickPhysicalWAN("")
}

// HasDefaultRoute reports whether iface currently has an IPv4 default route.
func (d Detector) HasDefaultRoute(iface string) bool {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		return false
	}
	f, err := os.Open(d.routePath())
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == iface && fields[1] == "00000000" {
			return true
		}
	}
	return false
}

// DefaultRouteIface returns the IPv4 default-route interface with the lowest metric.
func (d Detector) DefaultRouteIface() string {
	f, err := os.Open(d.routePath())
	if err != nil {
		return ""
	}
	defer f.Close()
	best := ""
	bestMetric := int(^uint(0) >> 1)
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
		if len(fields) < 7 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		metric, err := strconv.Atoi(fields[6])
		if err != nil {
			metric = 0
		}
		if best == "" || metric < bestMetric {
			best = fields[0]
			bestMetric = metric
		}
	}
	return best
}

func (d Detector) pickHomeWAN() string {
	return d.pickNamedWAN(isHomeWANName, "")
}

func (d Detector) pickPhysicalWAN(primary string) string {
	return d.pickNamedWAN(isPhysicalWANName, primary)
}

func (d Detector) pickNamedWAN(match func(string) bool, primary string) string {
	entries, err := os.ReadDir(d.netDir())
	if err != nil {
		return ""
	}
	var up, down []string
	for _, ent := range entries {
		name := ent.Name()
		if SkipName(name, primary) || !match(name) {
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
	if len(up) > 0 {
		return preferEthernetThenWifi(up)
	}
	if len(down) > 0 {
		return preferEthernetThenWifi(down)
	}
	return ""
}

func preferEthernetThenWifi(names []string) string {
	for _, name := range names {
		if isEthernetName(name) {
			return name
		}
	}
	for _, name := range names {
		if isWifiName(name) {
			return name
		}
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func isHomeWANName(name string) bool {
	return isEthernetName(name) || isWifiName(name)
}

func isEthernetName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	prefixes := []string{"eth", "enp", "eno", "ens"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

func isWifiName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(n, "wl") || strings.HasPrefix(n, "wlan")
}

// DetectStandbyReady is the desktop backup choice: a tether or second adapter
// that currently has carrier. A cable-less port is not a backup.
func (d Detector) DetectStandbyReady(primary string) string {
	if tether := d.Detect(primary); tether != "" && d.LinkUp(tether) && tether != primary {
		return tether
	}
	entries, err := os.ReadDir(d.netDir())
	if err != nil {
		return ""
	}
	var up []string
	for _, ent := range entries {
		name := ent.Name()
		if SkipName(name, primary) || d.IsTether(name, primary) {
			continue
		}
		if !isPhysicalWANName(name) || !d.LinkUp(name) {
			continue
		}
		up = append(up, name)
	}
	sort.Strings(up)
	if len(up) == 0 {
		return ""
	}
	return up[0]
}

// DetectStandby returns a USB/Bluetooth tether, or another physical adapter
// that is not the primary. Used when backup is "auto" on a laptop.
func (d Detector) DetectStandby(primary string) string {
	if tether := d.Detect(primary); tether != "" {
		return tether
	}
	entries, err := os.ReadDir(d.netDir())
	if err != nil {
		return ""
	}
	var up []string
	for _, ent := range entries {
		name := ent.Name()
		if SkipName(name, primary) || d.IsTether(name, primary) {
			continue
		}
		if !isPhysicalWANName(name) {
			continue
		}
		if d.LinkUp(name) && d.Carrier(name) {
			up = append(up, name)
		}
	}
	sort.Strings(up)
	if len(up) > 0 {
		return up[0]
	}
	return ""
}

func isPhysicalWANName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	prefixes := []string{"eth", "enp", "eno", "ens", "enx", "wl", "wlan", "usb", "bnep", "wwan"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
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
