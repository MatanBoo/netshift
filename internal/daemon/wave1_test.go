package daemon

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

type fakeUsage struct {
	vals map[string][2]uint64
}

func (f *fakeUsage) Read(iface string) (uint64, uint64, error) {
	v := f.vals[iface]
	return v[0], v[1], nil
}

func wave1Daemon(t *testing.T) (*Daemon, *fakeChecker, *fakeProber, *fakeUsage) {
	t.Helper()
	cfg := testConfig()
	cfg.StateFile = filepath.Join(t.TempDir(), "state.json")
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 18 * time.Millisecond}
	reader := &fakeUsage{vals: map[string][2]uint64{"eth0": {1000, 200}, "usb0": {400, 80}}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, &route.Memory{})
	d.SetUsageReader(reader)
	isolateVPN(d)
	return d, checker, prober, reader
}

func warm(t *testing.T, d *Daemon, cfgTimeout time.Duration) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 6; i++ {
		d.probeOnce(ctx, d.primary, cfgTimeout)
		d.probeOnce(ctx, d.backup, cfgTimeout)
		d.evaluate(time.Now())
	}
}

func TestUsageCountersAndReset(t *testing.T) {
	d, _, _, reader := wave1Daemon(t)
	d.sampleUsageAndCap()
	reader.vals["usb0"] = [2]uint64{900, 180}
	reader.vals["eth0"] = [2]uint64{1600, 260}
	d.sampleUsageAndCap()
	st := d.Status()
	if st.Interfaces[1].RXBytes != 500 || st.Interfaces[1].TXBytes != 100 {
		t.Fatalf("backup usage=%+v", st.Interfaces[1])
	}
	if err := d.ResetUsage(); err != nil {
		t.Fatal(err)
	}
	st = d.Status()
	if st.Interfaces[1].TotalBytes != 0 {
		t.Fatalf("reset left %+v", st.Interfaces[1])
	}
}

func TestDataCapPauseFailover(t *testing.T) {
	d, checker, prober, reader := wave1Daemon(t)
	d.sampleUsageAndCap()
	reader.vals["usb0"] = [2]uint64{400 + 3*1024*1024, 80}
	enabled := true
	limit := 2.0
	unit := "MB"
	action := "pause_failover"
	if err := d.UpdateDataCap(api.DataCapRequest{Enabled: &enabled, LimitValue: &limit, LimitUnit: &unit, Action: &action}); err != nil {
		t.Fatal(err)
	}
	d.sampleUsageAndCap()
	st := d.Status()
	if !st.DataCap.Reached {
		t.Fatalf("expected cap reached: %+v", st.DataCap)
	}

	cfgTimeout := 10 * time.Millisecond
	warm(t, d, cfgTimeout)
	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})
	warm(t, d, cfgTimeout)
	if d.Status().Active != "eth0" {
		t.Fatalf("pause_failover should keep traffic on primary, got %s", d.Status().Active)
	}

	if err := d.Switch("backup"); err != nil {
		t.Fatal(err)
	}
	if d.Status().Active != "usb0" {
		t.Fatal("manual override should still reach backup")
	}
	if !d.Status().DataCap.Override {
		t.Fatal("manual switch onto a capped backup must record the override")
	}
	restarted, _, _, _ := wave1Daemon(t)
	restarted.cfg.StateFile = d.cfg.StateFile
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	if !restarted.Status().DataCap.Override {
		t.Fatal("data-cap override must survive a daemon restart")
	}
}

func TestFailoverTestRevertsToPrimary(t *testing.T) {
	d, _, _, _ := wave1Daemon(t)
	warm(t, d, 10*time.Millisecond)
	if err := d.TestFailover(time.Second); err != nil {
		t.Fatal(err)
	}
	if d.Status().Active != "usb0" {
		t.Fatalf("test should move to backup, got %s", d.Status().Active)
	}
	if err := d.TestFailover(time.Second); err == nil {
		t.Fatal("concurrent test should be refused")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d.Status().Active == "eth0" && !d.Status().FailoverTest.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	st := d.Status()
	if st.Active != "eth0" || st.FailoverTest.Running {
		t.Fatalf("expected automatic return to primary, status=%+v", st)
	}
	raw, _ := json.Marshal(d.History(10))
	if !strings.Contains(string(raw), "failover test") {
		t.Fatalf("history missing test event: %s", raw)
	}
}

func TestFailoverTestRefusesDownBackup(t *testing.T) {
	d, checker, prober, _ := wave1Daemon(t)
	prober.mu.Lock()
	prober.success["usb0"] = false
	prober.mu.Unlock()
	checker.set("usb0", probe.LinkStatus{Exists: true, LinkUp: false})
	warm(t, d, 10*time.Millisecond)
	if err := d.TestFailover(time.Second); err == nil {
		t.Fatal("expected refusal when backup is down")
	}
}

func TestLiveThresholdsAndPasswordHash(t *testing.T) {
	d, _, _, _ := wave1Daemon(t)
	loss := 12.5
	lat := 90.0
	interval := "20ms"
	cool := "10s"
	recover := "20s"
	if err := d.UpdateThresholds(api.ThresholdsRequest{
		PacketLossThreshold: &loss,
		LatencyThresholdMs:  &lat,
		ProbeInterval:       &interval,
		Cooldown:            &cool,
		RecoveryWindow:      &recover,
	}); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if st.Thresholds.PacketLossThreshold != 12.5 || st.Thresholds.LatencyThresholdMs != 90 {
		t.Fatalf("thresholds=%+v", st.Thresholds)
	}

	if err := d.UpdateAuth(api.AuthUpdateRequest{Action: "enable", Password: "short"}); err == nil {
		t.Fatal("short password should fail")
	}
	if err := d.UpdateAuth(api.AuthUpdateRequest{Action: "enable", Password: "correct-horse"}); err != nil {
		t.Fatal(err)
	}
	if !d.AuthRequired() || !d.CheckPassword("correct-horse") {
		t.Fatal("password protection should be on")
	}
	data, err := os.ReadFile(d.cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "correct-horse") {
		t.Fatal("plaintext password was persisted")
	}
	if !strings.Contains(string(data), "$2a$") && !strings.Contains(string(data), "$2b$") {
		t.Fatalf("expected bcrypt hash in state: %s", data)
	}

	restarted := New(testConfigWithState(d.cfg.StateFile), slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	if !restarted.AuthRequired() || !restarted.CheckPassword("correct-horse") {
		t.Fatal("hashed password should survive restart")
	}
	if restarted.Status().Thresholds.PacketLossThreshold != 12.5 {
		t.Fatalf("thresholds not restored: %+v", restarted.Status().Thresholds)
	}

	if err := restarted.SetAuthPassword("recovered-pass"); err != nil {
		t.Fatal(err)
	}
	if !restarted.AuthRequired() || !restarted.CheckPassword("recovered-pass") {
		t.Fatal("local password set should enable protection")
	}
	if err := restarted.DisableAuth(); err != nil {
		t.Fatal(err)
	}
	if restarted.AuthRequired() {
		t.Fatal("local disable should turn password protection off")
	}
}

func testConfigWithState(path string) config.Config {
	cfg := testConfig()
	cfg.StateFile = path
	return cfg
}

func TestMetricsEndpointShape(t *testing.T) {
	d, _, _, _ := wave1Daemon(t)
	warm(t, d, 10*time.Millisecond)
	got, err := d.Metrics("24h")
	if err != nil {
		t.Fatal(err)
	}
	if got.Range != "24h" || len(got.Interfaces) == 0 {
		t.Fatalf("metrics=%+v", got)
	}
	if _, err := d.Metrics("1h"); err == nil {
		t.Fatal("expected invalid range")
	}
}
