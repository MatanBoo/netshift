package rpfilter

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

type memFS struct {
	mu       sync.Mutex
	files    map[string]string
	writes   []string
	readErr  error
	writeErr error
}

func newMemFS(values map[string]string) *memFS {
	files := map[string]string{}
	for k, v := range values {
		files[k] = v
	}
	return &memFS{files: files}
}

func (m *memFS) ReadFile(name string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.readErr != nil {
		return nil, m.readErr
	}
	v, ok := m.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(v), nil
}

func (m *memFS) WriteFile(name string, data []byte, _ os.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writeErr != nil {
		return m.writeErr
	}
	m.files[name] = string(data)
	m.writes = append(m.writes, name+"="+strings.TrimSpace(string(data)))
	return nil
}

func procPath(root, name string) string {
	return filepath.Join(root, name, "rp_filter")
}

func TestEffectiveIsMaxAllIface(t *testing.T) {
	if Effective(1, 0) != 1 {
		t.Fatal("max(1,0) should be 1")
	}
	if Effective(0, 1) != 1 {
		t.Fatal("max(0,1) should be 1")
	}
	if Effective(2, 1) != 2 {
		t.Fatal("max(2,1) should be 2")
	}
	if Effective(0, 2) != 2 {
		t.Fatal("max(0,2) should be 2")
	}
}

func TestApplyLoosensStrictNeverDisables(t *testing.T) {
	root := "/proc/sys/net/ipv4/conf"
	fsys := newMemFS(map[string]string{
		procPath(root, "all"):  "1\n",
		procPath(root, "eth0"): "1\n",
		procPath(root, "usb0"): "0\n",
	})
	mgr := NewWithFS(fsys, root)
	st := mgr.Apply([]string{"eth0", "usb0"})
	if st.All != Loose {
		t.Fatalf("all=%d", st.All)
	}
	if len(st.Interfaces) != 2 {
		t.Fatalf("interfaces=%+v", st.Interfaces)
	}
	if st.Interfaces[0].Value != Loose || st.Interfaces[0].Effective != Loose || !st.Interfaces[0].Adjusted {
		t.Fatalf("eth0=%+v", st.Interfaces[0])
	}
	if st.Interfaces[1].Value != 0 {
		t.Fatalf("usb0 should stay 0, got %+v", st.Interfaces[1])
	}
	if st.Interfaces[1].Effective != Loose {
		t.Fatalf("usb0 effective=%d", st.Interfaces[1].Effective)
	}
	if !st.Healthy {
		t.Fatalf("expected healthy after loosen: %+v", st)
	}
	for _, w := range fsys.writes {
		if strings.HasSuffix(w, "=0") {
			t.Fatalf("wrote disabled rp_filter: %v", fsys.writes)
		}
		if !strings.HasSuffix(w, "=2") {
			t.Fatalf("unexpected write %s", w)
		}
	}
	prev := mgr.Previous()
	if prev["all"] != 1 || prev["eth0"] != 1 {
		t.Fatalf("previous=%v", prev)
	}
}

func TestApplyUsesMaxAllIfaceSemantics(t *testing.T) {
	root := "/proc/sys/net/ipv4/conf"
	fsys := newMemFS(map[string]string{
		procPath(root, "all"):  "0\n",
		procPath(root, "eth0"): "1\n",
		procPath(root, "usb0"): "2\n",
	})
	mgr := NewWithFS(fsys, root)
	before := mgr.Status([]string{"eth0", "usb0"})
	if before.Interfaces[0].Effective != 1 {
		t.Fatalf("eth0 effective before=%d", before.Interfaces[0].Effective)
	}
	if before.Interfaces[1].Effective != 2 {
		t.Fatalf("usb0 effective before=%d", before.Interfaces[1].Effective)
	}
	st := mgr.Apply([]string{"eth0", "usb0"})
	if st.All != 0 {
		t.Fatalf("all should stay 0, got %d", st.All)
	}
	if st.Interfaces[0].Value != Loose || st.Interfaces[0].Effective != Loose {
		t.Fatalf("eth0=%+v", st.Interfaces[0])
	}
	if st.Interfaces[1].Value != Loose {
		t.Fatalf("usb0=%+v", st.Interfaces[1])
	}
	if len(fsys.writes) != 1 || !strings.Contains(fsys.writes[0], "eth0") {
		t.Fatalf("writes=%v", fsys.writes)
	}
}

func TestApplyReadOnlyDegrades(t *testing.T) {
	root := "/proc/sys/net/ipv4/conf"
	fsys := newMemFS(map[string]string{
		procPath(root, "all"):  "1\n",
		procPath(root, "eth0"): "1\n",
	})
	fsys.writeErr = &os.PathError{Op: "write", Path: procPath(root, "all"), Err: syscall.EROFS}
	mgr := NewWithFS(fsys, root)
	st := mgr.Apply([]string{"eth0"})
	if st.LastError == "" {
		t.Fatal("expected last_error on read-only /proc/sys")
	}
	if !strings.Contains(st.LastError, "read-only") && !strings.Contains(st.LastError, "permission") {
		t.Fatalf("last_error=%q", st.LastError)
	}
	if st.Healthy {
		t.Fatal("strict rp_filter should not be healthy when writes fail")
	}
	if !mgr.ShouldLog("readonly") {
		t.Fatal("first degrade should log")
	}
	if mgr.ShouldLog("readonly") {
		t.Fatal("repeat degrade must not spam logs")
	}
}

func TestModeOffDoesNotWrite(t *testing.T) {
	root := "/proc/sys/net/ipv4/conf"
	fsys := newMemFS(map[string]string{
		procPath(root, "all"):  "1\n",
		procPath(root, "eth0"): "1\n",
	})
	mgr := NewWithFS(fsys, root)
	mgr.SetMode(ModeOff)
	st := mgr.Apply([]string{"eth0"})
	if len(fsys.writes) != 0 {
		t.Fatalf("off mode wrote %v", fsys.writes)
	}
	if st.Mode != ModeOff {
		t.Fatalf("mode=%s", st.Mode)
	}
	if st.Healthy {
		t.Fatal("strict filtering should be reported unhealthy even in off mode")
	}
	if st.Interfaces[0].Effective != Strict {
		t.Fatalf("effective=%d", st.Interfaces[0].Effective)
	}
}

func TestPermissionDeniedIsNonFatal(t *testing.T) {
	root := "/proc/sys/net/ipv4/conf"
	fsys := newMemFS(map[string]string{
		procPath(root, "all"):  "1\n",
		procPath(root, "eth0"): "1\n",
	})
	fsys.writeErr = os.ErrPermission
	mgr := NewWithFS(fsys, root)
	st := mgr.Apply([]string{"eth0"})
	if st.LastError == "" {
		t.Fatal("expected permission last_error")
	}
}

func TestUnsafeInterfaceNamesAreSkipped(t *testing.T) {
	root := "/proc/sys/net/ipv4/conf"
	fsys := newMemFS(map[string]string{
		procPath(root, "all"):  "2\n",
		procPath(root, "eth0"): "2\n",
	})
	mgr := NewWithFS(fsys, root)
	st := mgr.Apply([]string{"../all", "eth0", "eth0/../usb0"})
	if len(st.Interfaces) != 1 || st.Interfaces[0].Name != "eth0" {
		t.Fatalf("interfaces=%+v", st.Interfaces)
	}
}

func TestWriteRefusesDisabled(t *testing.T) {
	mgr := NewWithFS(newMemFS(nil), "/proc")
	mgr.mu.Lock()
	err := mgr.writeLocked("eth0", Disabled)
	mgr.mu.Unlock()
	if err == nil {
		t.Fatal("expected refuse to write 0")
	}
}

func TestNormalizeMode(t *testing.T) {
	if NormalizeMode("") != ModeAuto || NormalizeMode("OFF") != ModeOff {
		t.Fatal("normalize")
	}
	if ValidMode("protect") {
		t.Fatal("protect is invalid")
	}
}

func TestReadErrorWrap(t *testing.T) {
	if !isReadOnly(errors.New("Read-only file system")) {
		t.Fatal("expected read-only detection")
	}
}
