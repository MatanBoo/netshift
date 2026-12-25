package daemon

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/conntrack"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/virtif"
)

type ctMock struct {
	mu        sync.Mutex
	available bool
	calls     [][]string
}

func (m *ctMock) manager() *conntrack.Manager {
	mgr := conntrack.New()
	mgr.SetHost(conntrack.Host{
		LookPath: func(name string) (string, error) {
			if name != "conntrack" || !m.available {
				return "", fmt.Errorf("not found")
			}
			return "/usr/sbin/conntrack", nil
		},
		Run: func(ctx context.Context, name string, args ...string) (string, int, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.calls = append(m.calls, append([]string{name}, args...))
			if conntrack.ContainsFlush(args) {
				return "", 1, fmt.Errorf("blanket flush is forbidden")
			}
			return "1 flow entries have been deleted", 0, nil
		},
		ListIfaces: func() ([]virtif.Iface, error) {
			return []virtif.Iface{{Name: "docker0", Up: true}, {Name: "eth0", Up: true}}, nil
		},
		Now: time.Now,
	})
	return mgr
}

func TestDaemonConntrackModeFlushAndFailover(t *testing.T) {
	cfg := testConfig()
	cfg.Conntrack.Mode = "auto"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	mock := &ctMock{available: true}
	d.SetConntrackManager(mock.manager())

	st := d.Conntrack()
	if st.Mode != "auto" {
		t.Fatalf("mode=%s", st.Mode)
	}
	if err := d.UpdateConntrack(api.ConntrackRequest{Mode: "protect"}); err == nil {
		t.Fatal("expected invalid mode to fail")
	}
	if err := d.UpdateConntrack(api.ConntrackRequest{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	if d.Conntrack().Mode != "off" {
		t.Fatalf("mode=%s", d.Conntrack().Mode)
	}
	if err := d.UpdateConntrack(api.ConntrackRequest{Mode: "auto"}); err != nil {
		t.Fatal(err)
	}

	d.mu.Lock()
	d.lastWANIP["eth0"] = "192.168.1.10"
	d.lastWANIP["usb0"] = "192.168.42.2"
	d.mu.Unlock()
	if err := d.UpdateConntrack(api.ConntrackRequest{Action: "flush"}); err != nil {
		t.Fatal(err)
	}
	mock.mu.Lock()
	flushCalls := append([][]string(nil), mock.calls...)
	mock.mu.Unlock()
	if len(flushCalls) == 0 {
		t.Fatal("expected targeted flush of inactive WAN IP")
	}
	for _, call := range flushCalls {
		joined := strings.Join(call, " ")
		if conntrack.ContainsFlush(call[1:]) {
			t.Fatalf("blanket flush in %v", call)
		}
		if strings.Contains(joined, "192.168.1.10") {
			t.Fatalf("flushed active WAN IP: %v", call)
		}
	}

	if err := d.UpdateConntrack(api.ConntrackRequest{Action: "wipe"}); err == nil {
		t.Fatal("expected invalid action to fail")
	}

	mock.mu.Lock()
	mock.calls = nil
	mock.mu.Unlock()
	d.flushConntrackOnSwitch("eth0", []failover.Snapshot{{Name: "eth0", Address: "192.168.1.10"}})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mock.mu.Lock()
		n := len(mock.calls)
		mock.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if len(mock.calls) < 2 {
		t.Fatalf("failover flush calls=%v", mock.calls)
	}
	for _, call := range mock.calls {
		if conntrack.ContainsFlush(call[1:]) {
			t.Fatalf("blanket flush in %v", call)
		}
		if !strings.Contains(strings.Join(call, " "), "192.168.1.10") {
			t.Fatalf("expected old WAN IP in %v", call)
		}
	}
}

func TestDaemonConntrackModeOffSkipsFailoverFlush(t *testing.T) {
	cfg := testConfig()
	cfg.Conntrack.Mode = "off"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{}}
	prober := &fakeProber{success: map[string]bool{}}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	mock := &ctMock{available: true}
	d.SetConntrackManager(mock.manager())
	d.flushConntrackOnSwitch("eth0", []failover.Snapshot{{Name: "eth0", Address: "192.168.1.10"}})
	time.Sleep(50 * time.Millisecond)
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if len(mock.calls) != 0 {
		t.Fatalf("mode off still flushed: %v", mock.calls)
	}
}

func TestDaemonConntrackUnavailableIsGraceful(t *testing.T) {
	cfg := testConfig()
	cfg.Conntrack.Mode = "auto"
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	mock := &ctMock{available: false}
	d.SetConntrackManager(mock.manager())
	st := d.Conntrack()
	if st.Available {
		t.Fatal("expected available=false")
	}
	d.flushConntrackOnSwitch("eth0", []failover.Snapshot{{Name: "eth0", Address: "192.168.1.10"}})
	time.Sleep(50 * time.Millisecond)
	if d.Conntrack().LastError != "" {
		t.Fatalf("last_error=%s", d.Conntrack().LastError)
	}
}
