package dnsfailover

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvSymlinkBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "managed-resolv.conf")
	if err := os.WriteFile(target, []byte("nameserver 9.9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "resolv.conf")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	m := New()
	m.ForTest(dir)
	if err := m.Apply("eth0", []string{"1.1.1.1"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.Readlink(link)
	if err == nil {
		t.Fatalf("apply should replace the symlink, still linked to %s", got)
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	got, err = os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if got != target {
		t.Fatalf("restored symlink=%s", got)
	}
}
