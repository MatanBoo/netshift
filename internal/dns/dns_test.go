package dns

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/vpn"
)

type fakeHost struct {
	mu       sync.Mutex
	resolv   string
	files    map[string][]byte
	links    map[string]string
	look     map[string]bool
	commands []string
	dns      map[string][]string
	probeOK  map[string]bool
	runErr   map[string]error
}

func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	dir := t.TempDir()
	return &fakeHost{
		resolv:  filepath.Join(dir, "resolv.conf"),
		files:   map[string][]byte{},
		links:   map[string]string{},
		look:    map[string]bool{},
		dns:     map[string][]string{},
		probeOK: map[string]bool{},
		runErr:  map[string]error{},
	}
}

func (f *fakeHost) host() Host {
	return Host{
		ResolvPath: f.resolv,
		LookPath: func(name string) (string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.look[name] {
				return "/usr/bin/" + name, nil
			}
			return "", fmt.Errorf("missing %s", name)
		},
		Run: func(name string, args ...string) (string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			cmd := name + " " + strings.Join(args, " ")
			f.commands = append(f.commands, cmd)
			if err := f.runErr[cmd]; err != nil {
				return "", err
			}
			if name == "resolvectl" && len(args) >= 2 && args[0] == "dns" && len(args) == 2 {
				return "Link 2 (" + args[1] + "): " + strings.Join(f.dns[args[1]], " "), nil
			}
			if name == "resolvectl" && len(args) >= 2 && args[0] == "dns" && len(args) > 2 {
				f.dns[args[1]] = append([]string(nil), args[2:]...)
				return "", nil
			}
			if name == "systemctl" {
				return "active", nil
			}
			if name == "resolvectl" && len(args) == 1 && args[0] == "status" {
				return "Global", nil
			}
			return "", nil
		},
		ReadFile: func(path string) ([]byte, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if data, ok := f.files[path]; ok {
				return append([]byte(nil), data...), nil
			}
			return os.ReadFile(path)
		},
		WriteFile: func(path string, data []byte, perm os.FileMode) error {
			f.mu.Lock()
			f.files[path] = append([]byte(nil), data...)
			f.mu.Unlock()
			return os.WriteFile(path, data, perm)
		},
		Rename: func(oldpath, newpath string) error {
			if err := os.Rename(oldpath, newpath); err != nil {
				return err
			}
			f.mu.Lock()
			if data, ok := f.files[oldpath]; ok {
				f.files[newpath] = data
				delete(f.files, oldpath)
			}
			f.mu.Unlock()
			return nil
		},
		Remove: func(path string) error {
			f.mu.Lock()
			delete(f.files, path)
			f.mu.Unlock()
			return os.Remove(path)
		},
		Readlink: func(path string) (string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if dest, ok := f.links[path]; ok {
				return dest, nil
			}
			return os.Readlink(path)
		},
		Stat: func(path string) (os.FileInfo, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if _, ok := f.files[path]; ok {
				return os.Stat(f.resolv)
			}
			return os.Stat(path)
		},
		Probe: func(_, server string, _ time.Duration) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.probeOK[server]
		},
		IsVPN: func(name string) bool { return vpn.IsVPNInterface(name, "", "") },
		Now:   func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
	}
}

func (f *fakeHost) cmds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

func TestResolvedFailoverPreservesVPN(t *testing.T) {
	fh := newFakeHost(t)
	fh.look["resolvectl"] = true
	fh.look["systemctl"] = true
	fh.links[fh.resolv] = "/run/systemd/resolve/stub-resolv.conf"
	fh.files[fh.resolv] = []byte("nameserver 127.0.0.53\n")
	fh.dns["usb0"] = nil
	fh.probeOK["1.1.1.1"] = true

	m := New()
	m.SetHost(fh.host())
	st := m.Sync(SyncRequest{
		Mode:            ModeAuto,
		Active:          "usb0",
		WANs:            []string{"eth0", "usb0", "tailscale0", "wg0", "tun0"},
		FallbackServers: []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"},
	})
	if st.Backend != BackendResolved {
		t.Fatalf("backend=%s", st.Backend)
	}
	if !st.FallbackActive {
		t.Fatal("expected fallback on usb0 with no DNS")
	}
	joined := strings.Join(fh.cmds(), "\n")
	for _, want := range []string{
		"resolvectl default-route usb0 true",
		"resolvectl default-route eth0 false",
		"resolvectl dns usb0 1.1.1.1 8.8.8.8 9.9.9.9",
		"resolvectl flush-caches",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in\n%s", want, joined)
		}
	}
	for _, vpnIface := range []string{"tailscale0", "wg0", "tun0"} {
		if strings.Contains(joined, vpnIface) {
			t.Fatalf("VPN interface %s was touched:\n%s", vpnIface, joined)
		}
	}
}

func TestResolvedKeepsWorkingWANDNS(t *testing.T) {
	fh := newFakeHost(t)
	fh.look["resolvectl"] = true
	fh.links[fh.resolv] = "../run/systemd/resolve/stub-resolv.conf"
	fh.files[fh.resolv] = []byte("nameserver 127.0.0.53\n")
	fh.dns["eth0"] = []string{"192.0.2.53"}
	fh.probeOK["192.0.2.53"] = true

	m := New()
	m.SetHost(fh.host())
	st := m.Sync(SyncRequest{
		Mode:            ModeAuto,
		Active:          "eth0",
		WANs:            []string{"eth0", "usb0"},
		FallbackServers: []string{"1.1.1.1"},
	})
	if st.FallbackActive {
		t.Fatal("healthy WAN DNS should not enable fallback")
	}
	joined := strings.Join(fh.cmds(), "\n")
	if strings.Contains(joined, "resolvectl dns eth0 1.1.1.1") {
		t.Fatalf("should not override working WAN DNS:\n%s", joined)
	}
}

func TestResolvConfFallbackAndRestore(t *testing.T) {
	fh := newFakeHost(t)
	original := []byte("nameserver 203.0.113.53\n")
	if err := os.WriteFile(fh.resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}
	fh.files[fh.resolv] = original
	fh.probeOK["1.1.1.1"] = true

	m := New()
	m.SetHost(fh.host())
	st := m.Sync(SyncRequest{
		Mode:            ModeAuto,
		Active:          "usb0",
		WANs:            []string{"eth0", "usb0"},
		FallbackServers: []string{"1.1.1.1", "8.8.8.8"},
	})
	if st.Backend != BackendResolvConf {
		t.Fatalf("backend=%s", st.Backend)
	}
	if !st.FallbackActive {
		t.Fatal("expected fallback")
	}
	got, err := os.ReadFile(fh.resolv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), managedHeader) || !strings.Contains(string(got), "nameserver 1.1.1.1") {
		t.Fatalf("resolv.conf=%s", got)
	}

	fh.probeOK["203.0.113.53"] = true
	st = m.Sync(SyncRequest{
		Mode:            ModeAuto,
		Active:          "eth0",
		WANs:            []string{"eth0", "usb0"},
		FallbackServers: []string{"1.1.1.1"},
	})
	if st.FallbackActive {
		t.Fatal("fallback should clear after original DNS recovers")
	}
	got, err = os.ReadFile(fh.resolv)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "nameserver 203.0.113.53" {
		t.Fatalf("restore=%s", got)
	}
}

func TestResolvConfPreservesLocalResolver(t *testing.T) {
	fh := newFakeHost(t)
	original := []byte("nameserver 127.0.0.1\nnameserver 192.168.1.53\n")
	if err := os.WriteFile(fh.resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}
	fh.files[fh.resolv] = original
	fh.probeOK["127.0.0.1"] = true
	fh.probeOK["192.168.1.53"] = true

	m := New()
	m.SetHost(fh.host())
	st := m.Sync(SyncRequest{
		Mode:            ModeAuto,
		Active:          "usb0",
		FallbackServers: []string{"1.1.1.1"},
	})
	if st.FallbackActive {
		t.Fatal("local resolver must be preserved")
	}
	got, err := os.ReadFile(fh.resolv)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("resolv.conf changed: %s", got)
	}
}

func TestProbeDNSLoopbackDoesNotBindWANInterface(t *testing.T) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:53")
	if err != nil {
		t.Skipf("cannot listen on loopback DNS port: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 512)
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			done <- err
			return
		}
		if n < 2 {
			done <- fmt.Errorf("short DNS query")
			return
		}
		response := make([]byte, 12)
		copy(response, buf[:2])
		_, err = conn.WriteTo(response, addr)
		done <- err
	}()

	// A non-existent WAN interface makes the old binding fail; loopback must clear it.
	if !probeDNS("wan0", "127.0.0.1", time.Second) {
		t.Fatal("loopback DNS probe failed")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DNS responder did not finish")
	}
}

func TestModeOffRestoresAndDoesNotProbeFallback(t *testing.T) {
	fh := newFakeHost(t)
	original := []byte("nameserver 203.0.113.53\n")
	if err := os.WriteFile(fh.resolv, original, 0o644); err != nil {
		t.Fatal(err)
	}
	fh.files[fh.resolv] = original

	m := New()
	m.SetHost(fh.host())
	_ = m.Sync(SyncRequest{Mode: ModeAuto, Active: "usb0", FallbackServers: []string{"1.1.1.1"}})
	st := m.Sync(SyncRequest{Mode: ModeOff, Active: "usb0"})
	if st.Mode != ModeOff {
		t.Fatalf("mode=%s", st.Mode)
	}
	if st.FallbackActive {
		t.Fatal("mode off should clear fallback")
	}
	got, err := os.ReadFile(fh.resolv)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "nameserver 203.0.113.53" {
		t.Fatalf("restore=%s", got)
	}
}

func TestUnsupportedBackendDegradesQuietly(t *testing.T) {
	fh := newFakeHost(t)
	m := New()
	h := fh.host()
	h.ReadFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	h.Readlink = func(string) (string, error) { return "", os.ErrNotExist }
	m.SetHost(h)
	st := m.Sync(SyncRequest{Mode: ModeAuto, Active: "eth0"})
	if st.Backend != BackendNone && st.Backend != BackendUnknown {
		t.Fatalf("backend=%s", st.Backend)
	}
	if st.LastError != "" {
		t.Fatalf("unexpected error %q", st.LastError)
	}
}

func TestParseHelpers(t *testing.T) {
	got := parseNameservers([]byte("# comment\nnameserver 1.1.1.1\nnameserver 8.8.8.8\n"))
	if len(got) != 2 || got[0] != "1.1.1.1" {
		t.Fatalf("nameservers=%v", got)
	}
	if !isLocalOrPrivateDNS("127.0.0.53") || !isLocalOrPrivateDNS("10.0.0.1") || isLocalOrPrivateDNS("1.1.1.1") {
		t.Fatal("local/private classification failed")
	}
	if got := parseResolvectlDNS("Link 2 (eth0): 9.9.9.9 1.1.1.1"); len(got) != 2 {
		t.Fatalf("resolvectl dns=%v", got)
	}
}
