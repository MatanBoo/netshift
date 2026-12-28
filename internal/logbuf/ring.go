package logbuf

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const DefaultSize = 800

// Ring is a bounded, thread-safe in-memory log of recent daemon lines.
type Ring struct {
	mu    sync.Mutex
	lines []string
	max   int
}

// New returns a ring that keeps the last max lines.
func New(max int) *Ring {
	if max <= 0 {
		max = DefaultSize
	}
	return &Ring{max: max}
}

// Add appends one already-formatted log line.
func (r *Ring) Add(line string) {
	if r == nil {
		return
	}
	line = strings.TrimRight(line, "\n")
	if line == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) >= r.max {
		copy(r.lines, r.lines[1:])
		r.lines[len(r.lines)-1] = line
		return
	}
	r.lines = append(r.lines, line)
}

// Snapshot returns a copy of the buffered lines, oldest first.
func (r *Ring) Snapshot() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

// Text joins the buffered lines with a trailing newline.
func (r *Ring) Text() string {
	lines := r.Snapshot()
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// Wrap returns a logger that writes to both log's handler and a new ring.
func Wrap(log *slog.Logger, max int) (*slog.Logger, *Ring) {
	if log == nil {
		log = slog.Default()
	}
	ring := New(max)
	return slog.New(NewHandler(ring, log.Handler())), ring
}

// Handler forwards records to next and also stores a text line in ring.
type Handler struct {
	next  slog.Handler
	ring  *Ring
	attrs []slog.Attr
	group string
}

// NewHandler captures records from next into ring.
func NewHandler(ring *Ring, next slog.Handler) *Handler {
	if next == nil {
		next = slog.Default().Handler()
	}
	return &Handler{next: next, ring: ring}
}

func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *Handler) Handle(ctx context.Context, rec slog.Record) error {
	h.ring.Add(formatRecord(rec, h.attrs, h.group))
	return h.next.Handle(ctx, rec)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cloned := append([]slog.Attr(nil), h.attrs...)
	cloned = append(cloned, attrs...)
	return &Handler{next: h.next.WithAttrs(attrs), ring: h.ring, attrs: cloned, group: h.group}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	group := name
	if h.group != "" && name != "" {
		group = h.group + "." + name
	} else if h.group != "" {
		group = h.group
	}
	return &Handler{next: h.next.WithGroup(name), ring: h.ring, attrs: append([]slog.Attr(nil), h.attrs...), group: group}
}

func formatRecord(rec slog.Record, attrs []slog.Attr, group string) string {
	var b strings.Builder
	ts := rec.Time
	if ts.IsZero() {
		ts = time.Now()
	}
	fmt.Fprintf(&b, "%s %s %s", ts.UTC().Format(time.RFC3339), rec.Level.String(), rec.Message)
	writeAttrs(&b, attrs, group)
	rec.Attrs(func(a slog.Attr) bool {
		writeAttr(&b, a, group)
		return true
	})
	return b.String()
}

func writeAttrs(b *strings.Builder, attrs []slog.Attr, group string) {
	for _, a := range attrs {
		writeAttr(b, a, group)
	}
}

func writeAttr(b *strings.Builder, a slog.Attr, group string) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	key := a.Key
	if group != "" {
		key = group + "." + key
	}
	fmt.Fprintf(b, " %s=%v", key, a.Value.Any())
}
