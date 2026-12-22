package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsValidate(t *testing.T) {
	cfg := Defaults()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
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

func TestWriteStarterRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := WriteStarter(path, DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteStarter(path, DetectedLink{Name: "eth0"}, DetectedLink{Name: "usb0"}); err == nil {
		t.Fatal("expected overwrite refusal")
	}
}
