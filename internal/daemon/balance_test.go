package daemon

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/health"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func addHealthy(d *Daemon, now time.Time) {
	for i := 0; i < 6; i++ {
		ts := now.Add(time.Duration(i) * time.Second)
		d.primary.window.Add(health.Sample{Time: ts, Success: true, Latency: 18 * time.Millisecond})
		d.backup.window.Add(health.Sample{Time: ts, Success: true, Latency: 22 * time.Millisecond})
	}
}

type seqReader struct {
	n int
}

func (s *seqReader) Read(iface string) (uint64, uint64, error) {
	s.n++
	base := uint64(s.n) * 20_000_000
	if iface == "usb0" {
		return base / 10, base / 20, nil
	}
	return base, base / 2, nil
}

func TestLoadBalanceOffKeepsClassicMetrics(t *testing.T) {
	d, mem := harmonyDaemon(t)
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	d.mu.Unlock()
	if err := d.applyRoutesAll("eth0", failoverSnapshot("eth0", "usb0")); err != nil {
		t.Fatal(err)
	}
	if len(mem.Multipath) != 0 {
		t.Fatalf("off mode must not install multipath: %+v", mem.Multipath)
	}
	if mem.Active.Iface != "eth0" || mem.Active.Metric != 100 {
		t.Fatalf("active=%+v", mem.Active)
	}
}

func TestLoadBalanceOnSplitsAndFallsBack(t *testing.T) {
	d, mem := harmonyDaemon(t)
	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, now)
	d.mu.Unlock()

	d.evaluate(now.Add(6 * time.Second))
	st := d.Status()
	if st.LoadBalance.Mode != "on" {
		t.Fatalf("mode=%s", st.LoadBalance.Mode)
	}
	if !st.LoadBalance.Splitting || len(mem.Multipath) < 2 {
		t.Fatalf("expected ECMP split status=%+v hops=%+v excluded=%+v", st.LoadBalance, mem.Multipath, st.LoadBalance.Excluded)
	}

	d.mu.Lock()
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: false}
	d.mu.Unlock()
	d.evaluate(now.Add(8 * time.Second))
	if len(mem.Multipath) != 0 {
		t.Fatalf("degraded backup should drop multipath: %+v", mem.Multipath)
	}
	if mem.Active.Iface != "eth0" {
		t.Fatalf("fallback active=%+v specs=%+v", mem.Active, mem.Specs)
	}
	// The backup has no carrier, so it must not receive a standby route.
	for _, spec := range mem.Specs {
		if spec.Iface == "usb0" {
			t.Fatalf("down backup kept a default route: %+v", mem.Specs)
		}
	}
	if mem.Active.Metric != 100 {
		t.Fatalf("primary metric=%d", mem.Active.Metric)
	}
}

func TestLoadBalanceExcludesCellularSaverUntilAllowed(t *testing.T) {
	d, _ := harmonyDaemon(t)
	mode := "on"
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now.Add(6 * time.Second) })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, now)
	d.mu.Unlock()
	st := d.Status()
	found := false
	for _, ex := range st.LoadBalance.Excluded {
		if ex.Name == "usb0" && (ex.Reason == "cellular_saver" || ex.Reason == "metered") {
			found = true
		}
	}
	if !found {
		t.Fatalf("usb0 should be excluded by default: %+v", st.LoadBalance)
	}
	if st.LoadBalance.Splitting {
		t.Fatal("cellular saver backup must not join the pool by default")
	}

	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	st = d.Status()
	if !st.LoadBalance.AllowMetered {
		t.Fatal("allow_metered should persist in status")
	}
}

func TestLoadBalancePersistsAcrossRestart(t *testing.T) {
	d, routes := harmonyDaemon(t)
	mode := "auto"
	mbps := 55.0
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, OverflowMbps: &mbps}); err != nil {
		t.Fatal(err)
	}
	restarted := New(testConfigWithState(d.cfg.StateFile), d.log, &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, routes)
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	st := restarted.Status()
	if st.LoadBalance.Mode != "auto" || st.LoadBalance.OverflowMbps != 55 {
		t.Fatalf("persist=%+v", st.LoadBalance)
	}
}

func TestLoadBalanceAutoOverflowUsesThroughput(t *testing.T) {
	d, mem := harmonyDaemon(t)
	d.SetUsageReader(&seqReader{})
	mode := "auto"
	allow := true
	cool := 5
	mbps := 10.0
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow, OverflowMbps: &mbps, CooldownSec: &cool}); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	addHealthy(d, start)
	d.mu.Unlock()

	d.SetClock(func() time.Time { return start })
	d.evaluate(start)
	d.SetClock(func() time.Time { return start.Add(2 * time.Second) })
	d.evaluate(start.Add(2 * time.Second))
	d.SetClock(func() time.Time { return start.Add(8 * time.Second) })
	d.evaluate(start.Add(8 * time.Second))
	if !d.Status().LoadBalance.Splitting || len(mem.Multipath) < 2 {
		t.Fatalf("auto overflow should split: %+v hops=%+v", d.Status().LoadBalance, mem.Multipath)
	}
}

func failoverSnapshot(primary, backup string) []failover.Snapshot {
	return []failover.Snapshot{
		{Name: primary, LinkUp: true, HasIP: true, HasGateway: true, Gateway: "192.168.1.1", Connectivity: true, LastSuccess: true, Samples: 6},
		{Name: backup, LinkUp: true, HasIP: true, HasGateway: true, Gateway: "192.168.42.1", Connectivity: true, LastSuccess: true, Samples: 6},
	}
}

type routeTableChecker struct {
	mu      sync.Mutex
	links   map[string]probe.LinkStatus
	indexes map[string]int
	routes  []route.DefaultRouteView
}

func (c *routeTableChecker) Inspect(iface, configuredGateway string) (probe.LinkStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.links[iface]
	st.Name = iface
	if gw := parseIP(configuredGateway); gw != nil {
		st.Gateway = gw
		st.HasGW = true
		return st, nil
	}
	if gw := route.GatewayForLink(c.routes, c.indexes[iface]); gw != nil {
		st.Gateway = gw
		st.HasGW = true
		return st, nil
	}
	st.Gateway = nil
	st.HasGW = false
	return st, nil
}

func (c *routeTableChecker) setRoutes(routes []route.DefaultRouteView) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.routes = append([]route.DefaultRouteView(nil), routes...)
}

func multipathBalanceDaemon(t *testing.T) (*Daemon, *route.Memory, *routeTableChecker) {
	t.Helper()
	cfg := config.Defaults()
	cfg.Conntrack.Mode = "off"
	cfg.IPv6.Mode = "off"
	cfg.Interfaces.Primary.Name = "wlxe848b8938a9b"
	cfg.Interfaces.Backup.Name = "usb0"
	cfg.Interfaces.Chain = nil
	cfg.NormalizeInterfaces()
	cfg.StateFile = t.TempDir() + "/state.json"
	cfg.History.Path = t.TempDir() + "/history.jsonl"
	cfg.Web.Enabled = false
	cfg.API.Socket = ""
	cfg.EcoStandby = true
	route.ResetGatewayCache()
	checker := &routeTableChecker{
		links: map[string]probe.LinkStatus{
			"wlxe848b8938a9b": {Exists: true, LinkUp: true, HasIP: true, Address: parseIP("192.168.1.20")},
			"usb0":            {Exists: true, LinkUp: true, HasIP: true, Address: parseIP("192.168.231.20")},
		},
		indexes: map[string]int{"wlxe848b8938a9b": 4, "usb0": 7},
		routes: []route.DefaultRouteView{
			{LinkIndex: 4, Gateway: parseIP("192.168.1.1")},
			{LinkIndex: 7, Gateway: parseIP("192.168.231.175")},
		},
	}
	mem := &route.Memory{}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, &fakeProber{success: map[string]bool{"wlxe848b8938a9b": true, "usb0": true}, latency: 18 * time.Millisecond}, mem)
	d.SetNMDetect(func() bool { return false })
	isolateVPN(d)
	return d, mem, checker
}

func TestBalanceOnKeepsMultipathGatewaysAndSplitting(t *testing.T) {
	d, mem, checker := multipathBalanceDaemon(t)
	now := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	ctx := context.Background()

	d.probeOnce(ctx, d.primary, time.Second)
	d.probeOnce(ctx, d.backup, time.Second)
	d.mu.Lock()
	addHealthy(d, now)
	d.mu.Unlock()

	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	d.evaluate(now.Add(6 * time.Second))
	if !d.Status().LoadBalance.Splitting || len(mem.Multipath) < 2 {
		t.Fatalf("expected split before kernel rewrite: %+v hops=%+v", d.Status().LoadBalance, mem.Multipath)
	}

	// Simulate the live kernel view after ECMP install: one multipath default,
	// primary unicast default removed, backup standby unicast may remain.
	checker.setRoutes([]route.DefaultRouteView{
		{Multipath: []route.PathHop{
			{LinkIndex: 4, Gateway: parseIP("192.168.1.1")},
			{LinkIndex: 7, Gateway: parseIP("192.168.231.175")},
		}},
		{LinkIndex: 7, Gateway: parseIP("192.168.231.175")},
	})
	d.probeOnce(ctx, d.primary, time.Second)
	d.probeOnce(ctx, d.backup, time.Second)
	d.evaluate(now.Add(8 * time.Second))

	st := d.Status()
	if st.LastSwitch != nil && st.LastSwitch.Reason == "wlxe848b8938a9b missing default gateway" {
		t.Fatalf("multipath default was treated as a missing gateway: %+v", st.LastSwitch)
	}
	for _, iface := range st.Interfaces {
		if iface.Name != "wlxe848b8938a9b" && iface.Name != "usb0" {
			continue
		}
		if !iface.HasGateway || iface.State == "down" {
			t.Fatalf("%s falsely marked down after ECMP: %+v", iface.Name, iface)
		}
	}
	if !st.LoadBalance.Splitting {
		t.Fatalf("splitting dropped after multipath inspect: %+v excluded=%+v", st.LoadBalance, st.LoadBalance.Excluded)
	}
	for _, ex := range st.LoadBalance.Excluded {
		if ex.Name == "wlxe848b8938a9b" {
			t.Fatalf("primary excluded after ECMP: %+v", st.LoadBalance.Excluded)
		}
	}

	off := "off"
	deny := false
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &off, AllowMetered: &deny}); err != nil {
		t.Fatal(err)
	}
	d.evaluate(now.Add(10 * time.Second))
	if len(mem.Multipath) != 0 {
		t.Fatalf("balance off should clear multipath: %+v", mem.Multipath)
	}
	assertRestoredDefaults(t, mem, "wlxe848b8938a9b", "192.168.1.1", 100, "usb0", "192.168.231.175", 500)
}

func TestBalanceOffRestoresDefaultsAfterMultipathOnlyTable(t *testing.T) {
	d, mem, checker := multipathBalanceDaemon(t)
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	ctx := context.Background()
	d.probeOnce(ctx, d.primary, time.Second)
	d.probeOnce(ctx, d.backup, time.Second)
	d.mu.Lock()
	addHealthy(d, now)
	d.mu.Unlock()

	mode := "on"
	allow := true
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &mode, AllowMetered: &allow}); err != nil {
		t.Fatal(err)
	}
	d.evaluate(now.Add(6 * time.Second))

	checker.setRoutes([]route.DefaultRouteView{{
		Multipath: []route.PathHop{
			{LinkIndex: 4, Gateway: parseIP("192.168.1.1")},
			{LinkIndex: 7, Gateway: parseIP("192.168.231.175")},
		},
	}})
	d.probeOnce(ctx, d.primary, time.Second)
	d.probeOnce(ctx, d.backup, time.Second)

	off := "off"
	if err := d.UpdateLoadBalance(api.LoadBalanceRequest{Mode: &off}); err != nil {
		t.Fatal(err)
	}
	d.evaluate(now.Add(8 * time.Second))
	assertRestoredDefaults(t, mem, "wlxe848b8938a9b", "192.168.1.1", 100, "usb0", "192.168.231.175", 500)
}

func TestInspectHasGatewayFromMultipathOnlyDefault(t *testing.T) {
	_, _, checker := multipathBalanceDaemon(t)
	checker.setRoutes([]route.DefaultRouteView{{
		Multipath: []route.PathHop{
			{LinkIndex: 4, Gateway: parseIP("192.168.1.1")},
			{LinkIndex: 7, Gateway: parseIP("192.168.231.175")},
		},
	}})
	wifi, err := checker.Inspect("wlxe848b8938a9b", "")
	if err != nil {
		t.Fatal(err)
	}
	if !wifi.HasGW || wifi.Gateway == nil || wifi.Gateway.String() != "192.168.1.1" {
		t.Fatalf("wifi inspect=%+v", wifi)
	}
	usb, err := checker.Inspect("usb0", "")
	if err != nil {
		t.Fatal(err)
	}
	if !usb.HasGW || usb.Gateway == nil || usb.Gateway.String() != "192.168.231.175" {
		t.Fatalf("usb inspect=%+v", usb)
	}
}

func assertRestoredDefaults(t *testing.T, mem *route.Memory, primary, primaryGW string, primaryMetric int, backup, backupGW string, backupMetric int) {
	t.Helper()
	got := map[string]route.Spec{}
	for _, spec := range mem.Specs {
		got[spec.Iface] = spec
	}
	p, ok := got[primary]
	if !ok || p.Metric != primaryMetric || p.Gateway == nil || p.Gateway.String() != primaryGW {
		t.Fatalf("primary default not restored: %+v specs=%+v", p, mem.Specs)
	}
	b, ok := got[backup]
	if !ok || b.Metric != backupMetric || b.Gateway == nil || b.Gateway.String() != backupGW {
		t.Fatalf("backup default not restored: %+v specs=%+v", b, mem.Specs)
	}
}

var _ = route.Plan{}
