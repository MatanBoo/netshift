package daemon

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

type fakeChecker struct {
	mu    sync.Mutex
	links map[string]probe.LinkStatus
}

func (f *fakeChecker) Inspect(iface, configuredGateway string) (probe.LinkStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.links[iface]
	st.Name = iface
	return st, nil
}

func (f *fakeChecker) set(iface string, st probe.LinkStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.links[iface] = st
}

type fakeProber struct {
	mu      sync.Mutex
	success map[string]bool
	latency time.Duration
}

func (f *fakeProber) Probe(ctx context.Context, iface string, src net.IP, target string, timeout time.Duration) probe.TargetResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := f.success[iface]
	return probe.TargetResult{Target: target, Success: ok, Latency: f.latency}
}

func testConfig() config.Config {
	cfg := config.Defaults()
	cfg.Interfaces.Primary.Name = "eth0"
	cfg.Interfaces.Backup.Name = "usb0"
	cfg.Probes.Interval = config.Duration(20 * time.Millisecond)
	cfg.Probes.Timeout = config.Duration(10 * time.Millisecond)
	cfg.Probes.Window = config.Duration(200 * time.Millisecond)
	cfg.Failover.MinSamples = 3
	cfg.Failover.Cooldown = config.Duration(50 * time.Millisecond)
	cfg.Failover.RecoveryWindow = config.Duration(80 * time.Millisecond)
	cfg.Routing.ReconcileEvery = config.Duration(20 * time.Millisecond)
	cfg.API.Socket = ""
	cfg.History.Path = ""
	cfg.History.Size = 20
	return cfg
}

func upLink(ip, gw string) probe.LinkStatus {
	return probe.LinkStatus{
		Exists:  true,
		LinkUp:  true,
		Address: net.ParseIP(ip),
		Gateway: net.ParseIP(gw),
		HasIP:   true,
		HasGW:   true,
	}
}

func TestDaemonFailoverAndManualOverride(t *testing.T) {
	cfg := testConfig()
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	routes := &route.Memory{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, routes)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Drive probe + evaluate without starting the API listener.
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.probeOnce(ctx, d.backup, cfg.Probes.Timeout.Duration())
		d.evaluate(time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	if d.Status().Active != "eth0" {
		t.Fatalf("expected primary active, got %s", d.Status().Active)
	}

	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})

	deadline = time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.probeOnce(ctx, d.backup, cfg.Probes.Timeout.Duration())
		d.evaluate(time.Now())
		if d.engine.Active() == "usb0" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if d.Status().Active != "usb0" {
		t.Fatalf("expected failover to backup, status=%+v", d.Status())
	}
	if routes.Active.Iface != "usb0" && routes.Standby.Iface != "usb0" {
		t.Fatalf("routes not updated: %+v %+v", routes.Active, routes.Standby)
	}

	if err := d.Switch("primary"); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if st.Mode != "manual" || st.Active != "eth0" {
		t.Fatalf("manual switch failed: %+v", st)
	}
	if err := d.Auto(); err != nil {
		t.Fatal(err)
	}
	if d.Status().Mode != "auto" {
		t.Fatal("expected auto mode")
	}

	st = d.Status()
	if len(st.Interfaces) != 2 {
		t.Fatalf("interfaces=%d", len(st.Interfaces))
	}
	if len(st.Interfaces[0].Samples) == 0 || len(st.Interfaces[1].Samples) == 0 {
		t.Fatalf("expected probe samples for charts: %+v", st.Interfaces)
	}
	if st.WebListen == "" {
		t.Fatal("expected web listen address in status")
	}
}
