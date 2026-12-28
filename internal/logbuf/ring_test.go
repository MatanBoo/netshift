package logbuf

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

func TestRingKeepsLastLinesAndIsThreadSafe(t *testing.T) {
	ring := New(3)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			ring.Add("line")
		}(i)
	}
	wg.Wait()
	if got := len(ring.Snapshot()); got != 3 {
		t.Fatalf("len=%d", got)
	}
	ring.Add("one")
	ring.Add("two")
	ring.Add("three")
	ring.Add("four")
	got := strings.Join(ring.Snapshot(), ",")
	if got != "two,three,four" {
		t.Fatalf("snapshot=%q", got)
	}
}

func TestWrapCapturesSlogLines(t *testing.T) {
	var buf bytes.Buffer
	base := slog.New(slog.NewTextHandler(&buf, nil))
	log, ring := Wrap(base, 10)
	log.Info("switching active WAN", "from", "eth0", "to", "usb0")
	log.Warn("could not persist runtime state", "err", "disk full")
	text := ring.Text()
	if !strings.Contains(text, "switching active WAN") || !strings.Contains(text, "from=eth0") {
		t.Fatalf("missing info line: %s", text)
	}
	if !strings.Contains(text, "could not persist runtime state") {
		t.Fatalf("missing warn line: %s", text)
	}
	if !strings.Contains(buf.String(), "switching active WAN") {
		t.Fatal("wrapped logger must still write to the original handler")
	}
	_ = context.Background()
}
