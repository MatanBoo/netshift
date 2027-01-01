package daemon

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"os"
	"path/filepath"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/notify"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/rpfilter"
	"github.com/MatanBoo/netshift/internal/tether"
	"github.com/MatanBoo/netshift/internal/vpn"
)

func isolateVPN(d *Daemon) {
	d.SetVPNScanner(vpn.EmptyScanner{})
	d.SetVPNTable(&vpn.MemoryTable{})
	isolateRPFilter(d)
}

func isolateRPFilter(d *Daemon) {
	root := "/mock/rpfilter"
	d.SetRPFilterManager(rpfilter.NewWithFS(&memRPFS{files: map[string]string{
		filepath.Join(root, "all", "rp_filter"):  "2\n",
		filepath.Join(root, "eth0", "rp_filter"): "2\n",
		filepath.Join(root, "usb0", "rp_filter"): "2\n",
	}}, root))
}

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

type countingProber struct {
	fakeProber
	counts sync.Map
}

func (c *countingProber) Probe(ctx context.Context, iface string, src net.IP, target string, timeout time.Duration) probe.TargetResult {
	val, _ := c.counts.LoadOrStore(iface, &atomic.Int64{})
	val.(*atomic.Int64).Add(1)
	return c.fakeProber.Probe(ctx, iface, src, target, timeout)
}

func (c *countingProber) count(iface string) int64 {
	val, ok := c.counts.Load(iface)
	if !ok {
		return 0
	}
	return val.(*atomic.Int64).Load()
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
	cfg.AutoDHCP = false
	cfg.AutoDetectUSB = false
	cfg.EcoStandby = false
	cfg.StateFile = ""
	cfg.Probes.StandbyProbeInterval = config.Duration(200 * time.Millisecond)
	cfg.DNS.Mode = config.DNSModeOff
	cfg.Conntrack.Mode = "off"
	cfg.IPv6.Mode = "off"
	cfg.RPFilter.Mode = "off"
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
	isolateVPN(d)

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

func TestDaemonAutoDHCPToggleAndReadOnlyPersist(t *testing.T) {
	cfg := testConfig()
	cfg.AutoDHCP = true
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, &route.Memory{})
	isolateVPN(d)
	d.SetMaintainer(&dhcp.Maintainer{})

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("auto_dhcp: true\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755); _ = os.Chmod(path, 0o644) })
	d.SetConfigPath(path)

	if err := d.SetAutoDHCP(false); err != nil {
		t.Fatal(err)
	}
	st := d.Status()
	if st.AutoDHCP {
		t.Fatal("expected auto_dhcp false in status")
	}

	if err := d.SetAutoDHCP(true); err != nil {
		t.Fatal(err)
	}
	if !d.Status().AutoDHCP {
		t.Fatal("expected auto_dhcp true in status")
	}
}

func TestDaemonDetectsUSBBackupName(t *testing.T) {
	cfg := testConfig()
	cfg.AutoDHCP = false
	cfg.AutoDetectUSB = true
	cfg.Interfaces.Backup.Name = "usb0"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0":            upLink("192.168.1.10", "192.168.1.1"),
		"enxda0c7573d807": upLink("192.168.42.2", "192.168.42.129"),
	}}
	root := t.TempDir()
	writeSysfsIface(t, root, "eth0", "e1000e", "up")
	writeSysfsIface(t, root, "enxda0c7573d807", "rndis_host", "up")

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, &fakeProber{success: map[string]bool{"eth0": true, "enxda0c7573d807": true}, latency: 15 * time.Millisecond}, &route.Memory{})
	isolateVPN(d)
	d.SetDetector(tether.Detector{SysRoot: root})
	d.SetMaintainer(&dhcp.Maintainer{})
	d.maintainBackup()

	st := d.Status()
	if st.BackupInterface != "enxda0c7573d807" {
		t.Fatalf("backup_interface=%q", st.BackupInterface)
	}
	if st.Interfaces[1].Name != "enxda0c7573d807" {
		t.Fatalf("status backup name=%s", st.Interfaces[1].Name)
	}
}

func TestDaemonRuntimeStateSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	cfg := testConfig()
	cfg.AutoDHCP = true
	cfg.EcoStandby = true
	cfg.StateFile = statePath
	cfg.Notifications.Discord.WebhookURL = "https://discord.com/api/webhooks/keep-me"

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	d := New(cfg, log, checker, &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}, &route.Memory{})
	isolateVPN(d)
	d.SetMaintainer(&dhcp.Maintainer{})

	if err := d.SetAutoDHCP(false); err != nil {
		t.Fatal(err)
	}
	if err := d.SetEcoStandby(false); err != nil {
		t.Fatal(err)
	}
	ifaces := []string{"usb0"}
	interval := 60
	if err := d.UpdateEcoStandby(api.EcoStandbyRequest{Interfaces: &ifaces, IntervalSeconds: &interval}); err != nil {
		t.Fatal(err)
	}
	enabled := true
	discordOn := true
	url := "https://discord.com/api/webhooks/keep-me"
	if _, err := d.UpdateNotifications(notify.Update{
		Enabled: &enabled,
		Discord: &notify.DiscordUpdate{Enabled: &discordOn, WebhookURL: &url},
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state permissions=%o", info.Mode().Perm())
	}

	restartedCfg := testConfig()
	restartedCfg.AutoDHCP = true
	restartedCfg.EcoStandby = true
	restartedCfg.StateFile = statePath
	restarted := New(restartedCfg, log, checker, &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}, &route.Memory{})
	if err := restarted.LoadRuntimeState(); err != nil {
		t.Fatal(err)
	}
	st := restarted.Status()
	if st.AutoDHCP {
		t.Fatal("auto_dhcp should stay off after restart")
	}
	if st.EcoStandby {
		t.Fatal("eco_standby should stay off after restart")
	}
	if len(st.CellularSaver.Interfaces) != 1 || st.CellularSaver.Interfaces[0] != "usb0" {
		t.Fatalf("cellular saver interfaces not restored: %+v", st.CellularSaver)
	}
	if st.CellularSaver.IntervalSeconds != 60 {
		t.Fatalf("cellular saver interval not restored: %+v", st.CellularSaver)
	}
	view := restarted.Notifications()
	if !view.Enabled || !view.Discord.Enabled || !view.Discord.WebhookURLSet {
		t.Fatalf("notifications not restored: %+v", view)
	}
	if restarted.notify.Config().Discord.WebhookURL != url {
		t.Fatal("notification secret was not restored from state.json")
	}
}

func TestEcoStandbySlowProbeAndFastEscalation(t *testing.T) {
	cfg := testConfig()
	cfg.EcoStandby = true
	cfg.Probes.Interval = config.Duration(25 * time.Millisecond)
	cfg.Probes.Timeout = config.Duration(10 * time.Millisecond)
	cfg.Probes.Window = config.Duration(80 * time.Millisecond)
	cfg.Probes.StandbyProbeInterval = config.Duration(180 * time.Millisecond)
	cfg.Failover.MinSamples = 2

	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &countingProber{fakeProber: fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 12 * time.Millisecond}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, &route.Memory{})
	isolateVPN(d)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.startMissingProbeLoops(ctx)

	deadline := time.Now().Add(250 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.evaluate(time.Now())
		time.Sleep(15 * time.Millisecond)
	}
	st := d.Status()
	if !st.EcoStandby {
		t.Fatal("expected eco_standby in status")
	}
	if st.BackupProbeInterval != cfg.Probes.StandbyProbeInterval.String() {
		t.Fatalf("expected slow backup cadence, got %s status=%+v", st.BackupProbeInterval, st)
	}
	primarySlow := prober.count("eth0")
	backupSlow := prober.count("usb0")
	if primarySlow < backupSlow*2 {
		t.Fatalf("backup should be probed less often while primary is healthy: primary=%d backup=%d", primarySlow, backupSlow)
	}
	if len(st.Interfaces) < 2 || st.Interfaces[1].State == "down" || st.Interfaces[1].State == "degraded" {
		t.Fatalf("slow backup probes should not mark backup stale/degraded: %+v", st.Interfaces)
	}

	prober.mu.Lock()
	prober.success["eth0"] = false
	prober.mu.Unlock()
	checker.set("eth0", probe.LinkStatus{Exists: true, LinkUp: false})

	before := prober.count("usb0")
	deadline = time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.evaluate(time.Now())
		if d.Status().BackupProbeInterval == cfg.Probes.Interval.String() && prober.count("usb0") > before {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	st = d.Status()
	if st.BackupProbeInterval != cfg.Probes.Interval.String() {
		t.Fatalf("expected fast backup cadence after primary degradation, got %s", st.BackupProbeInterval)
	}
	if prober.count("usb0") <= before {
		t.Fatal("backup probing should escalate immediately after primary failure")
	}

	if err := d.Switch("backup"); err != nil {
		t.Fatal(err)
	}
	if d.Status().BackupProbeInterval != cfg.Probes.Interval.String() {
		t.Fatal("backup should stay on the fast interval while it is active")
	}

	if err := d.SetEcoStandby(false); err != nil {
		t.Fatal(err)
	}
	if d.Status().BackupProbeInterval != cfg.Probes.Interval.String() {
		t.Fatal("disabling eco standby should restore the fast probe interval")
	}
}

func TestEcoStandbyHighLatencyEscalates(t *testing.T) {
	cfg := testConfig()
	cfg.EcoStandby = true
	cfg.Failover.LatencyThreshold = config.Duration(30 * time.Millisecond)
	cfg.Probes.StandbyProbeInterval = config.Duration(180 * time.Millisecond)
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 12 * time.Millisecond}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, &route.Memory{})
	isolateVPN(d)

	ctx := context.Background()
	for i := 0; i < 4; i++ {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.probeOnce(ctx, d.backup, cfg.Probes.Timeout.Duration())
	}
	if d.Status().BackupProbeInterval != cfg.Probes.StandbyProbeInterval.String() {
		t.Fatalf("expected slow cadence, got %s", d.Status().BackupProbeInterval)
	}

	prober.mu.Lock()
	prober.latency = 80 * time.Millisecond
	prober.mu.Unlock()
	d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
	if d.Status().BackupProbeInterval != cfg.Probes.Interval.String() {
		t.Fatalf("high primary latency should restore fast backup probes, got %s", d.Status().BackupProbeInterval)
	}
}

func TestCellularSaverDefaultsToBackupAndHonorsSelection(t *testing.T) {
	cfg := testConfig()
	cfg.EcoStandby = true
	cfg.Probes.StandbyProbeInterval = config.Duration(180 * time.Millisecond)
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 12 * time.Millisecond}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, prober, &route.Memory{})
	isolateVPN(d)

	ctx := context.Background()
	for i := 0; i < 4; i++ {
		d.probeOnce(ctx, d.primary, cfg.Probes.Timeout.Duration())
		d.probeOnce(ctx, d.backup, cfg.Probes.Timeout.Duration())
	}
	st := d.Status()
	if st.BackupProbeInterval != cfg.Probes.StandbyProbeInterval.String() {
		t.Fatalf("empty interface list should slow the backup, got %s", st.BackupProbeInterval)
	}
	if len(st.CellularSaver.Interfaces) != 1 || st.CellularSaver.Interfaces[0] != "usb0" {
		t.Fatalf("default saver interfaces=%v", st.CellularSaver.Interfaces)
	}

	onlyPrimary := []string{"eth0"}
	if err := d.UpdateEcoStandby(api.EcoStandbyRequest{Interfaces: &onlyPrimary}); err != nil {
		t.Fatal(err)
	}
	st = d.Status()
	if st.BackupProbeInterval != cfg.Probes.Interval.String() {
		t.Fatalf("unselected backup should stay on the fast interval, got %s", st.BackupProbeInterval)
	}
}

func TestHealthWindowCoversFailedProbeCadence(t *testing.T) {
	cfg := testConfig()
	cfg.Probes.Interval = config.Duration(500 * time.Millisecond)
	cfg.Probes.Timeout = config.Duration(400 * time.Millisecond)
	cfg.Probes.Window = config.Duration(2 * time.Second)
	cfg.Failover.MinSamples = 3
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, checker, &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}}, &route.Memory{})
	isolateVPN(d)

	d.mu.Lock()
	got := d.windowDurationLocked(d.primary, time.Now())
	d.mu.Unlock()
	want := (500 + 400) * time.Millisecond * 4
	if got < want {
		t.Fatalf("health window %s is shorter than the failed-probe cadence window %s", got, want)
	}
}

func writeSysfsIface(t *testing.T, root, name, driver, operstate string) {
	t.Helper()
	dir := filepath.Join(root, "class", "net", name, "device")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "class", "net", name, "operstate"), []byte(operstate+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	driverDir := filepath.Join(root, "drivers", driver)
	if err := os.MkdirAll(driverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(driverDir, filepath.Join(dir, "driver")); err != nil {
		t.Fatal(err)
	}
}
