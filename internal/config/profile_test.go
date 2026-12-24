package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuiltinProfilesMatchSpec(t *testing.T) {
	balanced, ok := LookupProfile(ProfileBalanced)
	if !ok {
		t.Fatal("missing balanced")
	}
	if balanced.LatencyThreshold != 150*time.Millisecond || balanced.PacketLossThreshold != 20 ||
		balanced.ProbeInterval != 2*time.Second || balanced.Cooldown != 30*time.Second ||
		balanced.RecoveryWindow != 60*time.Second {
		t.Fatalf("balanced=%+v", balanced)
	}
	gaming, _ := LookupProfile(ProfileGaming)
	if gaming.ProbeInterval != time.Second || gaming.LatencyThreshold != 80*time.Millisecond ||
		gaming.PacketLossThreshold != 2 || gaming.Cooldown != 8*time.Second || gaming.RecoveryWindow != 45*time.Second {
		t.Fatalf("gaming=%+v", gaming)
	}
	server, _ := LookupProfile(ProfileServer)
	if server.ProbeInterval != 2*time.Second || server.LatencyThreshold != 150*time.Millisecond ||
		server.PacketLossThreshold != 5 || server.Cooldown != 25*time.Second || server.RecoveryWindow != 60*time.Second {
		t.Fatalf("server=%+v", server)
	}
}

func TestDetectProfileAndCustom(t *testing.T) {
	cfg := Defaults()
	if cfg.DetectProfile() != ProfileBalanced {
		t.Fatalf("defaults profile=%s", cfg.DetectProfile())
	}
	cfg.Failover.LatencyThreshold = Duration(90 * time.Millisecond)
	if cfg.DetectProfile() != ProfileCustom {
		t.Fatalf("custom profile=%s", cfg.DetectProfile())
	}
	if !cfg.ApplyProfile(ProfileGaming) {
		t.Fatal("apply gaming")
	}
	if cfg.DetectProfile() != ProfileGaming || cfg.Profile != ProfileGaming {
		t.Fatalf("gaming detect=%s profile=%s", cfg.DetectProfile(), cfg.Profile)
	}
	if cfg.EcoStandby != true || cfg.CellularSaver.IntervalSeconds != 30 {
		t.Fatal("applying a profile must leave Cellular Saver unchanged")
	}
}

func TestLoadOmittingProfileKeepsLegacyThresholds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
interfaces:
  primary:
    name: eth0
  backup:
    name: usb0
failover:
  latency_threshold: 90ms
  packet_loss_threshold: 12
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Failover.LatencyThreshold.Duration() != 90*time.Millisecond {
		t.Fatalf("legacy latency overwritten: %s", cfg.Failover.LatencyThreshold)
	}
	if cfg.Profile != ProfileCustom {
		t.Fatalf("profile=%s", cfg.Profile)
	}
	if cfg.NetworkManager != NetworkManagerAuto {
		t.Fatalf("network_manager=%s", cfg.NetworkManager)
	}
}

func TestLoadNamedProfileAndNetworkManager(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
interfaces:
  primary:
    name: eth0
  backup:
    name: usb0
profile: gaming
network_manager: enabled
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Profile != ProfileGaming || cfg.Probes.Interval.Duration() != time.Second {
		t.Fatalf("gaming not applied: profile=%s interval=%s", cfg.Profile, cfg.Probes.Interval)
	}
	if cfg.NetworkManager != NetworkManagerEnabled {
		t.Fatalf("mode=%s", cfg.NetworkManager)
	}
}

func TestLoadRejectsBadProfileAndNMMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	base := `
interfaces:
  primary:
    name: eth0
  backup:
    name: usb0
`
	if err := os.WriteFile(path, []byte(base+"profile: turbo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected bad profile error")
	}
	if err := os.WriteFile(path, []byte(base+"network_manager: maybe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected bad network_manager error")
	}
}

func TestStatePersistsProfileAndNetworkManager(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	cfg := Defaults()
	cfg.ApplyProfile(ProfileServer)
	cfg.NetworkManager = NetworkManagerDisabled
	st := RuntimeStateFromConfig(cfg)
	th := ThresholdsFromConfig(cfg)
	st.Thresholds = &th
	if err := SaveState(path, st); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	overlaid := ApplyState(Defaults(), loaded)
	if overlaid.Profile != ProfileServer {
		t.Fatalf("profile=%s", overlaid.Profile)
	}
	if overlaid.NetworkManager != NetworkManagerDisabled {
		t.Fatalf("mode=%s", overlaid.NetworkManager)
	}
	if overlaid.Failover.PacketLossThreshold != 5 {
		t.Fatalf("loss=%v", overlaid.Failover.PacketLossThreshold)
	}
}

func TestApplyStateKeepsCustomThresholdsOverBuiltinProfile(t *testing.T) {
	profile := ProfileGaming
	st := RuntimeState{
		Profile: &profile,
		Thresholds: &ThresholdsState{
			LatencyThresholdMs:  90,
			PacketLossThreshold: 7,
			ProbeInterval:       "1s",
			Cooldown:            "8s",
			RecoveryWindow:      "45s",
		},
	}
	overlaid := ApplyState(Defaults(), st)
	if overlaid.Failover.PacketLossThreshold != 7 || overlaid.Failover.LatencyThreshold.Duration() != 90*time.Millisecond {
		t.Fatalf("custom thresholds lost: %+v profile=%s", overlaid.Failover, overlaid.Profile)
	}
	if overlaid.Profile != ProfileCustom {
		t.Fatalf("profile=%s", overlaid.Profile)
	}
}
