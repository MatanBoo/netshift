package daemon

import (
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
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

var _ = route.Plan{}
