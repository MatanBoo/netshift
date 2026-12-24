package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultSysRoot = "/sys"

// Reader returns kernel RX/TX byte counters for one interface.
type Reader interface {
	Read(iface string) (rx, tx uint64, err error)
}

// SysfsReader reads /sys/class/net/<iface>/statistics/{rx,tx}_bytes.
type SysfsReader struct {
	Root string
}

func (r SysfsReader) root() string {
	if strings.TrimSpace(r.Root) == "" {
		return DefaultSysRoot
	}
	return r.Root
}

func (r SysfsReader) Read(iface string) (uint64, uint64, error) {
	iface = strings.TrimSpace(iface)
	if iface == "" || strings.Contains(iface, "/") || iface == "." || iface == ".." {
		return 0, 0, fmt.Errorf("invalid interface name %q", iface)
	}
	base := filepath.Join(r.root(), "class", "net", iface, "statistics")
	rx, err := readUintFile(filepath.Join(base, "rx_bytes"))
	if err != nil {
		return 0, 0, err
	}
	tx, err := readUintFile(filepath.Join(base, "tx_bytes"))
	if err != nil {
		return 0, 0, err
	}
	return rx, tx, nil
}

func readUintFile(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
}

type rawSample struct {
	rx, tx uint64
	seen   bool
}

type totals struct {
	rx, tx uint64
}

// Snapshot is the persisted cumulative usage for tracked interfaces.
type Snapshot struct {
	ResetAt    time.Time         `json:"reset_at"`
	Interfaces map[string]Counts `json:"interfaces"`
}

// Counts is cumulative RX/TX usage since the last reset.
type Counts struct {
	RXBytes uint64 `json:"rx_bytes"`
	TXBytes uint64 `json:"tx_bytes"`
}

func (c Counts) Total() uint64 { return c.RXBytes + c.TXBytes }

// Tracker accumulates interface counters and survives resets / USB reconnects
// by adding deltas instead of trusting the kernel counters as absolute usage.
type Tracker struct {
	mu      sync.Mutex
	reader  Reader
	last    map[string]rawSample
	acc     map[string]totals
	resetAt time.Time
}

func NewTracker(reader Reader) *Tracker {
	if reader == nil {
		reader = SysfsReader{}
	}
	return &Tracker{
		reader:  reader,
		last:    map[string]rawSample{},
		acc:     map[string]totals{},
		resetAt: time.Now().UTC(),
	}
}

func (t *Tracker) Load(s Snapshot) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !s.ResetAt.IsZero() {
		t.resetAt = s.ResetAt.UTC()
	}
	t.acc = map[string]totals{}
	for name, c := range s.Interfaces {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		t.acc[name] = totals{rx: c.RXBytes, tx: c.TXBytes}
	}
	t.last = map[string]rawSample{}
}

func (t *Tracker) Export() Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := Snapshot{
		ResetAt:    t.resetAt,
		Interfaces: make(map[string]Counts, len(t.acc)),
	}
	for name, c := range t.acc {
		out.Interfaces[name] = Counts{RXBytes: c.rx, TXBytes: c.tx}
	}
	return out
}

func (t *Tracker) ResetAt() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.resetAt
}

func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.acc = map[string]totals{}
	t.last = map[string]rawSample{}
	t.resetAt = time.Now().UTC()
}

// Sample reads current kernel counters and accumulates deltas.
// Missing interfaces keep their totals so a USB unplug does not wipe usage.
func (t *Tracker) Sample(ifaces []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	seen := map[string]bool{}
	for _, raw := range ifaces {
		name := strings.TrimSpace(raw)
		if name == "" || strings.EqualFold(name, "auto") || seen[name] {
			continue
		}
		seen[name] = true
		rx, tx, err := t.reader.Read(name)
		if err != nil {
			delete(t.last, name)
			continue
		}
		prev := t.last[name]
		acc := t.acc[name]
		if prev.seen {
			acc.rx += delta(prev.rx, rx)
			acc.tx += delta(prev.tx, tx)
		}
		t.acc[name] = acc
		t.last[name] = rawSample{rx: rx, tx: tx, seen: true}
	}
}

func (t *Tracker) Counts(iface string) Counts {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.acc[iface]
	return Counts{RXBytes: c.rx, TXBytes: c.tx}
}

func (t *Tracker) Total(ifaces []string) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	var sum uint64
	seen := map[string]bool{}
	for _, name := range ifaces {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		c := t.acc[name]
		sum += c.rx + c.tx
	}
	return sum
}

// delta returns the bytes transferred since the previous sample.
// A drop in the kernel counter means the interface reset or reappeared.
func delta(prev, cur uint64) uint64 {
	if cur >= prev {
		return cur - prev
	}
	return cur
}

// FormatBytes renders a compact IEC size for logs and notifications.
func FormatBytes(n uint64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// ParseLimit converts a user cap into bytes. Unit is MB or GB (IEC).
func ParseLimit(value float64, unit string) (uint64, error) {
	if value <= 0 {
		return 0, fmt.Errorf("cap value must be > 0")
	}
	switch strings.ToUpper(strings.TrimSpace(unit)) {
	case "MB":
		return uint64(value * 1024 * 1024), nil
	case "GB", "":
		return uint64(value * 1024 * 1024 * 1024), nil
	default:
		return 0, fmt.Errorf("cap unit must be MB or GB")
	}
}
