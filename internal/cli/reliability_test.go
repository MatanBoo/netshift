package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigValidateAcceptsPathArgument(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ok.yaml")
	body := "interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"config", "validate", path}); code != 0 {
		t.Fatalf("valid config exit=%d", code)
	}
	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("unknown_field: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"config", "validate", bad}); code == 0 {
		t.Fatal("invalid config must fail")
	}
}

func TestConfigApplyMissingFileFails(t *testing.T) {
	if code := Run([]string{"config", "apply", "missing-netshift-config.yaml"}); code != 1 {
		t.Fatalf("apply missing file exit=%d", code)
	}
}

func TestSupportBundleWritesArchiveWithoutDaemon(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	body := "interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\nweb:\n  password: secret-pass\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "bundle.tar.gz")
	sock := filepath.Join(dir, "missing.sock")
	if code := Run([]string{"support-bundle", "-o", out, "--config", cfg, "--socket", sock}); code != 0 {
		t.Fatalf("support-bundle exit=%d", code)
	}
	st, err := os.Stat(out)
	if err != nil || st.Size() < 32 {
		t.Fatalf("bundle missing or tiny: %v size=%v", err, st)
	}
}
