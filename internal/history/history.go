package history

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Metrics struct {
	State      string  `json:"state"`
	LossPct    float64 `json:"loss_pct"`
	AvgLatency string  `json:"avg_latency"`
	P95Latency string  `json:"p95_latency"`
	LinkUp     bool    `json:"link_up"`
	HasIP      bool    `json:"has_ip"`
	HasGateway bool    `json:"has_gateway"`
}

type HookRecord struct {
	Event      string `json:"event,omitempty"`
	Command    string `json:"command,omitempty"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
	TimedOut   bool   `json:"timed_out,omitempty"`
}

type Event struct {
	Time       time.Time          `json:"time"`
	From       string             `json:"from"`
	To         string             `json:"to"`
	Reason     string             `json:"reason"`
	Mode       string             `json:"mode"`
	Primary    Metrics            `json:"primary"`
	Backup     Metrics            `json:"backup"`
	Interfaces map[string]Metrics `json:"interfaces,omitempty"`
	Hook       *HookRecord        `json:"hook,omitempty"`
}

// Log is a concurrency-safe ring buffer with optional JSONL persistence.
type Log struct {
	mu     sync.Mutex
	size   int
	path   string
	events []Event
}

func New(size int, path string) *Log {
	if size < 1 {
		size = 100
	}
	return &Log{size: size, path: path}
}

func (l *Log) Load() error {
	if l.path == "" {
		return nil
	}
	f, err := os.Open(l.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	var loaded []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		loaded = append(loaded, ev)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	trimmed := false
	if len(loaded) > l.size {
		loaded = append([]Event(nil), loaded[len(loaded)-l.size:]...)
		trimmed = true
	}
	l.mu.Lock()
	l.events = loaded
	l.mu.Unlock()
	if trimmed {
		return l.rewrite(loaded)
	}
	return nil
}

func (l *Log) Append(ev Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, ev)
	overflow := len(l.events) > l.size
	if overflow {
		trimmed := make([]Event, l.size)
		copy(trimmed, l.events[len(l.events)-l.size:])
		l.events = trimmed
	}
	if l.path == "" {
		return nil
	}
	if overflow {
		return l.rewriteLocked()
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	if err := enc.Encode(ev); err != nil {
		return fmt.Errorf("write history: %w", err)
	}
	return nil
}

func (l *Log) rewrite(events []Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path == "" {
		return nil
	}
	return writeEvents(l.path, events)
}

func (l *Log) rewriteLocked() error {
	return writeEvents(l.path, l.events)
}

func writeEvents(path string, events []Event) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".netshift-history-*.jsonl")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	enc := json.NewEncoder(tmp)
	for _, ev := range events {
		if err := enc.Encode(ev); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write history: %w", err)
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func (l *Log) Recent(limit int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit > len(l.events) {
		limit = len(l.events)
	}
	start := len(l.events) - limit
	out := make([]Event, limit)
	copy(out, l.events[start:])
	return out
}

func (l *Log) Last() (Event, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.events) == 0 {
		return Event{}, false
	}
	return l.events[len(l.events)-1], true
}
