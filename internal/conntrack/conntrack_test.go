package conntrack

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/virtif"
)

type mockHost struct {
	mu        sync.Mutex
	available bool
	calls     [][]string
	outputs   map[string]mockResult
}

type mockResult struct {
	out  string
	code int
	err  error
}

func (m *mockHost) host() Host {
	return Host{
		LookPath: func(name string) (string, error) {
			if name != "conntrack" || !m.available {
				return "", fmt.Errorf("not found")
			}
			return "/usr/sbin/conntrack", nil
		},
		Run: func(ctx context.Context, name string, args ...string) (string, int, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			copied := append([]string{name}, args...)
			m.calls = append(m.calls, copied)
			if ContainsFlush(args) {
				return "", 1, fmt.Errorf("blanket flush is forbidden")
			}
			key := strings.Join(args, " ")
			if res, ok := m.outputs[key]; ok {
				return res.out, res.code, res.err
			}
			return "0 flow entries have been deleted", 1, nil
		},
		ListIfaces: func() ([]virtif.Iface, error) {
			return []virtif.Iface{
				{Name: "eth0", Up: true},
				{Name: "docker0", Up: true},
				{Name: "br-abc", Up: true},
				{Name: "veth99", Up: true},
			}, nil
		},
		Now: func() time.Time { return time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC) },
	}
}

func TestFlushNATTargetsOldWANOnly(t *testing.T) {
	mock := &mockHost{
		available: true,
		outputs: map[string]mockResult{
			"-D --src-nat 203.0.113.10":   {out: "3 flow entries have been deleted", code: 0},
			"-D --reply-dst 203.0.113.10": {out: "2 flow entries have been deleted", code: 0},
		},
	}
	mgr := New()
	mgr.SetHost(mock.host())

	n, err := mgr.FlushNAT("203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("flushed=%d", n)
	}
	if len(mock.calls) != 2 {
		t.Fatalf("calls=%v", mock.calls)
	}
	for _, call := range mock.calls {
		if call[0] != "conntrack" {
			t.Fatalf("call=%v", call)
		}
		if ContainsFlush(call[1:]) {
			t.Fatalf("blanket flush in %v", call)
		}
		joined := strings.Join(call, " ")
		if !strings.Contains(joined, "203.0.113.10") {
			t.Fatalf("missing old WAN IP in %v", call)
		}
		if strings.Contains(joined, "198.51.100.20") {
			t.Fatalf("touched unrelated IP in %v", call)
		}
	}
	st := mgr.Status()
	if st.LastFlushIP != "203.0.113.10" || st.LastFlushedCount != 5 {
		t.Fatalf("status=%+v", st)
	}
	if len(st.DetectedBridges) != 2 || st.DetectedBridges[0] != "br-abc" || st.DetectedBridges[1] != "docker0" {
		t.Fatalf("bridges=%v", st.DetectedBridges)
	}
}

func TestFlushNATZeroEntriesExitCode1(t *testing.T) {
	mock := &mockHost{available: true}
	mgr := New()
	mgr.SetHost(mock.host())
	n, err := mgr.FlushNAT("203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("flushed=%d", n)
	}
	if mgr.Status().LastError != "" {
		t.Fatalf("last_error=%s", mgr.Status().LastError)
	}
}

func TestUnavailableConntrackIsGraceful(t *testing.T) {
	mock := &mockHost{available: false}
	mgr := New()
	mgr.SetHost(mock.host())
	if mgr.Available() {
		t.Fatal("expected unavailable")
	}
	n, err := mgr.FlushNAT("203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("flushed=%d", n)
	}
	if len(mock.calls) != 0 {
		t.Fatalf("ran conntrack while unavailable: %v", mock.calls)
	}
	st := mgr.Status()
	if st.Available {
		t.Fatal("status.available should be false")
	}
	if st.LastError != "" {
		t.Fatalf("unavailable must not set last_error, got %q", st.LastError)
	}
}

func TestModeOffStillReportsStatus(t *testing.T) {
	mock := &mockHost{available: true}
	mgr := New()
	mgr.SetHost(mock.host())
	mgr.SetMode("off")
	st := mgr.Status()
	if st.Mode != ModeOff {
		t.Fatalf("mode=%s", st.Mode)
	}
	if !ValidMode("auto") || !ValidMode("off") || ValidMode("protect") {
		t.Fatal("mode validation")
	}
}

func TestFlushNATRejectsInvalidIP(t *testing.T) {
	mgr := New()
	mgr.SetHost((&mockHost{available: true}).host())
	if _, err := mgr.FlushNAT("not-an-ip"); err == nil {
		t.Fatal("expected invalid IP to fail")
	}
	if _, err := mgr.FlushNAT(""); err == nil {
		t.Fatal("expected empty IP to fail")
	}
}

func TestNeverUsesBlanketFlushFlag(t *testing.T) {
	if ContainsFlush([]string{"-D", "--src-nat", "203.0.113.10"}) {
		t.Fatal("targeted delete is not a flush")
	}
	if !ContainsFlush([]string{"-F"}) || !ContainsFlush([]string{"--flush"}) {
		t.Fatal("expected -F/--flush detection")
	}
}
