package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultsValidate(t *testing.T) {
	cfg := Defaults()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if !cfg.AutoDHCP {
		t.Fatal("auto_dhcp should default to true")
	}
	if !cfg.AutoDetectUSB {
		t.Fatal("auto_detect_usb should default to true")
	}
	if !cfg.EcoStandby {
		t.Fatal("eco_standby should default to true")
	}
	if cfg.CellularSaver.Enabled == nil || !*cfg.CellularSaver.Enabled {
		t.Fatal("cellular_saver.enabled should default to true")
	}
	if cfg.CellularSaver.IntervalSeconds != 30 {
		t.Fatalf("cellular_saver.interval_seconds=%d", cfg.CellularSaver.IntervalSeconds)
	}
	if cfg.Probes.StandbyProbeInterval.Duration() != 30*time.Second {
		t.Fatalf("standby_probe_interval=%s", cfg.Probes.StandbyProbeInterval)
	}
	if cfg.StateFile != DefaultStatePath {
		t.Fatalf("state_file=%s", cfg.StateFile)
	}
	if cfg.LoadBalance.Mode != "off" || cfg.LoadBalance.AllowMetered || cfg.LoadBalance.OverflowMbps != 40 {
		t.Fatalf("load_balance defaults=%+v", cfg.LoadBalance)
	}
	if cfg.VPN.Mode != "auto" {
		t.Fatalf("vpn.mode=%s", cfg.VPN.Mode)
	}
	if cfg.DNS.Mode != DNSModeAuto {
		t.Fatalf("dns.mode=%s", cfg.DNS.Mode)
	}
	if cfg.Conntrack.Mode != "auto" {
		t.Fatalf("conntrack.mode=%s", cfg.Conntrack.Mode)
	}
	if cfg.IPv6.Mode != "auto" {
		t.Fatalf("ipv6.mode=%s", cfg.IPv6.Mode)
	}
	if cfg.RPFilter.Mode != "auto" {
		t.Fatalf("rp_filter.mode=%s", cfg.RPFilter.Mode)
	}
	if !cfg.RecoveryEnabled() {
		t.Fatal("recovery.enabled should default to true")
	}
	if cfg.Recovery.After.Duration() != 30*time.Second || cfg.Recovery.Cooldown.Duration() != 120*time.Second {
		t.Fatalf("recovery timings after=%s cooldown=%s", cfg.Recovery.After, cfg.Recovery.Cooldown)
	}
	if cfg.Recovery.Scope != "usb" || cfg.Recovery.MaxAttempts != 5 {
		t.Fatalf("recovery scope=%s max=%d", cfg.Recovery.Scope, cfg.Recovery.MaxAttempts)
	}
	if len(cfg.DNS.FallbackServers) != 3 || cfg.DNS.FallbackServers[0] != "1.1.1.1" {
		t.Fatalf("dns.fallback_servers=%v", cfg.DNS.FallbackServers)
	}
}

func TestLoadAndRejectUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "enp1s0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Interfaces.Primary.Name != "enp1s0" || cfg.Interfaces.Backup.Name != "usb0" {
		t.Fatalf("unexpected interfaces: %+v", cfg.Interfaces)
	}
	if !cfg.Web.Enabled || cfg.Web.Listen != DefaultWebListen {
		t.Fatalf("unexpected web defaults: %+v", cfg.Web)
	}
	if !cfg.AutoDHCP || !cfg.AutoDetectUSB {
		t.Fatalf("expected auto dhcp defaults, got auto_dhcp=%v auto_detect_usb=%v", cfg.AutoDHCP, cfg.AutoDetectUSB)
	}
	if !cfg.EcoStandby || cfg.CellularSaver.IntervalSeconds != 30 {
		t.Fatalf("expected cellular saver defaults, got eco_standby=%v saver=%+v", cfg.EcoStandby, cfg.CellularSaver)
	}

	bad := path + ".bad"
	if err := os.WriteFile(bad, []byte(content+"\nunknown_field: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cfg := Defaults()
	cfg.Interfaces.Backup.Name = cfg.Interfaces.Primary.Name
	cfg.Probes.Targets = []string{"not-an-ip"}
	cfg.Probes.Methods = []string{"ftp"}
	cfg.Routing.ActiveMetric = 600
	cfg.API.TCPListen = "0.0.0.0:9473"
	cfg.Failover.PacketLossThreshold = 0
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation error")
	}
	msg := err.Error()
	for _, want := range []string{"must be different", "must be an IP address", "invalid", "active_metric", "loopback", "packet_loss_threshold"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q missing %q", msg, want)
		}
	}
}

func TestDurationRejectsBareNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
interfaces:
  primary: {name: eth0}
  backup: {name: usb0}
probes:
  interval: 2
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected duration parse error")
	}
}

func TestValidateWebListenAndAuth(t *testing.T) {
	cfg := Defaults()
	cfg.Web.Enabled = true
	cfg.Web.Listen = "0.0.0.0:8080"
	cfg.Web.Password = "homelab"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Web.AuthRequired() {
		t.Fatal("expected auth required")
	}

	cfg.Web.Listen = "not-a-listen"
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "web.listen") {
		t.Fatalf("expected web.listen error, got %v", err)
	}

	cfg = Defaults()
	cfg.Web.Enabled = true
	cfg.Web.Listen = ""
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "web.listen is required") {
		t.Fatalf("expected missing listen error, got %v", err)
	}

	cfg = Defaults()
	cfg.Web.Enabled = false
	cfg.Web.Listen = ""
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationsDefaultsAndLoad(t *testing.T) {
	cfg := Defaults()
	if cfg.Notifications.MasterEnabled() {
		t.Fatal("notifications should default to muted")
	}
	if !cfg.Notifications.Events.Failover || !cfg.Notifications.Events.LinkDown {
		t.Fatalf("expected default event triggers: %+v", cfg.Notifications.Events)
	}
	if cfg.Notifications.Ntfy.ServerURL != DefaultNtfyServer {
		t.Fatalf("ntfy default=%s", cfg.Notifications.Ntfy.ServerURL)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"})
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Notifications.MasterEnabled() {
		t.Fatal("starter config should keep notifications muted")
	}

	auto := `
interfaces:
  primary: {name: eth0}
  backup: {name: usb0}
notifications:
  discord:
    enabled: true
    webhook_url: https://discord.example/hook
`
	if err := os.WriteFile(path, []byte(auto), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Notifications.MasterEnabled() {
		t.Fatal("omitted master switch should turn on when a channel is enabled")
	}

	muted := auto + "  enabled: false\n"
	if err := os.WriteFile(path, []byte(muted), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Notifications.MasterEnabled() {
		t.Fatal("explicit enabled:false should mute even if a channel is enabled")
	}
	if !loaded.Notifications.Discord.Enabled || loaded.Notifications.Discord.WebhookURL == "" {
		t.Fatal("mute must keep saved channel settings")
	}
}

func TestSaveNotificationsPreservesOtherKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"})
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	n := Defaults().Notifications
	n.Enabled = BoolPtr(true)
	n.Discord.Enabled = true
	n.Discord.WebhookURL = "https://discord.example/hook"
	if err := SaveNotifications(path, n); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Interfaces.Primary.Name != "eth0" {
		t.Fatal("persist rewrote unrelated config")
	}
	if !loaded.AutoDHCP {
		t.Fatal("saving notifications should keep auto_dhcp")
	}
	if !loaded.Notifications.MasterEnabled() || loaded.Notifications.Discord.WebhookURL != "https://discord.example/hook" {
		t.Fatalf("notifications not saved: %+v", loaded.Notifications)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o007 != 0 {
		t.Fatalf("saved config must not be world-readable: %o", info.Mode().Perm())
	}
}

func TestLoadAutoDHCPFalseAndBackupAuto(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
interfaces:
  primary: {name: eth0}
  backup: {name: auto}
auto_dhcp: false
auto_detect_usb: false
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoDHCP || cfg.AutoDetectUSB {
		t.Fatalf("expected disabled flags, got %+v", cfg)
	}
	if !cfg.BackupIsAuto() {
		t.Fatal("backup name auto should enable discovery")
	}
	if !cfg.USBDetectEnabled() {
		t.Fatal("backup=auto should still detect USB even if auto_detect_usb is false")
	}
}

func TestValidateAllowsPrimaryAuto(t *testing.T) {
	cfg := Defaults()
	cfg.Interfaces.Primary.Name = "auto"
	cfg.Interfaces.Backup.Name = "auto"
	cfg.NormalizeInterfaces()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("primary auto should be valid for laptops: %v", err)
	}
	if !cfg.PrimaryIsAuto() || !cfg.BackupIsAuto() {
		t.Fatalf("expected auto roles, got primary=%s backup=%s", cfg.Interfaces.Primary.Name, cfg.Interfaces.Backup.Name)
	}
}

func TestUpdateAutoDHCPPreservesOtherFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"})
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAutoDHCP(path, false); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoDHCP {
		t.Fatal("expected auto_dhcp false after persist")
	}
	if cfg.Interfaces.Primary.Name != "eth0" {
		t.Fatalf("persist clobbered config: %+v", cfg.Interfaces)
	}
	if cfg.Notifications.MasterEnabled() {
		t.Fatal("updating auto_dhcp should keep notifications muted by default")
	}
}

func TestUpdateAutoDHCPAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"})
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAutoDHCP(path, false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions=%o", info.Mode().Perm())
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".netshift-config-*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("leftover temporary config files: %v", matches)
	}
}

func TestUpdateAutoDHCPReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write a mode 0444 file")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("auto_dhcp: true\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755); _ = os.Chmod(path, 0o644) })
	if err := UpdateAutoDHCP(path, false); err == nil {
		t.Fatal("expected write error on read-only config")
	}
}

func TestLoadLegacyEcoStandbyFalse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	content = strings.Replace(content, "eco_standby: true", "eco_standby: false", 1)
	content = strings.Replace(content, "cellular_saver:\n  enabled: true\n", "cellular_saver:\n", 1)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EcoStandby {
		t.Fatal("legacy eco_standby: false should stay off when cellular_saver.enabled is omitted")
	}
}

func TestLegacyPrimaryBackupStillLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
interfaces:
  primary:
    name: enp1s0
    gateway: 192.168.1.1
  backup:
    name: usb0
    gateway: 192.168.42.129
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Interfaces.Primary.Name != "enp1s0" || cfg.Interfaces.Backup.Name != "usb0" {
		t.Fatalf("legacy names lost: %+v", cfg.Interfaces)
	}
	chain := cfg.ChainNames()
	if len(chain) != 2 || chain[0] != "enp1s0" || chain[1] != "usb0" {
		t.Fatalf("chain=%v", chain)
	}
}

func TestLoadThreeWANChain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
interfaces:
  primary:
    name: eth0
  backup:
    name: usb0
  chain:
    - name: eth0
      dns: [1.1.1.1]
    - name: wlan0
    - name: usb0
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	chain := cfg.ChainNames()
	if len(chain) != 3 || chain[1] != "wlan0" {
		t.Fatalf("chain=%v", chain)
	}
	if cfg.Interfaces.Primary.Name != "eth0" || cfg.Interfaces.Backup.Name != "usb0" {
		t.Fatalf("primary/backup not aligned: %+v", cfg.Interfaces)
	}
}

func TestNewNotificationChannelsValidate(t *testing.T) {
	cfg := Defaults()
	cfg.Notifications.Slack.Enabled = true
	if err := cfg.Validate(); err == nil {
		t.Fatal("enabled Slack without webhook_url should fail")
	}
	cfg = Defaults()
	cfg.Notifications.Email.Enabled = true
	cfg.Notifications.Email.Host = "smtp.example.com"
	cfg.Notifications.Email.From = "netshift@example.com"
	cfg.Notifications.Email.To = "ops@example.com"
	cfg.Notifications.Email.Port = 587
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.Notifications.Pushover.Priority = "9"
	if err := cfg.Validate(); err == nil {
		t.Fatal("invalid Pushover priority should fail")
	}
	cfg = Defaults()
	cfg.Notifications.Gotify.Enabled = true
	cfg.Notifications.Gotify.ServerURL = "https://gotify.example"
	cfg.Notifications.Gotify.AppToken = "token"
	bad := 11
	cfg.Notifications.Gotify.Priority = &bad
	if err := cfg.Validate(); err == nil {
		t.Fatal("invalid Gotify priority should fail")
	}
	cfg = Defaults()
	cfg.Notifications.Teams.WebhookURL = "not-a-url"
	if err := cfg.Validate(); err == nil {
		t.Fatal("invalid Teams webhook should fail")
	}
}

func TestWebLanguageConfigAndState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := "interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nweb:\n  enabled: true\n  listen: 127.0.0.1:8080\n  language: he\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Web.Language != "he" {
		t.Fatalf("language=%q", cfg.Web.Language)
	}

	if err := os.WriteFile(path, []byte(strings.Replace(body, "language: he", "language: auto", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Web.Language != "" {
		t.Fatalf("auto language=%q", cfg.Web.Language)
	}

	if err := os.WriteFile(path, []byte(strings.Replace(body, "language: he", "language: klingon", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid web.language error")
	}

	cfg = Defaults()
	cfg.Web.Language = "ar"
	st := RuntimeStateFromConfig(cfg)
	overlaid := ApplyState(Defaults(), st)
	if overlaid.Web.Language != "ar" {
		t.Fatalf("overlay language=%q", overlaid.Web.Language)
	}
}

func TestTrustUSBTetherConfigAndState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := "interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nweb:\n  enabled: true\n  listen: 127.0.0.1:8080\n  trust_usb_tether: true\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Web.TrustUSBTether {
		t.Fatal("expected trust_usb_tether true")
	}
	cfg = Defaults()
	if cfg.Web.TrustUSBTether {
		t.Fatal("trust_usb_tether must default off")
	}
	cfg.Web.TrustUSBTether = true
	st := RuntimeStateFromConfig(cfg)
	overlaid := ApplyState(Defaults(), st)
	if !overlaid.Web.TrustUSBTether {
		t.Fatal("overlay should restore trust_usb_tether")
	}
}

func TestWriteStarterRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := WriteStarter(path, DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteStarter(path, DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"}); err == nil {
		t.Fatal("expected overwrite refusal")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("starter config permissions=%o", info.Mode().Perm())
	}
}

func TestLoadVPNModeFromConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	content = strings.Replace(content, "vpn:\n  mode: auto", "vpn:\n  mode: protect", 1)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VPN.Mode != "protect" {
		t.Fatalf("vpn.mode=%s", cfg.VPN.Mode)
	}
}

func TestLoadDNSDefaultsAndLegacyEnabled(t *testing.T) {
	dir := t.TempDir()

	omitted := filepath.Join(dir, "omitted.yaml")
	if err := os.WriteFile(omitted, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(omitted)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.Mode != DNSModeAuto {
		t.Fatalf("omitted dns.mode=%s", cfg.DNS.Mode)
	}

	legacy := filepath.Join(dir, "legacy.yaml")
	if err := os.WriteFile(legacy, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\ndns:\n  enabled: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.Mode != DNSModeOff {
		t.Fatalf("legacy dns.enabled=false mapped to %s", cfg.DNS.Mode)
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\ndns:\n  mode: auto\n  fallback_servers: [not-an-ip]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected invalid fallback server to fail")
	}
}

func TestUpdateDNSPreservesPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateDNS(path, DNSConfig{Mode: DNSModeOff, FallbackServers: []string{"9.9.9.9"}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions=%o", info.Mode().Perm())
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.Mode != DNSModeOff || len(cfg.DNS.FallbackServers) != 1 || cfg.DNS.FallbackServers[0] != "9.9.9.9" {
		t.Fatalf("dns=%+v", cfg.DNS)
	}
}

func TestLoadConntrackDefaultsAndOmitted(t *testing.T) {
	dir := t.TempDir()
	omitted := filepath.Join(dir, "omitted.yaml")
	if err := os.WriteFile(omitted, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(omitted)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Conntrack.Mode != "auto" {
		t.Fatalf("omitted conntrack.mode=%s", cfg.Conntrack.Mode)
	}

	off := filepath.Join(dir, "off.yaml")
	if err := os.WriteFile(off, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nconntrack:\n  mode: off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(off)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Conntrack.Mode != "off" {
		t.Fatalf("conntrack.mode=%s", cfg.Conntrack.Mode)
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nconntrack:\n  mode: protect\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected invalid conntrack.mode to fail")
	}

	virt := filepath.Join(dir, "virt.yaml")
	if err := os.WriteFile(virt, []byte("interfaces:\n  primary:\n    name: docker0\n  backup:\n    name: usb0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(virt); err == nil {
		t.Fatal("expected docker0 WAN to be rejected")
	}
}

func TestUpdateConntrackPreservesPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateConntrack(path, ConntrackConfig{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions=%o", info.Mode().Perm())
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Conntrack.Mode != "off" {
		t.Fatalf("conntrack=%+v", cfg.Conntrack)
	}
}

func TestLoadIPv6DefaultsAndOmitted(t *testing.T) {
	dir := t.TempDir()
	omitted := filepath.Join(dir, "omitted.yaml")
	if err := os.WriteFile(omitted, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(omitted)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IPv6.Mode != "auto" {
		t.Fatalf("omitted ipv6.mode=%s", cfg.IPv6.Mode)
	}

	off := filepath.Join(dir, "off.yaml")
	if err := os.WriteFile(off, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nipv6:\n  mode: off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(off)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IPv6.Mode != "off" {
		t.Fatalf("ipv6.mode=%s", cfg.IPv6.Mode)
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nipv6:\n  mode: protect\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected invalid ipv6.mode to fail")
	}
}

func TestUpdateIPv6PreservesPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateIPv6(path, IPv6Config{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions=%o", info.Mode().Perm())
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IPv6.Mode != "off" {
		t.Fatalf("ipv6=%+v", cfg.IPv6)
	}
}

func TestLoadRPFilterDefaultsAndOmitted(t *testing.T) {
	dir := t.TempDir()
	omitted := filepath.Join(dir, "omitted.yaml")
	if err := os.WriteFile(omitted, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(omitted)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RPFilter.Mode != "auto" {
		t.Fatalf("omitted rp_filter.mode=%s", cfg.RPFilter.Mode)
	}

	off := filepath.Join(dir, "off.yaml")
	if err := os.WriteFile(off, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nrp_filter:\n  mode: off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(off)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RPFilter.Mode != "off" {
		t.Fatalf("rp_filter.mode=%s", cfg.RPFilter.Mode)
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nrp_filter:\n  mode: protect\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected invalid rp_filter.mode to fail")
	}
}

func TestUpdateRPFilterPreservesPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := RenderStarter(DetectedLink{Name: "eth0", Gateway: "192.168.1.1"}, DetectedLink{Name: "usb0", Gateway: "192.168.42.129"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateRPFilter(path, RPFilterConfig{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions=%o", info.Mode().Perm())
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RPFilter.Mode != "off" {
		t.Fatalf("rp_filter=%+v", cfg.RPFilter)
	}
}

func TestLoadRecoveryDefaultsAndOmitted(t *testing.T) {
	dir := t.TempDir()
	omitted := filepath.Join(dir, "omitted.yaml")
	if err := os.WriteFile(omitted, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(omitted)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.RecoveryEnabled() {
		t.Fatal("omitted recovery.enabled should default to true")
	}

	off := filepath.Join(dir, "off.yaml")
	if err := os.WriteFile(off, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nrecovery:\n  enabled: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(off)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RecoveryEnabled() {
		t.Fatal("explicit recovery.enabled=false should stay off")
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nrecovery:\n  scope: wifi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Fatal("expected invalid recovery.scope to fail")
	}
}
