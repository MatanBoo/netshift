package netmgr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// resolvManaged reports whether resolv.conf is owned by NetworkManager or
// systemd-resolved. A missing file is treated as unmanaged.
func resolvManaged(path string) bool {
	if path == "" {
		path = "/etc/resolv.conf"
	}
	target, err := os.Readlink(path)
	if err == nil {
		lower := strings.ToLower(target)
		return strings.Contains(lower, "networkmanager") ||
			strings.Contains(lower, "systemd/resolve") ||
			strings.Contains(lower, "resolvconf")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := strings.ToLower(string(data))
	return strings.Contains(text, "networkmanager") || strings.Contains(text, "systemd-resolved")
}

func TestDetectFromRuntimeDir(t *testing.T) {
	dir := t.TempDir()
	nm := filepath.Join(dir, "NetworkManager")
	if err := os.Mkdir(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	d := Detector{
		Paths:    []string{nm},
		ProcRoot: filepath.Join(dir, "proc"),
	}
	if !d.Detect() {
		t.Fatal("expected detection from runtime dir")
	}
}

func TestDetectFromLivePID(t *testing.T) {
	dir := t.TempDir()
	proc := filepath.Join(dir, "proc")
	if err := os.Mkdir(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(proc, "4242"), 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(dir, "NetworkManager.pid")
	if err := os.WriteFile(pidFile, []byte("4242\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Detector{Paths: []string{pidFile}, ProcRoot: proc}
	if !d.Detect() {
		t.Fatal("expected detection from live pid")
	}
}

func TestDetectFromProcComm(t *testing.T) {
	dir := t.TempDir()
	proc := filepath.Join(dir, "proc")
	pidDir := filepath.Join(proc, "99")
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pidDir, "comm"), []byte("NetworkManager\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := Detector{Paths: []string{filepath.Join(dir, "missing")}, ProcRoot: proc}
	if !d.Detect() {
		t.Fatal("expected detection from /proc comm")
	}
}

func TestDetectMissing(t *testing.T) {
	dir := t.TempDir()
	d := Detector{Paths: []string{filepath.Join(dir, "nope")}, ProcRoot: filepath.Join(dir, "proc")}
	if d.Detect() {
		t.Fatal("expected no detection")
	}
}

func TestHarmonyActive(t *testing.T) {
	if !HarmonyActive("auto", true) || HarmonyActive("auto", false) {
		t.Fatal("auto should follow detection")
	}
	if !HarmonyActive("enabled", false) {
		t.Fatal("enabled should force harmony")
	}
	if HarmonyActive("disabled", true) {
		t.Fatal("disabled should turn harmony off")
	}
}

func TestResolvManagedSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "nm-resolv.conf")
	if err := os.WriteFile(target, []byte("nameserver 1.1.1.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "resolv.conf")
	if err := os.Symlink("/run/NetworkManager/resolv.conf", link); err != nil {
		t.Fatal(err)
	}
	if !resolvManaged(link) {
		t.Fatal("expected NetworkManager resolv.conf symlink")
	}
}
