package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/ipv6"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func TestRouteCommitDueHonorsDirtyAndAudit(t *testing.T) {
	d, _ := harmonyDaemon(t)
	now := time.Date(2027, 1, 1, 4, 0, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	if !d.routeCommitDue(now, false) {
		t.Fatal("first evaluate must commit routes")
	}
	d.mu.Lock()
	d.routesDirty = false
	d.lastRouteCommit = now
	d.lastRouteKey = d.routeStateKeyLocked(now)
	d.mu.Unlock()
	if d.routeCommitDue(now.Add(time.Second), false) {
		t.Fatal("unchanged cached state must wait for the 30s audit")
	}
	if !d.routeCommitDue(now.Add(time.Second), true) {
		t.Fatal("a failover decision must commit immediately")
	}
	d.markRoutesDirty()
	if !d.routeCommitDue(now.Add(2*time.Second), false) {
		t.Fatal("a dirty route state must commit immediately")
	}
	d.mu.Lock()
	d.routesDirty = false
	d.lastRouteKey = d.routeStateKeyLocked(now)
	d.mu.Unlock()
	if !d.routeCommitDue(now.Add(routeAuditEvery), false) {
		t.Fatal("the 30s safety-net audit must commit")
	}
}

func TestEvaluateSkipsUnchangedRouteCommit(t *testing.T) {
	d, mem := harmonyDaemon(t)
	now := time.Date(2027, 1, 1, 4, 10, 0, 0, time.UTC)
	d.SetClock(func() time.Time { return now })
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1"), Address: parseIP("192.168.1.10")}
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1"), Address: parseIP("192.168.42.2")}
	addHealthy(d, now)
	d.mu.Unlock()
	d.evaluate(now.Add(6 * time.Second))
	first := d.lastRouteCommit
	if first.IsZero() {
		t.Fatal("first evaluate must commit")
	}
	before := mem.Active.Iface
	d.evaluate(now.Add(7 * time.Second))
	if !d.lastRouteCommit.Equal(first) {
		t.Fatal("unchanged evaluate must skip commitRoutes")
	}
	if mem.Active.Iface != before {
		t.Fatalf("skipped commit changed active route: %+v", mem.Active)
	}
}

func TestDesktopSingleLinkSkipsIPv6Mutation(t *testing.T) {
	route.ResetGateway6Cache()
	table := dualStackMemory()
	d, checker, prober := ipv6Daemon(t, table)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "desktop-profile"), []byte("desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.SetConfigPath(filepath.Join(dir, "config.yaml"))
	d.applyDesktopProfile()
	checker.set("usb0", probe.LinkStatus{Exists: true, LinkUp: false})
	prober.mu.Lock()
	prober.success["usb0"] = false
	prober.mu.Unlock()
	d.mu.Lock()
	d.primary.link = upLink("192.168.1.10", "192.168.1.1")
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: false}
	d.mu.Unlock()
	beforeEth := table.Link("eth0").Metric
	beforeUSB := table.Link("usb0").Metric
	d.applyIPv6()
	if table.Link("eth0").Metric != beforeEth || table.Link("usb0").Metric != beforeUSB {
		t.Fatalf("single-link desktop must not rewrite IPv6 metrics eth=%d usb=%d", table.Link("eth0").Metric, table.Link("usb0").Metric)
	}
	if err := d.UpdateIPv6(api.IPv6Request{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	if got := d.IPv6().Mode; got != "off" {
		t.Fatalf("desktop ipv6 mode status=%s", got)
	}
	if table.Link("eth0").Metric != beforeEth || table.Link("usb0").Metric != beforeUSB {
		t.Fatal("desktop ipv6 mode change must not rewrite routes on a single-link laptop")
	}
}

func TestMonitorOnlyIntervals(t *testing.T) {
	d, _ := harmonyDaemon(t)
	d.mu.Lock()
	d.primary.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.1.1")}
	d.backup.link = probe.LinkStatus{}
	d.dataCap.enabled = false
	d.mu.Unlock()
	if got := d.currentEvalInterval(); got != monitorEvalEvery {
		t.Fatalf("single-link eval interval=%s", got)
	}
	if got := d.currentUsageInterval(); got != idleUsageEvery {
		t.Fatalf("idle usage interval=%s", got)
	}
	d.mu.Lock()
	d.dataCap.enabled = true
	d.backup.link = probe.LinkStatus{Exists: true, LinkUp: true, HasIP: true, HasGW: true, Gateway: parseIP("192.168.42.1")}
	d.mu.Unlock()
	if got := d.currentEvalInterval(); got != defaultEvalEvery {
		t.Fatalf("two-link eval interval=%s", got)
	}
	if got := d.currentUsageInterval(); got != activeUsageEvery {
		t.Fatalf("capped usage interval=%s", got)
	}
}

func TestIPv6ApplySkipsWhenNoGlobalAddress(t *testing.T) {
	if route.HasGlobalIPv6() {
		t.Skip("host has a global IPv6 address")
	}
	mgr := ipv6.New()
	if err := mgr.Apply(ipv6.ApplyRequest{Mode: ipv6.ModeAuto, Active: "eth0", WANs: []ipv6.WANMetric{{Name: "eth0", Metric: 100}}}); err != nil {
		t.Fatal(err)
	}
}
