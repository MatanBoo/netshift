package daemon

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/ipv6"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func ipv6Daemon(t *testing.T, table *ipv6.MemoryTable) (*Daemon, *fakeChecker, *fakeProber) {
	t.Helper()
	cfg := testConfig()
	cfg.IPv6.Mode = "auto"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	d.SetIPv6Manager(ipv6.NewWithTable(table))
	return d, checker, prober
}

func driveIPv6(t *testing.T, d *Daemon, cfgWait time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deadline := time.Now().Add(cfgWait)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, 10*time.Millisecond)
		d.probeOnce(ctx, d.backup, 10*time.Millisecond)
		d.evaluate(time.Now())
		time.Sleep(15 * time.Millisecond)
	}
}

func waitActive(t *testing.T, d *Daemon, want string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, 10*time.Millisecond)
		d.probeOnce(ctx, d.backup, 10*time.Millisecond)
		d.evaluate(time.Now())
		if d.engine.Active() == want {
			_ = d.commitRoutes("test")
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected active %s, got %s", want, d.engine.Active())
}

func dualStackMemory() *ipv6.MemoryTable {
	return &ipv6.MemoryTable{Links: map[string]*ipv6.MemoryLink{
		"eth0": {
			Name: "eth0", GlobalAddr: net.ParseIP("2001:db8:1::10"),
			Gateway: net.ParseIP("fe80::1"), HasDefault: true, Metric: 100,
		},
		"usb0": {
			Name: "usb0", GlobalAddr: net.ParseIP("2001:db8:2::10"),
			Gateway: net.ParseIP("fe80::2"), HasDefault: true, Metric: 200,
		},
	}}
}

func TestDaemonIPv6DualStackMetricSwitch(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	d, checker, prober := ipv6Daemon(t, table)
	driveIPv6(t, d, 250*time.Millisecond)
	if d.Status().Active != "eth0" {
		t.Fatalf("expected primary, got %s", d.Status().Active)
	}
	if table.Link("eth0").Metric != 100 || table.Link("usb0").Metric != 500 {
		t.Fatalf("primary ipv6 metrics eth0=%d usb0=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}

	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})
	waitActive(t, d, "usb0")
	if table.Link("eth0").Metric != 500 || table.Link("usb0").Metric != 100 {
		t.Fatalf("failover ipv6 metrics eth0=%d usb0=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}
	st := d.IPv6()
	if !st.Available || st.Mode != "auto" {
		t.Fatalf("ipv6 status=%+v", st)
	}
	found := false
	for _, iface := range d.Status().Interfaces {
		if iface.Name == "usb0" {
			found = true
			if iface.IPv6Address == "" || iface.IPv6Gateway == "" || !iface.IPv6Default {
				t.Fatalf("usb0 ipv6 fields=%+v", iface)
			}
		}
	}
	if !found {
		t.Fatal("missing usb0 status")
	}
}

func TestDaemonIPv6SuppressAndRestore(t *testing.T) {
	route.ResetGateway6Cache()
	table := &ipv6.MemoryTable{Links: map[string]*ipv6.MemoryLink{
		"eth0": {
			Name: "eth0", GlobalAddr: net.ParseIP("2001:db8:1::10"),
			Gateway: net.ParseIP("fe80::1"), HasDefault: true, Metric: 100,
		},
		"usb0": {Name: "usb0"},
	}}
	d, checker, prober := ipv6Daemon(t, table)
	driveIPv6(t, d, 250*time.Millisecond)
	if !table.Link("eth0").HasDefault {
		t.Fatal("primary ipv6 default should stay while primary is active")
	}

	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})
	waitActive(t, d, "usb0")
	if table.Link("eth0").HasDefault {
		t.Fatal("dead primary ipv6 default should be suppressed on ipv4-only backup")
	}
	st := d.IPv6()
	suppressed := false
	for _, iface := range st.Interfaces {
		if iface.Name == "eth0" && iface.Suppressed && iface.Gateway == "fe80::1" {
			suppressed = true
		}
	}
	if !suppressed {
		t.Fatalf("status missing suppressed primary: %+v", st)
	}

	prober.mu.Lock()
	prober.success["eth0"] = true
	prober.mu.Unlock()
	checker.set("eth0", upLink("192.168.1.10", "192.168.1.1"))
	waitActive(t, d, "eth0")
	got := table.Link("eth0")
	if !got.HasDefault || got.Gateway.String() != "fe80::1" {
		t.Fatalf("primary recovery did not restore ipv6 default: %+v", got)
	}

	d.restoreIPv6()
}

func TestDaemonIPv6StatusDoesNotMutateRoutes(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	d, _, _ := ipv6Daemon(t, table)
	driveIPv6(t, d, 250*time.Millisecond)
	beforeOps := append([]string(nil), table.Ops...)
	beforeEth := table.Link("eth0")
	beforeUSB := table.Link("usb0")

	_ = d.IPv6()
	_ = d.Status()
	d.mu.Lock()
	_ = d.ipv6StatusLocked()
	d.mu.Unlock()

	if len(table.Ops) != len(beforeOps) {
		t.Fatalf("status read mutated ipv6 routes: before=%v after=%v", beforeOps, table.Ops)
	}
	gotEth := table.Link("eth0")
	gotUSB := table.Link("usb0")
	if gotEth.Metric != beforeEth.Metric || gotEth.HasDefault != beforeEth.HasDefault {
		t.Fatalf("eth0 changed after status read: before=%+v after=%+v", beforeEth, gotEth)
	}
	if gotUSB.Metric != beforeUSB.Metric || gotUSB.HasDefault != beforeUSB.HasDefault {
		t.Fatalf("usb0 changed after status read: before=%+v after=%+v", beforeUSB, gotUSB)
	}
}

func TestDaemonIPv6ApplySkippedAfterRestore(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	d, _, _ := ipv6Daemon(t, table)
	driveIPv6(t, d, 200*time.Millisecond)
	d.restoreIPv6()
	afterRestore := append([]string(nil), table.Ops...)
	d.applyIPv6()
	if len(table.Ops) != len(afterRestore) {
		t.Fatalf("ipv6 apply ran after restore: before=%v after=%v", afterRestore, table.Ops)
	}
}

func TestDaemonIPv4OnlyNoop(t *testing.T) {
	route.ResetGateway6Cache()
	table := &ipv6.MemoryTable{Links: map[string]*ipv6.MemoryLink{
		"eth0": {Name: "eth0"},
		"usb0": {Name: "usb0"},
	}}
	d, _, _ := ipv6Daemon(t, table)
	driveIPv6(t, d, 200*time.Millisecond)
	if len(table.Ops) != 0 {
		t.Fatalf("ipv4-only daemon mutated ipv6 routes: %v", table.Ops)
	}
	st := d.IPv6()
	if st.Available {
		t.Fatalf("available should be false: %+v", st)
	}
}

func TestDaemonIPv6ProtectsVPNAndContainers(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	table.Links["tailscale0"] = &ipv6.MemoryLink{Name: "tailscale0", Gateway: net.ParseIP("fe80::9"), HasDefault: true, Metric: 50}
	table.Links["docker0"] = &ipv6.MemoryLink{Name: "docker0", Gateway: net.ParseIP("fe80::7"), HasDefault: true, Metric: 30}
	d, checker, prober := ipv6Daemon(t, table)
	driveIPv6(t, d, 200*time.Millisecond)
	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})
	waitActive(t, d, "usb0")
	if !table.Link("tailscale0").HasDefault || table.Link("tailscale0").Metric != 50 {
		t.Fatalf("vpn ipv6 route changed: %+v", table.Link("tailscale0"))
	}
	if !table.Link("docker0").HasDefault || table.Link("docker0").Metric != 30 {
		t.Fatalf("container ipv6 route changed: %+v", table.Link("docker0"))
	}
}

func TestDaemonIPv6ModeOff(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	d, checker, prober := ipv6Daemon(t, table)
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	driveIPv6(t, d, 200*time.Millisecond)
	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})
	waitActive(t, d, "usb0")
	if table.Link("eth0").Metric != 100 || table.Link("usb0").Metric != 200 {
		t.Fatalf("mode off changed ipv6 metrics eth0=%d usb0=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "protect"}); err == nil {
		t.Fatal("expected invalid ipv6 mode to fail")
	}
}

func TestDaemonUpdateIPv6Persists(t *testing.T) {
	route.ResetGateway6Cache()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := config.RenderStarter(config.DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, config.DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.IPv6.Mode = "auto"
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}, &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}, &route.Memory{})
	isolateVPN(d)
	d.SetIPv6Manager(ipv6.NewWithTable(dualStackMemory()))
	d.cfgPath = path
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions=%o", info.Mode().Perm())
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.IPv6.Mode != "off" {
		t.Fatalf("persisted ipv6.mode=%s", loaded.IPv6.Mode)
	}
}

func TestUpdateIPv6AppliesWhileMonitorOnlyAndDesktop(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	d, checker, prober := ipv6Daemon(t, table)
	checker.set("usb0", probe.LinkStatus{Exists: true, LinkUp: false})
	prober.mu.Lock()
	prober.success["usb0"] = false
	prober.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.probeOnce(ctx, d.primary, 10*time.Millisecond)
	d.probeOnce(ctx, d.backup, 10*time.Millisecond)
	d.evaluate(time.Now())
	d.applyIPv6()
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	if got := d.IPv6().Mode; got != "off" {
		t.Fatalf("monitor-only ipv6 mode change was not applied, mode=%s", got)
	}
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "auto"}); err != nil {
		t.Fatal(err)
	}
	if table.Link("usb0").Metric != 500 {
		t.Fatalf("monitor-only ipv6 auto was not applied, usb metric %d", table.Link("usb0").Metric)
	}

	route.ResetGateway6Cache()
	table = dualStackMemory()
	d, _, _ = ipv6Daemon(t, table)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "desktop-profile"), []byte("desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.SetConfigPath(filepath.Join(dir, "config.yaml"))
	d.applyIPv6()
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	if got := d.IPv6().Mode; got != "off" {
		t.Fatalf("desktop ipv6 mode change was not applied, mode=%s", got)
	}
}
