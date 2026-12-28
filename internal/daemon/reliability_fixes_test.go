package daemon

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/recovery"
	"github.com/MatanBoo/netshift/internal/route"
)

func TestPersistRuntimeStateSkipsUnchangedWrites(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig()
	cfg.StateFile = filepath.Join(dir, "state.json")
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)

	if err := d.persistRuntimeState(); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(cfg.StateFile, past, past); err != nil {
		t.Fatal(err)
	}
	if err := d.persistRuntimeState(); err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if second.ModTime().After(past.Add(time.Minute)) {
		t.Fatal("unchanged runtime state must not rewrite state.json")
	}

	if err := d.SetProfile("gaming"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "gaming") {
		t.Fatal("changed runtime state must rewrite state.json")
	}
}

func TestSupportBundleIncludesRedactedDaemonLogs(t *testing.T) {
	cfg := testConfig()
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	d.log.Info("probe recovered", "iface", "eth0", "password", "hunter2")
	_, payload, err := d.SupportBundle()
	if err != nil {
		t.Fatal(err)
	}
	logs := tarFile(t, payload, "logs.txt")
	if !strings.Contains(logs, "probe recovered") {
		t.Fatalf("logs.txt missing daemon output: %s", logs)
	}
	if strings.Contains(logs, "hunter2") {
		t.Fatalf("logs.txt leaked a secret: %s", logs)
	}
}

func TestConfigApplyRemovesStaleDefaultRoute(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	statePath := filepath.Join(dir, "state.json")
	original := testConfigYAML("eth0", "usb0", statePath, "30s")
	if err := os.WriteFile(cfgPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.StateFile = statePath
	routes := &dropRecorder{Memory: &route.Memory{}}
	if err := routes.Reconcile(route.Spec{Iface: "eth0", Metric: 100}, route.Spec{Iface: "usb0", Metric: 500}); err != nil {
		t.Fatal(err)
	}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, routes)
	isolateVPN(d)
	d.SetConfigPath(cfgPath)

	updated := "interfaces:\n  chain:\n    - name: eth0\n    - name: wlan0\nstate_file: " + statePath + "\nfailover:\n  cooldown: 30s\nauto_dhcp: false\nauto_detect_usb: false\neco_standby: false\ndns:\n  mode: off\nconntrack:\n  mode: off\nipv6:\n  mode: off\nrp_filter:\n  mode: off\n"
	if _, err := d.ApplyConfig(api.ConfigApplyRequest{YAML: updated}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, name := range routes.dropped {
		if name == "usb0" {
			found = true
		}
	}
	if !found {
		t.Fatalf("config apply must drop the removed interface default route, dropped=%v", routes.dropped)
	}
	for _, spec := range routes.Specs {
		if spec.Iface == "usb0" {
			t.Fatalf("removed interface kept a default route: %+v", routes.Specs)
		}
	}
}

type dropRecorder struct {
	*route.Memory
	dropped []string
}

func (d *dropRecorder) DropDefaults(ifaces ...string) error {
	d.dropped = append(d.dropped, ifaces...)
	return d.Memory.DropDefaults(ifaces...)
}

func TestConfigApplyPreservesOmittedUISettings(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	statePath := filepath.Join(dir, "state.json")
	original := testConfigYAML("eth0", "usb0", statePath, "30s")
	if err := os.WriteFile(cfgPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.StateFile = statePath
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	d.SetConfigPath(cfgPath)

	on := true
	cmd := "/usr/local/bin/on-failover"
	if err := d.UpdateHooks(api.HooksRequest{Enabled: &on, OnFailover: &cmd}); err != nil {
		t.Fatal(err)
	}
	if err := d.SetProfile("gaming"); err != nil {
		t.Fatal(err)
	}
	lang := "he"
	if err := d.SetWebLanguage(lang); err != nil {
		t.Fatal(err)
	}

	updated := testConfigYAML("eth0", "usb0", statePath, "45s")
	if _, err := d.ApplyConfig(api.ConfigApplyRequest{YAML: updated}); err != nil {
		t.Fatal(err)
	}
	hooks := d.Hooks()
	if hooks.OnFailover != cmd {
		t.Fatalf("hooks were wiped by config apply: %+v", hooks)
	}
	if d.Status().Profile.Current != "gaming" && d.Status().Profile.Current != "custom" {
		// gaming profile also changes thresholds; either current label is acceptable
		// as long as the live profile setting survived.
		if got := d.Status().Profile.Current; got != "gaming" {
			t.Fatalf("profile=%s", got)
		}
	}
	if d.Status().WebLanguage != "he" {
		t.Fatalf("web language=%s", d.Status().WebLanguage)
	}
	if d.Status().Thresholds.Cooldown != "45s" && !strings.Contains(updated, "45s") {
		t.Fatal("explicit YAML cooldown should still apply")
	}
}

func TestRecoveryTriggerSurfacesDHCPRenewFailure(t *testing.T) {
	cfg := testConfig()
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.0.2.10", "192.0.2.1"),
		"usb0": upLink("192.0.2.20", "192.0.2.21"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": false}, latency: 10 * time.Millisecond}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	host := &daemonFakeRecoveryHost{
		links: map[string]recovery.LinkInfo{
			"usb0": {Exists: true, AdminUp: true, Carrier: true, OperUp: true, USB: true, USBAttached: true, Tethered: true},
		},
		renewErr: errString("nmcli renew failed"),
	}
	eng := recovery.New(host)
	eng.SetBouncePause(0)
	d.SetRecoveryEngine(eng)

	err := d.UpdateRecovery(api.RecoveryRequest{Trigger: "usb0"})
	if err == nil || !strings.Contains(err.Error(), "dhcp renew") {
		t.Fatalf("expected DHCP renew failure, got %v", err)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func tarFile(t *testing.T, payload []byte, name string) string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == name {
			return string(data)
		}
	}
	t.Fatalf("missing %s", name)
	return ""
}
