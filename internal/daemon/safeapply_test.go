package daemon

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
)

func TestSafeApplyConfirmAndAutoRollback(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	statePath := filepath.Join(dir, "state.json")
	original := testConfigYAML("eth0", "usb0", statePath, "30s")
	if err := os.WriteFile(cfgPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.StateFile = statePath
	cfg.History.Path = filepath.Join(dir, "history.jsonl")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	d.SetConfigPath(cfgPath)

	updated := testConfigYAML("eth0", "usb0", statePath, "45s")
	st, err := d.ApplyConfig(api.ConfigApplyRequest{YAML: updated, Confirm: true, Timeout: "5s"})
	if err != nil {
		t.Fatal(err)
	}
	if !st.Pending || st.RemainingSeconds <= 0 {
		t.Fatalf("expected pending window, got %+v", st)
	}
	got, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(got), "45s") {
		t.Fatalf("applied config not written: %s", got)
	}
	if _, err := d.ConfirmConfig(); err != nil {
		t.Fatal(err)
	}
	if d.ConfigApplyStatus().Pending {
		t.Fatal("confirm should clear the rollback window")
	}

	st, err = d.ApplyConfig(api.ConfigApplyRequest{YAML: original, Confirm: true, Timeout: "5s"})
	if err != nil {
		t.Fatal(err)
	}
	if !st.Pending {
		t.Fatal("expected second pending apply")
	}
	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		if !d.ConfigApplyStatus().Pending {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if d.ConfigApplyStatus().Pending {
		t.Fatal("unconfirmed apply should auto-rollback")
	}
	got, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(got), "45s") {
		t.Fatalf("auto-rollback should restore previous config, got %s", got)
	}
	found := false
	for _, ev := range d.hist.Recent(20) {
		if ev.Mode == "auto-rollback" {
			found = true
		}
	}
	if !found {
		t.Fatal("auto-rollback should be recorded in history")
	}
}

func TestSafeApplyManualRollbackAndPendingPersist(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	statePath := filepath.Join(dir, "state.json")
	original := testConfigYAML("eth0", "usb0", statePath, "30s")
	if err := os.WriteFile(cfgPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.StateFile = statePath
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d)
	d.SetConfigPath(cfgPath)

	updated := testConfigYAML("eth0", "usb0", statePath, "12s")
	if _, err := d.ApplyConfig(api.ConfigApplyRequest{YAML: updated, Confirm: true, Timeout: "30s"}); err != nil {
		t.Fatal(err)
	}
	pendingPath := filepath.Join(dir, "pending-apply.json")
	if _, err := os.Stat(pendingPath); err != nil {
		t.Fatalf("pending apply must persist: %v", err)
	}

	d2 := New(cfg, log, &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, &route.Memory{})
	isolateVPN(d2)
	d2.SetConfigPath(cfgPath)
	d2.resumePendingApply()
	if !d2.ConfigApplyStatus().Pending {
		t.Fatal("restarted daemon must resume a pending rollback window")
	}
	if _, err := d2.RollbackConfig(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(got), "30s") {
		t.Fatalf("manual rollback should restore original config, got %s", got)
	}
}

func TestApplyConfigRollbackDoesNotWriteEmptyYAML(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	statePath := filepath.Join(dir, "state.json")
	cfg := testConfig()
	cfg.StateFile = statePath
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	routes := &route.Memory{Err: io.ErrUnexpectedEOF}
	d := New(cfg, log, &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}, &fakeProber{success: map[string]bool{}}, routes)
	isolateVPN(d)
	d.SetConfigPath(cfgPath)

	updated := testConfigYAML("eth0", "usb0", statePath, "45s")
	if _, err := d.ApplyConfig(api.ConfigApplyRequest{YAML: updated}); err == nil {
		t.Fatal("expected apply to fail when route reload fails")
	}
	got, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	if len(strings.TrimSpace(string(got))) == 0 {
		t.Fatal("failed apply must not roll config.yaml back to empty bytes")
	}
}

func TestDefaultRouteGuardAfterFailedApply(t *testing.T) {
	routes := &route.Memory{}
	cfg := testConfig()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := New(cfg, log, &fakeChecker{links: map[string]probe.LinkStatus{}}, &fakeProber{success: map[string]bool{}}, routes)
	isolateVPN(d)
	spec := route.Spec{Iface: "eth0", Metric: 100}
	if err := routes.Reconcile(spec); err != nil {
		t.Fatal(err)
	}
	routes.Live = nil
	routes.Specs = nil
	routes.Active = route.Spec{}
	d.mu.Lock()
	d.primary.lastGW = parseIP("192.168.1.1")
	d.mu.Unlock()
	d.ensureDefaultRoute("route-change-failure")
	if !routes.HasDefault() {
		t.Fatal("fail-safe must restore a default route when a configured WAN still has a gateway")
	}
}

func testConfigYAML(primary, backup, statePath, cooldown string) string {
	return "interfaces:\n  primary:\n    name: " + primary + "\n  backup:\n    name: " + backup + "\nstate_file: " + statePath + "\nfailover:\n  cooldown: " + cooldown + "\nauto_dhcp: false\nauto_detect_usb: false\neco_standby: false\ndns:\n  mode: off\nconntrack:\n  mode: off\nipv6:\n  mode: off\nrp_filter:\n  mode: off\n"
}
