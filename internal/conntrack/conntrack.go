package conntrack

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/virtif"
)

const (
	ModeAuto = "auto"
	ModeOff  = "off"

	// FlushTimeout bounds each conntrack invocation so WAN failover is never stalled.
	FlushTimeout = 2 * time.Second
)

var deletedRE = regexp.MustCompile(`(?i)(\d+)\s+flow entries have been deleted`)

// Status is the live Docker / conntrack compatibility snapshot.
type Status struct {
	Mode             string     `json:"mode"`
	Available        bool       `json:"available"`
	DetectedBridges  []string   `json:"detected_bridges"`
	LastFlushAt      *time.Time `json:"last_flush_at,omitempty"`
	LastFlushIP      string     `json:"last_flush_ip,omitempty"`
	LastFlushedCount int        `json:"last_flushed_count"`
	LastError        string     `json:"last_error,omitempty"`
}

// Host abstracts conntrack CLI and interface listing so unit tests can mock them.
type Host struct {
	LookPath   func(string) (string, error)
	Run        func(ctx context.Context, name string, args ...string) (stdout string, exitCode int, err error)
	ListIfaces func() ([]virtif.Iface, error)
	Now        func() time.Time
}

// Manager performs targeted NAT conntrack cleanup and tracks status.
type Manager struct {
	mu   sync.Mutex
	host Host
	mode string

	lastFlushAt      time.Time
	lastFlushIP      string
	lastFlushedCount int
	lastError        string
}

// New returns a manager that talks to the live host.
func New() *Manager {
	return &Manager{
		host: defaultHost(),
		mode: ModeAuto,
	}
}

func defaultHost() Host {
	return Host{
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, name string, args ...string) (string, int, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			out, err := cmd.CombinedOutput()
			text := strings.TrimSpace(string(out))
			if err != nil {
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					return text, ee.ExitCode(), nil
				}
				return text, -1, err
			}
			return text, 0, nil
		},
		ListIfaces: virtif.HostIfaces,
		Now:        time.Now,
	}
}

// SetHost overrides OS access. Used by unit tests.
func (m *Manager) SetHost(h Host) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if h.LookPath != nil {
		m.host.LookPath = h.LookPath
	}
	if h.Run != nil {
		m.host.Run = h.Run
	}
	if h.ListIfaces != nil {
		m.host.ListIfaces = h.ListIfaces
	}
	if h.Now != nil {
		m.host.Now = h.Now
	}
}

// SetMode updates conntrack.mode.
func (m *Manager) SetMode(mode string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = NormalizeMode(mode)
}

// Mode returns the current mode.
func (m *Manager) Mode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return NormalizeMode(m.mode)
}

// NormalizeMode maps omitted or alias values onto auto or off.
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

// Available reports whether the conntrack CLI is on PATH. Missing tools are
// not an error.
func (m *Manager) Available() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.availableLocked()
}

func (m *Manager) availableLocked() bool {
	look := m.host.LookPath
	if look == nil {
		look = exec.LookPath
	}
	_, err := look("conntrack")
	return err == nil
}

func (m *Manager) bridgesLocked() []string {
	list := m.host.ListIfaces
	if list == nil {
		list = virtif.HostIfaces
	}
	ifaces, err := list()
	if err != nil {
		return []string{}
	}
	bridges := virtif.ListActiveBridges(ifaces)
	if bridges == nil {
		return []string{}
	}
	return bridges
}

// Status returns the live snapshot.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{
		Mode:             NormalizeMode(m.mode),
		Available:        m.availableLocked(),
		DetectedBridges:  m.bridgesLocked(),
		LastFlushIP:      m.lastFlushIP,
		LastFlushedCount: m.lastFlushedCount,
		LastError:        m.lastError,
	}
	if !m.lastFlushAt.IsZero() {
		t := m.lastFlushAt.UTC()
		st.LastFlushAt = &t
	}
	return st
}

// FlushNAT deletes NAT/MASQUERADE conntrack entries pinned to wanIP only.
// It never runs a blanket conntrack -F flush. Missing CLI is a no-op.
func (m *Manager) FlushNAT(wanIP string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushNATLocked(wanIP)
}

func (m *Manager) flushNATLocked(wanIP string) (int, error) {
	ip := net.ParseIP(strings.TrimSpace(wanIP))
	if ip == nil || ip.To4() == nil {
		err := fmt.Errorf("conntrack flush requires a known IPv4 WAN address")
		m.lastError = err.Error()
		return 0, err
	}
	v4 := ip.To4().String()
	if !m.availableLocked() {
		m.lastError = ""
		return 0, nil
	}

	total := 0
	var firstErr error
	for _, args := range [][]string{
		{"-D", "--src-nat", v4},
		{"-D", "--reply-dst", v4},
	} {
		n, err := m.runDeleteLocked(args)
		total += n
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	now := time.Now
	if m.host.Now != nil {
		now = m.host.Now
	}
	m.lastFlushAt = now()
	m.lastFlushIP = v4
	m.lastFlushedCount = total
	if firstErr != nil {
		m.lastError = firstErr.Error()
		return total, firstErr
	}
	m.lastError = ""
	return total, nil
}

func (m *Manager) runDeleteLocked(args []string) (int, error) {
	for _, a := range args {
		if a == "-F" || a == "--flush" {
			return 0, fmt.Errorf("refusing blanket conntrack flush")
		}
	}
	run := m.host.Run
	if run == nil {
		return 0, fmt.Errorf("conntrack runner is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), FlushTimeout)
	defer cancel()
	out, code, err := run(ctx, "conntrack", args...)
	if err != nil {
		return 0, err
	}
	n := parseDeletedCount(out)
	if code == 0 || isZeroEntries(code, out, n) {
		return n, nil
	}
	if strings.TrimSpace(out) == "" {
		return n, fmt.Errorf("conntrack %s: exit %d", strings.Join(args, " "), code)
	}
	return n, fmt.Errorf("conntrack %s: exit %d (%s)", strings.Join(args, " "), code, out)
}

func parseDeletedCount(out string) int {
	m := deletedRE.FindStringSubmatch(out)
	if len(m) < 2 {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func isZeroEntries(code int, out string, n int) bool {
	if n != 0 {
		return false
	}
	if code != 1 {
		return false
	}
	lower := strings.ToLower(out)
	return strings.Contains(lower, "0 flow entries have been deleted") || strings.TrimSpace(out) == ""
}

// ContainsFlush reports whether args include a blanket flush flag. Tests use this
// to assert targeted deletes never escalate to conntrack -F.
func ContainsFlush(args []string) bool {
	for _, a := range args {
		if a == "-F" || a == "--flush" {
			return true
		}
	}
	return false
}
