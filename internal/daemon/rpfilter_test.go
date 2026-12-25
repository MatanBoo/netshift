package daemon

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/rpfilter"
)

type memRPFS struct {
	files map[string]string
}

func (m *memRPFS) ReadFile(name string) ([]byte, error) {
	v, ok := m.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(v), nil
}

func (m *memRPFS) WriteFile(name string, data []byte, _ os.FileMode) error {
	m.files[name] = string(data)
	return nil
}

func TestDaemonRPFilterAutoLoosensStrict(t *testing.T) {
	root := t.TempDir()
	writeRP := func(name, value string) {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rp_filter"), []byte(value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeRP("all", "1")
	writeRP("eth0", "1")
	writeRP("usb0", "1")

	cfg := testConfig()
	cfg.RPFilter.Mode = "auto"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	d.SetRPFilterManager(rpfilter.NewWithFS(&memRPFS{files: map[string]string{
		filepath.Join(root, "all", "rp_filter"):  "1\n",
		filepath.Join(root, "eth0", "rp_filter"): "1\n",
		filepath.Join(root, "usb0", "rp_filter"): "1\n",
	}}, root))
	d.applyRPFilter()
	st := d.RPFilter()
	if st.All != 2 {
		t.Fatalf("all=%d status=%+v", st.All, st)
	}
	for _, iface := range st.Interfaces {
		if iface.Value != 2 || iface.Effective != 2 {
			t.Fatalf("iface=%+v", iface)
		}
		if iface.Value == 0 {
			t.Fatal("must never disable rp_filter")
		}
	}
	if err := d.UpdateRPFilter(api.RPFilterRequest{Mode: "protect"}); err == nil {
		t.Fatal("expected invalid mode to fail")
	}
}

func TestDaemonRPFilterModeOffLeavesStrict(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig()
	cfg.RPFilter.Mode = "off"
	checker := &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}
	prober := &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), checker, prober, &route.Memory{})
	isolateVPN(d)
	fsys := &memRPFS{files: map[string]string{
		filepath.Join(root, "all", "rp_filter"):  "1\n",
		filepath.Join(root, "eth0", "rp_filter"): "1\n",
		filepath.Join(root, "usb0", "rp_filter"): "1\n",
	}}
	d.SetRPFilterManager(rpfilter.NewWithFS(fsys, root))
	if err := d.UpdateRPFilter(api.RPFilterRequest{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	st := d.RPFilter()
	if st.Mode != "off" {
		t.Fatalf("mode=%s", st.Mode)
	}
	if fsys.files[filepath.Join(root, "eth0", "rp_filter")] != "1\n" {
		t.Fatalf("off mode wrote %q", fsys.files[filepath.Join(root, "eth0", "rp_filter")])
	}
}

func TestUpdateRPFilterPreservesConfigPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := config.RenderStarter(config.DetectedLink{Name: "eth0"}, config.DetectedLink{Name: "usb0"})
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.RPFilter.Mode = "auto"
	d := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &fakeChecker{links: map[string]probe.LinkStatus{
		"eth0": upLink("192.168.1.10", "192.168.1.1"),
		"usb0": upLink("192.168.42.2", "192.168.42.129"),
	}}, &fakeProber{success: map[string]bool{"eth0": true, "usb0": true}, latency: 20 * time.Millisecond}, &route.Memory{})
	isolateVPN(d)
	d.SetConfigPath(path)
	root := t.TempDir()
	d.SetRPFilterManager(rpfilter.NewWithFS(&memRPFS{files: map[string]string{
		filepath.Join(root, "all", "rp_filter"):  "2\n",
		filepath.Join(root, "eth0", "rp_filter"): "2\n",
		filepath.Join(root, "usb0", "rp_filter"): "2\n",
	}}, root))
	if err := d.UpdateRPFilter(api.RPFilterRequest{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permissions=%o", info.Mode().Perm())
	}
}
