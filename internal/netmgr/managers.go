package netmgr

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	ManagerNetworkManager  = "networkmanager"
	ManagerSystemdNetworkd = "systemd-networkd"
	ManagerDHCPCD          = "dhcpcd"
	ManagerNetplan         = "netplan"
	ManagerNone            = "none"

	RendererNetworkd       = "systemd-networkd"
	RendererNetworkManager = "NetworkManager"
)

// InterfaceOwner is the manager that currently owns one WAN.
type InterfaceOwner struct {
	Name    string `json:"name"`
	Manager string `json:"manager"`
}

// Snapshot is the live host view of Linux network managers.
type Snapshot struct {
	NetworkManager   bool
	SystemdNetworkd  bool
	Netplan          bool
	NetplanRenderer  string
	DHCPCD           bool
	DetectedManagers []string
	Interfaces       []InterfaceOwner
}

// AnyRuntime reports whether a live manager can rewrite DHCP leases or routes.
func (s Snapshot) AnyRuntime() bool {
	return s.NetworkManager || s.SystemdNetworkd || s.DHCPCD
}

// Owner returns the manager for iface, or none.
func (s Snapshot) Owner(iface string) string {
	iface = strings.TrimSpace(iface)
	for _, item := range s.Interfaces {
		if strings.EqualFold(item.Name, iface) {
			if item.Manager == "" {
				return ManagerNone
			}
			return item.Manager
		}
	}
	return ManagerNone
}

// Managed reports whether another OS manager already owns DHCP on iface.
func (s Snapshot) Managed(iface string) bool {
	owner := s.Owner(iface)
	return owner != "" && owner != ManagerNone
}

const inspectTTL = 15 * time.Second

var inspectCache struct {
	mu   sync.Mutex
	key  string
	at   time.Time
	snap Snapshot
}

// Inspect detects network managers. The result is cached briefly because
// detection walks /proc and callers run every second.
func Inspect(ifaces []string) Snapshot {
	key := strings.Join(ifaces, ",")
	inspectCache.mu.Lock()
	defer inspectCache.mu.Unlock()
	if inspectCache.key != key || inspectCache.at.IsZero() || time.Since(inspectCache.at) > inspectTTL {
		inspectCache.snap = NewDetector().Inspect(ifaces)
		inspectCache.key = key
		inspectCache.at = time.Now()
	}
	return inspectCache.snap
}

// Inspect reports detected managers and per-interface ownership.
func (d Detector) Inspect(ifaces []string) Snapshot {
	d = d.withDefaults()
	snap := Snapshot{
		NetworkManager:  d.Detect(),
		SystemdNetworkd: d.detectSystemdNetworkd(),
		DHCPCD:          d.detectDHCPCD(),
	}
	snap.Netplan, snap.NetplanRenderer = d.detectNetplan(snap.NetworkManager, snap.SystemdNetworkd)
	snap.DetectedManagers = detectedManagerNames(snap)
	snap.Interfaces = d.interfaceOwners(snap, ifaces)
	return snap
}

func detectedManagerNames(snap Snapshot) []string {
	out := make([]string, 0, 4)
	if snap.NetworkManager {
		out = append(out, ManagerNetworkManager)
	}
	if snap.SystemdNetworkd {
		out = append(out, ManagerSystemdNetworkd)
	}
	if snap.Netplan {
		out = append(out, ManagerNetplan)
	}
	if snap.DHCPCD {
		out = append(out, ManagerDHCPCD)
	}
	return out
}

func (d Detector) detectSystemdNetworkd() bool {
	if d.commandActive("systemd-networkd") {
		return true
	}
	if d.dirExists(filepath.Join(d.RunRoot, "systemd", "netif", "links")) {
		return true
	}
	if d.commandOK("networkctl", "is-system-running") {
		return true
	}
	return d.procNamed("systemd-network") || d.procNamed("systemd-networkd")
}

func (d Detector) detectDHCPCD() bool {
	if d.commandActive("dhcpcd") || d.commandActive("dhcpcd.service") {
		return true
	}
	for _, path := range d.dhcpcdPIDPaths("") {
		if pid := readPID(d.readFile, path); pid > 0 && d.pidAlive(pid) {
			return true
		}
		if d.fileExists(path) && !strings.HasSuffix(path, ".pid") {
			return true
		}
	}
	if d.dirExists(filepath.Join(d.RunRoot, "dhcpcd")) || d.dirExists(filepath.Join(d.VarRoot, "run", "dhcpcd")) {
		return true
	}
	if d.processListed("dhcpcd") {
		return true
	}
	return d.procNamed("dhcpcd")
}

func (d Detector) detectNetplan(nm, networkd bool) (bool, string) {
	files := d.netplanFiles()
	if len(files) == 0 {
		return false, ""
	}
	renderer := ""
	for _, path := range files {
		if got := parseNetplanRenderer(d.readFile, path); got != "" {
			renderer = got
			if got == RendererNetworkManager {
				break
			}
		}
	}
	if renderer == "" {
		switch {
		case nm && !networkd:
			renderer = RendererNetworkManager
		case networkd:
			renderer = RendererNetworkd
		case nm:
			renderer = RendererNetworkManager
		default:
			renderer = RendererNetworkd
		}
	}
	return true, renderer
}

func (d Detector) netplanFiles() []string {
	var out []string
	out = append(out, d.matchingFiles(filepath.Join(d.EtcRoot, "netplan"), ".yaml", ".yml")...)
	out = append(out, d.matchingFiles(filepath.Join(d.RunRoot, "systemd", "network"), "netplan")...)
	out = append(out, d.matchingFiles(filepath.Join(d.RunRoot, "NetworkManager", "system-connections"), "netplan")...)
	out = append(out, d.matchingFiles(filepath.Join(d.VarRoot, "run", "NetworkManager", "system-connections"), "netplan")...)
	return out
}

func parseNetplanRenderer(readFile func(string) ([]byte, error), path string) string {
	data, err := readFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		lower := strings.ToLower(trim)
		if !strings.HasPrefix(lower, "renderer:") {
			continue
		}
		value := strings.TrimSpace(trim[len("renderer:"):])
		value = strings.Trim(value, `"'`)
		switch strings.ToLower(value) {
		case "networkmanager":
			return RendererNetworkManager
		case "networkd", "systemd-networkd":
			return RendererNetworkd
		}
	}
	return ""
}

func (d Detector) interfaceOwners(snap Snapshot, ifaces []string) []InterfaceOwner {
	seen := map[string]bool{}
	out := make([]InterfaceOwner, 0, len(ifaces))
	for _, raw := range ifaces {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, InterfaceOwner{Name: name, Manager: d.ownerOf(snap, name)})
	}
	return out
}

func (d Detector) ownerOf(snap Snapshot, iface string) string {
	if snap.NetworkManager && d.nmOwns(iface) {
		return ManagerNetworkManager
	}
	if snap.SystemdNetworkd && d.networkdOwns(iface) {
		return ManagerSystemdNetworkd
	}
	if snap.DHCPCD && d.dhcpcdOwns(snap, iface) {
		return ManagerDHCPCD
	}
	return ManagerNone
}

// managerStateVisible reports whether /run manager state describes this
// process's interfaces. ifindex values are reused across network namespaces,
// so host NetworkManager or systemd-networkd files must not mark a netns
// interface as managed.
func (d Detector) managerStateVisible() bool {
	if d.SysRoot != "" && d.SysRoot != "/sys" {
		return true
	}
	self, errSelf := os.Readlink("/proc/self/ns/net")
	init, errInit := os.Readlink("/proc/1/ns/net")
	if errSelf != nil || errInit != nil {
		return true
	}
	return self == init
}

func (d Detector) nmOwns(iface string) bool {
	if !d.managerStateVisible() {
		return false
	}
	idx := d.ifindex(iface)
	if idx == "" {
		return false
	}
	for _, root := range []string{
		filepath.Join(d.RunRoot, "NetworkManager", "devices", idx),
		filepath.Join(d.VarRoot, "run", "NetworkManager", "devices", idx),
	} {
		if d.fileExists(root) || d.dirExists(root) {
			return true
		}
	}
	return false
}

func (d Detector) networkdOwns(iface string) bool {
	if !d.managerStateVisible() {
		return false
	}
	idx := d.ifindex(iface)
	if idx == "" {
		return false
	}
	path := filepath.Join(d.RunRoot, "systemd", "netif", "links", idx)
	data, err := d.readFile(path)
	if err != nil {
		return d.fileExists(filepath.Join(d.RunRoot, "systemd", "netif", "leases", idx))
	}
	admin, networkFile := "", ""
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(key)) {
		case "ADMIN_STATE":
			admin = strings.ToLower(strings.TrimSpace(value))
		case "NETWORK_FILE":
			networkFile = strings.TrimSpace(value)
		}
	}
	if admin == "unmanaged" {
		return false
	}
	if networkFile != "" {
		return true
	}
	switch admin {
	case "configured", "configuring", "pending", "initialized", "linger":
		return true
	}
	return d.fileExists(filepath.Join(d.RunRoot, "systemd", "netif", "leases", idx))
}

func (d Detector) dhcpcdOwns(snap Snapshot, iface string) bool {
	for _, path := range d.dhcpcdPIDPaths(iface) {
		if pid := readPID(d.readFile, path); pid > 0 && d.pidAlive(pid) {
			return true
		}
		if d.fileExists(path) {
			return true
		}
	}
	// Raspberry Pi OS and similar images run one dhcpcd for every unmanaged
	// interface. Prefer NetworkManager / systemd-networkd when they own the link.
	if snap.NetworkManager && d.nmOwns(iface) {
		return false
	}
	if snap.SystemdNetworkd && d.networkdOwns(iface) {
		return false
	}
	// A host-wide dhcpcd does not own interfaces in another network namespace.
	if !d.managerStateVisible() {
		return false
	}
	return true
}

func (d Detector) dhcpcdPIDPaths(iface string) []string {
	iface = strings.TrimSpace(iface)
	paths := []string{
		filepath.Join(d.RunRoot, "dhcpcd.pid"),
		filepath.Join(d.RunRoot, "dhcpcd", "pid"),
		filepath.Join(d.VarRoot, "run", "dhcpcd.pid"),
		filepath.Join(d.VarRoot, "run", "dhcpcd", "pid"),
	}
	if iface == "" {
		return paths
	}
	return []string{
		filepath.Join(d.RunRoot, "dhcpcd", iface+".pid"),
		filepath.Join(d.RunRoot, "dhcpcd-"+iface+".pid"),
		filepath.Join(d.VarRoot, "run", "dhcpcd", iface+".pid"),
		filepath.Join(d.VarRoot, "run", "dhcpcd-"+iface+".pid"),
		filepath.Join(d.RunRoot, "dhcpcd", iface+".lease"),
		filepath.Join(d.VarRoot, "run", "dhcpcd", iface+".lease"),
	}
}

func (d Detector) ifindex(iface string) string {
	data, err := d.readFile(filepath.Join(d.SysRoot, "class", "net", iface, "ifindex"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (d Detector) commandActive(unit string) bool {
	if d.Run == nil {
		return false
	}
	out, err := d.Run("systemctl", "is-active", unit)
	if err != nil {
		return false
	}
	return strings.TrimSpace(out) == "active"
}

func (d Detector) commandOK(name string, args ...string) bool {
	if d.Run == nil {
		return false
	}
	if d.LookPath != nil {
		if _, err := d.LookPath(name); err != nil {
			return false
		}
	}
	_, err := d.Run(name, args...)
	return err == nil
}

func (d Detector) processListed(name string) bool {
	if d.Run == nil {
		return false
	}
	out, err := d.Run("pgrep", "-x", name)
	return err == nil && strings.TrimSpace(out) != ""
}

func (d Detector) matchingFiles(dir string, needles ...string) []string {
	entries, err := d.readDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, ent := range entries {
		name := ent.Name()
		lower := strings.ToLower(name)
		for _, needle := range needles {
			n := strings.ToLower(needle)
			if strings.HasPrefix(n, ".") {
				if strings.HasSuffix(lower, n) {
					out = append(out, filepath.Join(dir, name))
					break
				}
				continue
			}
			if strings.Contains(lower, n) {
				out = append(out, filepath.Join(dir, name))
				break
			}
		}
	}
	return out
}

func (d Detector) dirExists(path string) bool {
	info, err := d.stat(path)
	return err == nil && info.IsDir()
}

func (d Detector) fileExists(path string) bool {
	info, err := d.stat(path)
	return err == nil && !info.IsDir()
}
