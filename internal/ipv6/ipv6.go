package ipv6

import (
	"net"
	"strings"
	"sync"

	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/MatanBoo/netshift/internal/vpn"
)

const (
	ModeAuto = "auto"
	ModeOff  = "off"
)

// NormalizeMode maps aliases onto auto or off.
func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ModeAuto, "on", "true", "enabled":
		return ModeAuto
	case ModeOff, "false", "disabled":
		return ModeOff
	default:
		return strings.ToLower(strings.TrimSpace(mode))
	}
}

// ValidMode reports whether mode is auto or off.
func ValidMode(mode string) bool {
	switch NormalizeMode(mode) {
	case ModeAuto, ModeOff:
		return true
	default:
		return false
	}
}

// SavedDefault remembers a suppressed ::/0 so it can be restored later.
type SavedDefault struct {
	Iface    string
	Gateway  net.IP
	Metric   int
	Protocol int
	Flags    int
	Table    int
}

// LinkState is the live IPv6 default-route view of one interface.
type LinkState struct {
	Name       string
	LinkType   string
	Driver     string
	GlobalAddr net.IP
	Gateway    net.IP
	HasDefault bool
	Metric     int
	Protocol   int
	Flags      int
	Table      int
}

// WANMetric is the desired IPv6 metric for one managed WAN.
type WANMetric struct {
	Name   string
	Metric int
}

// ApplyRequest is the live failover view used to reconcile IPv6 defaults.
type ApplyRequest struct {
	Mode   string
	Active string
	WANs   []WANMetric
}

// InterfaceStatus is per-WAN IPv6 state exposed in daemon status.
type InterfaceStatus struct {
	Name          string `json:"name"`
	Address       string `json:"address,omitempty"`
	Gateway       string `json:"gateway,omitempty"`
	DefaultActive bool   `json:"default_active"`
	Suppressed    bool   `json:"suppressed"`
	Metric        int    `json:"metric,omitempty"`
}

// Status is live dual-stack failover state.
type Status struct {
	Mode       string            `json:"mode"`
	Available  bool              `json:"available"`
	Interfaces []InterfaceStatus `json:"interfaces"`
}

// Table inspects and mutates IPv6 default routes. Tests inject MemoryTable.
type Table interface {
	Inspect(names []string) ([]LinkState, error)
	SetDefault(iface string, gw net.IP, metric int) error
	DeleteDefault(iface string) error
	RestoreDefault(saved SavedDefault) error
}

// Manager reconciles IPv6 default routes alongside IPv4 failover.
type Manager struct {
	mu         sync.Mutex
	mode       string
	table      Table
	suppressed map[string]SavedDefault
	last       Status
}

// New returns a manager backed by the host routing table.
func New() *Manager {
	return NewWithTable(defaultTable())
}

// NewWithTable returns a manager using table. Tests pass MemoryTable.
func NewWithTable(table Table) *Manager {
	if table == nil {
		table = defaultTable()
	}
	return &Manager{
		mode:       ModeAuto,
		table:      table,
		suppressed: map[string]SavedDefault{},
		last:       Status{Mode: ModeAuto, Interfaces: []InterfaceStatus{}},
	}
}

// SetMode updates ipv6.mode.
func (m *Manager) SetMode(mode string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = NormalizeMode(mode)
	if !ValidMode(m.mode) {
		m.mode = ModeAuto
	}
	m.last.Mode = m.mode
}

// Mode returns the current ipv6.mode.
func (m *Manager) Mode() string {
	if m == nil {
		return ModeAuto
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode == "" {
		return ModeAuto
	}
	return m.mode
}

// Status returns the last applied IPv6 snapshot.
func (m *Manager) Status() Status {
	if m == nil {
		return Status{Mode: ModeAuto, Interfaces: []InterfaceStatus{}}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneStatus(m.last)
}

// Apply reconciles IPv6 default routes for the current WAN plan.
// IPv4-only hosts are a silent no-op.
func (m *Manager) Apply(req ApplyRequest) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	mode := NormalizeMode(req.Mode)
	if mode == "" {
		mode = m.mode
	}
	if !ValidMode(mode) {
		mode = ModeAuto
	}
	m.mode = mode
	if tableIsLive(m.table) && mode != ModeOff && !route.HasGlobalIPv6() {
		m.last = Status{Mode: mode, Interfaces: []InterfaceStatus{}}
		return nil
	}
	names := wanNames(req.WANs)
	links, err := m.table.Inspect(names)
	if err != nil {
		return err
	}
	byName := map[string]LinkState{}
	for _, link := range links {
		byName[link.Name] = link
		if gw := routeIPv6(link.Gateway); gw != nil {
			route.RememberGateway6(link.Name, gw)
		}
	}

	if mode == ModeOff {
		if err := m.restoreAllLocked(); err != nil {
			return err
		}
		links, err = m.table.Inspect(names)
		if err != nil {
			return err
		}
		m.last = snapshotStatus(mode, req, links, m.suppressed)
		return nil
	}

	available := m.anyIPv6Locked(links)
	if !available {
		m.last = snapshotStatus(mode, req, links, m.suppressed)
		m.last.Available = false
		return nil
	}

	activeHasV6 := false
	if active := byName[req.Active]; linkHasIPv6(active) || m.suppressedHas(req.Active) {
		activeHasV6 = true
	}

	if activeHasV6 {
		if err := m.restoreNeededLocked(req, byName); err != nil {
			return err
		}
		links, err = m.table.Inspect(names)
		if err != nil {
			return err
		}
		byName = map[string]LinkState{}
		for _, link := range links {
			byName[link.Name] = link
		}
		for _, wan := range req.WANs {
			if skipManaged(wan.Name) {
				continue
			}
			link := byName[wan.Name]
			if !linkHasIPv6(link) {
				continue
			}
			gw := linkGateway(link)
			if gw == nil {
				continue
			}
			if link.HasDefault && link.Metric == wan.Metric && route.Gateway6Equal(link.Gateway, gw) {
				continue
			}
			if err := m.table.SetDefault(wan.Name, gw, wan.Metric); err != nil {
				return err
			}
		}
	} else {
		for _, wan := range req.WANs {
			if skipManaged(wan.Name) || wan.Name == req.Active {
				continue
			}
			link := byName[wan.Name]
			if !link.HasDefault {
				continue
			}
			saved := SavedDefault{
				Iface:    wan.Name,
				Gateway:  cloneIP(linkGateway(link)),
				Metric:   link.Metric,
				Protocol: link.Protocol,
				Flags:    link.Flags,
				Table:    link.Table,
			}
			if err := m.table.DeleteDefault(wan.Name); err != nil {
				return err
			}
			m.suppressed[wan.Name] = saved
			if saved.Gateway != nil {
				route.RememberGateway6(wan.Name, saved.Gateway)
			}
		}
	}

	links, err = m.table.Inspect(names)
	if err != nil {
		return err
	}
	m.last = snapshotStatus(mode, req, links, m.suppressed)
	return nil
}

// Restore reinstalls every suppressed IPv6 default. Used on shutdown and mode off.
func (m *Manager) Restore() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.restoreAllLocked()
}

// Drifted reports whether live IPv6 defaults differ from the desired plan.
func (m *Manager) Drifted(req ApplyRequest) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	mode := NormalizeMode(req.Mode)
	if mode == "" {
		mode = m.mode
	}
	if mode == ModeOff {
		return len(m.suppressed) > 0
	}
	names := wanNames(req.WANs)
	links, err := m.table.Inspect(names)
	if err != nil {
		return false
	}
	if !m.anyIPv6Locked(links) {
		return false
	}
	byName := map[string]LinkState{}
	for _, link := range links {
		byName[link.Name] = link
	}
	activeHasV6 := linkHasIPv6(byName[req.Active]) || m.suppressedHas(req.Active)
	if activeHasV6 {
		if m.suppressedHas(req.Active) {
			return true
		}
		for _, wan := range req.WANs {
			if skipManaged(wan.Name) {
				continue
			}
			link := byName[wan.Name]
			if !linkHasIPv6(link) {
				continue
			}
			if !link.HasDefault || link.Metric != wan.Metric {
				return true
			}
		}
		return false
	}
	for _, wan := range req.WANs {
		if skipManaged(wan.Name) || wan.Name == req.Active {
			continue
		}
		if byName[wan.Name].HasDefault {
			return true
		}
	}
	return false
}

func (m *Manager) restoreAllLocked() error {
	for name, saved := range m.suppressed {
		if skipManaged(name) {
			delete(m.suppressed, name)
			continue
		}
		if saved.Gateway == nil {
			saved.Gateway = route.CachedGateway6(name)
		}
		if err := m.table.RestoreDefault(saved); err != nil {
			return err
		}
		delete(m.suppressed, name)
	}
	return nil
}

func (m *Manager) restoreNeededLocked(req ApplyRequest, byName map[string]LinkState) error {
	wanted := map[string]bool{}
	for _, wan := range req.WANs {
		wanted[wan.Name] = true
	}
	for name, saved := range m.suppressed {
		if !wanted[name] || skipManaged(name) {
			continue
		}
		if saved.Gateway == nil {
			saved.Gateway = route.CachedGateway6(name)
		}
		if saved.Gateway == nil {
			if link := byName[name]; linkGateway(link) != nil {
				saved.Gateway = cloneIP(linkGateway(link))
			}
		}
		if saved.Gateway == nil {
			continue
		}
		metric := saved.Metric
		for _, wan := range req.WANs {
			if wan.Name == name {
				metric = wan.Metric
				break
			}
		}
		saved.Metric = metric
		if err := m.table.RestoreDefault(saved); err != nil {
			return err
		}
		delete(m.suppressed, name)
	}
	return nil
}

func (m *Manager) anyIPv6Locked(links []LinkState) bool {
	if len(m.suppressed) > 0 {
		return true
	}
	for _, link := range links {
		if skipManaged(link.Name) {
			continue
		}
		if linkHasIPv6(link) {
			return true
		}
	}
	return false
}

func (m *Manager) suppressedHas(name string) bool {
	_, ok := m.suppressed[name]
	return ok
}

func snapshotStatus(mode string, req ApplyRequest, links []LinkState, suppressed map[string]SavedDefault) Status {
	byName := map[string]LinkState{}
	for _, link := range links {
		byName[link.Name] = link
	}
	st := Status{Mode: mode, Interfaces: []InterfaceStatus{}}
	for _, wan := range req.WANs {
		if wan.Name == "" {
			continue
		}
		link := byName[wan.Name]
		view := InterfaceStatus{Name: wan.Name}
		if addr := globalAddr(link.GlobalAddr); addr != "" {
			view.Address = addr
		}
		if gw := linkGateway(link); gw != nil {
			view.Gateway = gw.String()
		} else if saved, ok := suppressed[wan.Name]; ok && saved.Gateway != nil {
			view.Gateway = saved.Gateway.String()
		}
		_, view.Suppressed = suppressed[wan.Name]
		view.DefaultActive = link.HasDefault && !view.Suppressed
		if link.HasDefault {
			view.Metric = link.Metric
		} else if view.Suppressed {
			view.Metric = suppressed[wan.Name].Metric
		}
		if view.Address != "" || view.Gateway != "" || view.DefaultActive || view.Suppressed {
			st.Available = true
		}
		st.Interfaces = append(st.Interfaces, view)
	}
	if mode == ModeOff {
		// Off still reports discovered IPv6 state without managing it.
	}
	if !st.Available {
		for _, link := range links {
			if linkHasIPv6(link) || globalAddr(link.GlobalAddr) != "" {
				st.Available = true
				break
			}
		}
	}
	return st
}

func cloneStatus(st Status) Status {
	out := st
	out.Interfaces = append([]InterfaceStatus(nil), st.Interfaces...)
	if out.Interfaces == nil {
		out.Interfaces = []InterfaceStatus{}
	}
	return out
}

func wanNames(wans []WANMetric) []string {
	out := make([]string, 0, len(wans))
	seen := map[string]bool{}
	for _, wan := range wans {
		name := strings.TrimSpace(wan.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func skipManaged(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || name == "lo" {
		return true
	}
	if virtif.IsVirtualContainerOrVMInterface(name) {
		return true
	}
	return vpn.IsVPNInterface(name, "", "")
}

// ProtectedInterface reports interfaces whose IPv6 routes must never be rewritten.
func ProtectedInterface(name, linkType, driver string) bool {
	if skipManaged(name) {
		return true
	}
	return vpn.IsVPNInterface(name, linkType, driver)
}

// ProtectedRoute reports IPv6 routes failover must never add, delete, or rewrite.
func ProtectedRoute(table int, dst *net.IPNet, iface, linkType, driver string) bool {
	if table != 0 && table != 254 {
		return true
	}
	if ProtectedInterface(iface, linkType, driver) {
		return true
	}
	if route.IsIPv6LinkLocalRoute(dst) {
		return true
	}
	if vpn.IsSplitDefault6(dst) {
		return true
	}
	if dst != nil && !route.IsIPv6Default(dst) {
		return true
	}
	return false
}

func linkHasIPv6(link LinkState) bool {
	return link.HasDefault
}

func linkGateway(link LinkState) net.IP {
	if gw := routeIPv6(link.Gateway); gw != nil {
		return gw
	}
	return route.CachedGateway6(link.Name)
}

func routeIPv6(gw net.IP) net.IP {
	if gw == nil || gw.To4() != nil {
		return nil
	}
	v6 := gw.To16()
	if v6 == nil {
		return nil
	}
	return append(net.IP(nil), v6...)
}

func globalAddr(ip net.IP) string {
	if !route.IsGlobalIPv6(ip) {
		return ""
	}
	return ip.To16().String()
}

func cloneIP(ip net.IP) net.IP {
	if ip == nil {
		return nil
	}
	return append(net.IP(nil), ip...)
}
