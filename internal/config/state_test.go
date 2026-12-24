package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveLoadAndOverlayState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state.json")

	cfg := Defaults()
	cfg.AutoDHCP = false
	cfg.EcoStandby = false
	cfg.CellularSaver.Enabled = BoolPtr(false)
	cfg.CellularSaver.Interfaces = []string{"usb0"}
	cfg.CellularSaver.IntervalSeconds = 60
	cfg.Probes.StandbyProbeInterval = Duration(60 * time.Second)
	cfg.Notifications.Enabled = BoolPtr(true)
	cfg.Notifications.Discord.Enabled = true
	cfg.Notifications.Discord.WebhookURL = "https://discord.com/api/webhooks/secret-token"
	cfg.Notifications.Telegram.BotToken = "123:abc"
	cfg.Notifications.Ntfy.Token = "ntfy-secret"
	cfg.Notifications.Webhook.URL = "https://example.invalid/hook"
	cfg.Notifications.Webhook.Headers = map[string]string{"Authorization": "Bearer super-secret"}

	if err := SaveState(path, RuntimeStateFromConfig(cfg)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state permissions=%o", info.Mode().Perm())
	}

	loaded, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	base := Defaults()
	base.AutoDHCP = true
	base.EcoStandby = true
	overlaid := ApplyState(base, loaded)
	if overlaid.AutoDHCP {
		t.Fatal("auto_dhcp overlay failed")
	}
	if overlaid.EcoStandby {
		t.Fatal("eco_standby overlay failed")
	}
	if len(overlaid.CellularSaver.Interfaces) != 1 || overlaid.CellularSaver.Interfaces[0] != "usb0" {
		t.Fatalf("interfaces overlay failed: %v", overlaid.CellularSaver.Interfaces)
	}
	if overlaid.CellularSaver.IntervalSeconds != 60 || overlaid.EcoInterval() != 60*time.Second {
		t.Fatalf("interval overlay failed: %+v", overlaid.CellularSaver)
	}
	if !overlaid.Notifications.MasterEnabled() {
		t.Fatal("notifications overlay failed")
	}
	if overlaid.Notifications.Discord.WebhookURL != "https://discord.com/api/webhooks/secret-token" {
		t.Fatalf("discord secret lost: %q", overlaid.Notifications.Discord.WebhookURL)
	}
	if overlaid.Notifications.Telegram.BotToken != "123:abc" {
		t.Fatal("telegram secret lost")
	}
	if overlaid.Notifications.Ntfy.Token != "ntfy-secret" {
		t.Fatal("ntfy secret lost")
	}
	if overlaid.Notifications.Webhook.Headers["Authorization"] != "Bearer super-secret" {
		t.Fatal("webhook header secret lost")
	}
}

func TestLoadStateMissingFileAndDir(t *testing.T) {
	st, err := LoadState(filepath.Join(t.TempDir(), "missing", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if st.AutoDHCP != nil || st.EcoStandby != nil || st.Notifications != nil {
		t.Fatalf("expected empty overlay, got %+v", st)
	}

	cfg := Defaults()
	cfg.StateFile = filepath.Join(t.TempDir(), "no-such-dir", "state.json")
	got, err := OverlayStateFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !got.AutoDHCP || !got.EcoStandby {
		t.Fatal("missing state file should keep config.yaml values")
	}
}

func TestSaveStateEmptyPath(t *testing.T) {
	if err := SaveState("", RuntimeState{}); err == nil {
		t.Fatal("expected error for empty path")
	}
}

func TestPartialStateOverlay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte(`{"auto_dhcp":false}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := ApplyState(Defaults(), st)
	if cfg.AutoDHCP {
		t.Fatal("expected auto_dhcp false")
	}
	if !cfg.EcoStandby {
		t.Fatal("omitted eco_standby should keep default")
	}
}
