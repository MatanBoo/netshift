package dnsfailover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvConfFallbackSavesAndRestores(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(path, []byte("nameserver 8.8.8.8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New()
	m.ForTest(dir)
	if err := m.Apply("eth0", []string{"1.1.1.1", "9.9.9.9"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "nameserver 1.1.1.1") || !strings.Contains(string(got), "nameserver 9.9.9.9") {
		t.Fatalf("resolv.conf=%s", got)
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "nameserver 8.8.8.8" {
		t.Fatalf("restore=%s", got)
	}
}
