package rpfilter

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

const (
	ModeAuto = "auto"
	ModeOff  = "off"

	// Strict is Linux reverse-path filtering that drops packets whose source
	// is not reachable via the receiving interface. Dual-WAN return traffic
	// is silently discarded in this mode.
	Strict = 1
	// Loose accepts a packet if the source is reachable via any interface.
	Loose = 2
	// Disabled turns reverse-path filtering off. netshift never writes 0.
	Disabled = 0

	defaultProcRoot = "/proc/sys/net/ipv4/conf"
)

// InterfaceStatus is the live rp_filter view of one managed WAN.
type InterfaceStatus struct {
	Name      string `json:"name"`
	Value     int    `json:"value"`
	Effective int    `json:"effective"`
	Adjusted  bool   `json:"adjusted"`
}

// Status is the live reverse-path filtering snapshot.
type Status struct {
	Mode       string            `json:"mode"`
	All        int               `json:"all"`
	Interfaces []InterfaceStatus `json:"interfaces"`
	Healthy    bool              `json:"healthy"`
	LastError  string            `json:"last_error,omitempty"`
}

// FS abstracts /proc/sys so unit tests can mock reads and writes.
type FS interface {
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
}

type osFS struct{}

func (osFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }
func (osFS) WriteFile(name string, data []byte, perm os.FileMode) error {
	return os.WriteFile(name, data, perm)
}

// Manager reads and, in auto mode, loosens strict rp_filter on managed WANs.
type Manager struct {
	mu       sync.Mutex
	fs       FS
	procRoot string
	mode     string

	previous  map[string]int
	adjusted  map[string]bool
	lastError string
	logged    map[string]bool
	status    Status
}

// New returns a manager that talks to the live /proc/sys tree.
func New() *Manager {
	return NewWithFS(osFS{}, defaultProcRoot)
}

// NewWithFS returns a manager backed by fs. procRoot is the conf directory.
func NewWithFS(sys FS, procRoot string) *Manager {
	if sys == nil {
		sys = osFS{}
	}
	if strings.TrimSpace(procRoot) == "" {
		procRoot = defaultProcRoot
	}
	return &Manager{
		fs:       sys,
		procRoot: procRoot,
		mode:     ModeAuto,
		previous: map[string]int{},
		adjusted: map[string]bool{},
		logged:   map[string]bool{},
		status: Status{
			Mode:       ModeAuto,
			Interfaces: []InterfaceStatus{},
			Healthy:    true,
		},
	}
}

// SetMode updates auto or off. Unknown values fall back to auto.
func (m *Manager) SetMode(mode string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = NormalizeMode(mode)
}

// Mode returns the current policy.
func (m *Manager) Mode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mode
}

// NormalizeMode maps user input onto auto or off.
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

// Effective returns Linux's reverse-path filter: max(all, iface).
func Effective(all, iface int) int {
	if all > iface {
		return all
	}
	return iface
}

// Apply inspects managed WAN interfaces and, in auto mode, loosens strict
// filtering from 1 to 2. It never writes 0. Read-only /proc/sys degrades
// with a non-fatal last_error.
func (m *Manager) Apply(wans []string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyLocked(wans)
}

// Status returns the last snapshot, refreshing values without writing.
func (m *Manager) Status(wans []string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, err := m.inspectLocked(wans)
	if err != nil && m.lastError == "" {
		st.LastError = err.Error()
	} else if m.lastError != "" {
		st.LastError = m.lastError
	}
	m.status = st
	return cloneStatus(st)
}

// ShouldLog reports whether a degradation note should be emitted once.
func (m *Manager) ShouldLog(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.logged[key] {
		return false
	}
	m.logged[key] = true
	return true
}

func (m *Manager) applyLocked(wans []string) Status {
	st, err := m.inspectLocked(wans)
	if err != nil {
		m.lastError = err.Error()
		st.LastError = m.lastError
		st.Healthy = false
		m.status = st
		return cloneStatus(st)
	}
	m.lastError = ""
	if m.mode != ModeAuto {
		st.LastError = ""
		m.status = st
		return cloneStatus(st)
	}

	changed := false
	if st.All == Strict {
		if err := m.writeLocked("all", Loose); err != nil {
			m.lastError = degradeMessage(err)
			st.LastError = m.lastError
			st.Healthy = false
			m.status = st
			return cloneStatus(st)
		}
		changed = true
	}

	for _, iface := range st.Interfaces {
		if iface.Value != Strict {
			continue
		}
		if err := m.writeLocked(iface.Name, Loose); err != nil {
			m.lastError = degradeMessage(err)
			st.LastError = m.lastError
			st.Healthy = false
			m.status = st
			return cloneStatus(st)
		}
		changed = true
	}

	if changed {
		st, err = m.inspectLocked(wans)
		if err != nil {
			m.lastError = degradeMessage(err)
			st.LastError = m.lastError
			st.Healthy = false
			m.status = st
			return cloneStatus(st)
		}
	}
	st.Healthy = healthy(st)
	st.LastError = ""
	m.status = st
	return cloneStatus(st)
}

func (m *Manager) inspectLocked(wans []string) (Status, error) {
	st := Status{
		Mode:       m.mode,
		Interfaces: []InterfaceStatus{},
		Healthy:    true,
	}
	all, err := m.readLocked("all")
	if err != nil {
		st.Healthy = false
		st.LastError = degradeMessage(err)
		return st, err
	}
	st.All = all
	seen := map[string]bool{}
	for _, raw := range wans {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] || !safeIface(name) {
			continue
		}
		seen[name] = true
		value, err := m.readLocked(name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				st.Interfaces = append(st.Interfaces, InterfaceStatus{
					Name:      name,
					Value:     -1,
					Effective: all,
					Adjusted:  m.adjusted[name],
				})
				continue
			}
			st.Healthy = false
			st.LastError = degradeMessage(err)
			return st, err
		}
		st.Interfaces = append(st.Interfaces, InterfaceStatus{
			Name:      name,
			Value:     value,
			Effective: Effective(all, value),
			Adjusted:  m.adjusted[name] || (m.adjusted["all"] && Effective(all, value) != Strict),
		})
	}
	st.Healthy = healthy(st)
	return st, nil
}

func healthy(st Status) bool {
	for _, iface := range st.Interfaces {
		if iface.Effective == Strict {
			return false
		}
	}
	return true
}

func (m *Manager) readLocked(name string) (int, error) {
	data, err := m.fs.ReadFile(m.path(name))
	if err != nil {
		return 0, err
	}
	text := strings.TrimSpace(string(data))
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("parse rp_filter %s: %w", name, err)
	}
	return n, nil
}

func (m *Manager) writeLocked(name string, value int) error {
	if value == Disabled {
		return fmt.Errorf("refusing to disable rp_filter on %s", name)
	}
	if value != Loose {
		return fmt.Errorf("rp_filter write only supports loose mode (2)")
	}
	path := m.path(name)
	if _, seen := m.previous[name]; !seen {
		if cur, err := m.readLocked(name); err == nil {
			m.previous[name] = cur
		}
	}
	if err := m.fs.WriteFile(path, []byte(strconv.Itoa(value)+"\n"), 0o644); err != nil {
		return err
	}
	m.adjusted[name] = true
	return nil
}

func (m *Manager) path(name string) string {
	return filepath.Join(m.procRoot, name, "rp_filter")
}

func safeIface(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return false
	}
	return true
}

func degradeMessage(err error) string {
	if err == nil {
		return ""
	}
	if isReadOnly(err) {
		return "cannot adjust rp_filter: /proc/sys is read-only or permission was denied"
	}
	return err.Error()
}

func isReadOnly(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, os.ErrPermission) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.EACCES, syscall.EPERM, syscall.EROFS:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "read-only") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "operation not permitted")
}

func cloneStatus(st Status) Status {
	out := st
	if st.Interfaces == nil {
		out.Interfaces = []InterfaceStatus{}
	} else {
		out.Interfaces = append([]InterfaceStatus(nil), st.Interfaces...)
	}
	return out
}

// Previous returns recorded original values for adjusted knobs.
func (m *Manager) Previous() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]int, len(m.previous))
	for k, v := range m.previous {
		out[k] = v
	}
	return out
}
