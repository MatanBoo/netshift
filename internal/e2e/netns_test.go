//go:build linux && e2e_netns

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
)

func TestNetnsFailoverLossHysteresisFailbackAndSafeApply(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.setup(t)
	defer lab.cleanup()

	cfgPath := filepath.Join(lab.dir, "config.yaml")
	sock := filepath.Join(lab.dir, "netshift.sock")
	state := filepath.Join(lab.dir, "state.json")
	writeConfig(t, cfgPath, lab.primary, lab.backup, sock, state, "4s", "5s")

	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	waitActive(t, lab, bin, sock, lab.primary, 25*time.Second)

	t.Run("failover on primary link down", func(t *testing.T) {
		lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "link", "set", lab.primary, "down")
		waitActive(t, lab, bin, sock, lab.backup, 25*time.Second)
		restorePrimary(t, lab)
		waitActive(t, lab, bin, sock, lab.primary, 30*time.Second)
	})

	t.Run("failover on sustained packet loss", func(t *testing.T) {
		waitActive(t, lab, bin, sock, lab.primary, 20*time.Second)
		lab.impairPrimary(t)
		defer lab.restorePrimaryPath(t)
		waitActive(t, lab, bin, sock, lab.backup, 30*time.Second)
	})

	t.Run("hysteresis anti ping-pong", func(t *testing.T) {
		waitActive(t, lab, bin, sock, lab.backup, 10*time.Second)
		time.Sleep(2 * time.Second)
		st := mustStatus(t, lab, bin, sock)
		if st.Active != lab.backup {
			t.Fatalf("expected backup to stay active during hysteresis, got %s", st.Active)
		}
		waitActive(t, lab, bin, sock, lab.primary, 30*time.Second)
	})

	t.Run("automatic failback when primary recovers", func(t *testing.T) {
		waitActive(t, lab, bin, sock, lab.primary, 20*time.Second)
		lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "link", "set", lab.primary, "down")
		waitActive(t, lab, bin, sock, lab.backup, 25*time.Second)
		restorePrimary(t, lab)
		waitActive(t, lab, bin, sock, lab.primary, 30*time.Second)
	})

	t.Run("safe config apply auto-rollback when unconfirmed", func(t *testing.T) {
		updated := filepath.Join(lab.dir, "updated.yaml")
		writeConfig(t, updated, lab.primary, lab.backup, sock, state, "9s", "5s")
		out := lab.cli(t, bin, sock, cfgPath, "config", "apply", updated, "--confirm", "--timeout", "5s")
		if !strings.Contains(out, "safe apply started") {
			t.Fatalf("apply output: %s", out)
		}
		got, _ := os.ReadFile(cfgPath)
		if !strings.Contains(string(got), "cooldown: 9s") {
			t.Fatalf("updated config not applied: %s", got)
		}
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			st := configStatus(t, lab, bin, sock, cfgPath)
			if !st.Pending {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		st := configStatus(t, lab, bin, sock, cfgPath)
		if st.Pending {
			t.Fatal("rollback timer should have expired")
		}
		got, _ = os.ReadFile(cfgPath)
		if !strings.Contains(string(got), "cooldown: 4s") {
			t.Fatalf("unconfirmed apply should restore previous config, got %s", got)
		}
	})
}

type lab struct {
	dir         string
	hostNS      string
	priNS       string
	bakNS       string
	inetNS      string
	primary     string
	backup      string
	primaryAddr string
	lossMode    string
	procs       []*exec.Cmd
	daemonLog   string
}

func newLab(t *testing.T) *lab {
	t.Helper()
	id := fmt.Sprintf("%d", time.Now().UnixNano()%100000)
	dir := t.TempDir()
	return &lab{
		dir:         dir,
		hostNS:      "nsh" + id,
		priNS:       "nsp" + id,
		bakNS:       "nsb" + id,
		inetNS:      "nsi" + id,
		primary:     "vpri" + id,
		backup:      "vbak" + id,
		primaryAddr: "10.10.1.2/24",
		daemonLog:   filepath.Join(dir, "daemon.log"),
	}
}

func (l *lab) setup(t *testing.T) {
	t.Helper()
	for _, ns := range []string{l.hostNS, l.priNS, l.bakNS, l.inetNS} {
		l.run(t, "ip", "netns", "add", ns)
		l.run(t, "ip", "netns", "exec", ns, "ip", "link", "set", "lo", "up")
		l.run(t, "ip", "netns", "exec", ns, "sysctl", "-qw", "net.ipv4.conf.all.rp_filter=0")
		l.run(t, "ip", "netns", "exec", ns, "sysctl", "-qw", "net.ipv4.conf.default.rp_filter=0")
	}
	l.wireWAN(t, l.primary, "gp"+l.primary[4:], l.priNS, "10.10.1.2/24", "10.10.1.1/24", "pw"+l.primary[4:], "ip"+l.primary[4:], "172.16.1.1/24", "172.16.1.2/24", "10.10.1.0/24")
	l.wireWAN(t, l.backup, "gb"+l.backup[4:], l.bakNS, "10.10.2.2/24", "10.10.2.1/24", "bw"+l.backup[4:], "ib"+l.backup[4:], "172.16.2.1/24", "172.16.2.2/24", "10.10.2.0/24")
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "addr", "add", "9.9.9.9/32", "dev", "lo")
	l.run(t, "ip", "netns", "exec", l.inetNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
	l.run(t, "ip", "netns", "exec", l.priNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
	l.run(t, "ip", "netns", "exec", l.bakNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "replace", "default", "via", "10.10.1.1", "dev", l.primary, "metric", "100")
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "replace", "default", "via", "10.10.2.1", "dev", l.backup, "metric", "500")

	cmd := exec.Command("ip", "netns", "exec", l.inetNS, "python3", "-c", tcpServer)
	logf, err := os.Create(filepath.Join(l.dir, "probe-server.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start probe server: %v", err)
	}
	l.procs = append(l.procs, cmd)
	time.Sleep(250 * time.Millisecond)
}

func (l *lab) wireWAN(t *testing.T, hostIf, gwIf, gwNS, hostAddr, gwAddr, gwWanIf, inetIf, gwWan, inetAddr, lan string) {
	t.Helper()
	if len(hostIf) > 15 || len(gwIf) > 15 || len(gwWanIf) > 15 || len(inetIf) > 15 {
		t.Fatalf("interface name too long: %s %s %s %s", hostIf, gwIf, gwWanIf, inetIf)
	}
	l.run(t, "ip", "link", "add", hostIf, "type", "veth", "peer", "name", gwIf)
	l.run(t, "ip", "link", "set", hostIf, "netns", l.hostNS)
	l.run(t, "ip", "link", "set", gwIf, "netns", gwNS)
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "addr", "add", hostAddr, "dev", hostIf)
	l.run(t, "ip", "netns", "exec", gwNS, "ip", "addr", "add", gwAddr, "dev", gwIf)
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "link", "set", hostIf, "up")
	l.run(t, "ip", "netns", "exec", gwNS, "ip", "link", "set", gwIf, "up")
	l.run(t, "ip", "netns", "exec", l.hostNS, "sysctl", "-qw", "net.ipv4.conf."+hostIf+".rp_filter=0")
	l.run(t, "ip", "netns", "exec", gwNS, "sysctl", "-qw", "net.ipv4.conf."+gwIf+".rp_filter=0")

	l.run(t, "ip", "link", "add", gwWanIf, "type", "veth", "peer", "name", inetIf)
	l.run(t, "ip", "link", "set", gwWanIf, "netns", gwNS)
	l.run(t, "ip", "link", "set", inetIf, "netns", l.inetNS)
	l.run(t, "ip", "netns", "exec", gwNS, "ip", "addr", "add", gwWan, "dev", gwWanIf)
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "addr", "add", inetAddr, "dev", inetIf)
	l.run(t, "ip", "netns", "exec", gwNS, "ip", "link", "set", gwWanIf, "up")
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "link", "set", inetIf, "up")
	l.run(t, "ip", "netns", "exec", gwNS, "sysctl", "-qw", "net.ipv4.conf."+gwWanIf+".rp_filter=0")
	l.run(t, "ip", "netns", "exec", l.inetNS, "sysctl", "-qw", "net.ipv4.conf."+inetIf+".rp_filter=0")

	l.run(t, "ip", "netns", "exec", gwNS, "ip", "route", "replace", "default", "via", strings.Split(inetAddr, "/")[0])
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "route", "replace", lan, "via", strings.Split(gwWan, "/")[0])
}

func (l *lab) cleanup() {
	for _, cmd := range l.procs {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}
	for _, ns := range []string{l.hostNS, l.priNS, l.bakNS, l.inetNS} {
		_ = exec.Command("ip", "netns", "del", ns).Run()
	}
}

func (l *lab) run(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func (l *lab) startDaemon(t *testing.T, bin, cfgPath string) *daemonProc {
	t.Helper()
	logf, err := os.Create(l.daemonLog)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ip", "netns", "exec", l.hostNS, bin, "daemon", "--config", cfgPath)
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	l.procs = append(l.procs, cmd)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(l.dir, "netshift.sock")); err == nil {
			return &daemonProc{cmd: cmd, logPath: l.daemonLog}
		}
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	logs, _ := os.ReadFile(l.daemonLog)
	t.Fatalf("daemon socket did not appear\n%s", logs)
	return &daemonProc{cmd: cmd, logPath: l.daemonLog}
}

func (l *lab) cli(t *testing.T, bin, sock, cfg string, args ...string) string {
	t.Helper()
	all := append([]string{"ip", "netns", "exec", l.hostNS, bin}, args...)
	all = append(all, "--socket", sock, "--config", cfg)
	cmd := exec.Command(all[0], all[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cli %v: %v\n%s", args, err, out)
	}
	return string(out)
}

type daemonProc struct {
	cmd     *exec.Cmd
	logPath string
}

func (d *daemonProc) stop() {
	if d != nil && d.cmd != nil && d.cmd.Process != nil {
		_ = d.cmd.Process.Kill()
		_, _ = d.cmd.Process.Wait()
	}
}

func restorePrimary(t *testing.T, lab *lab) {
	t.Helper()
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "link", "set", lab.primary, "up")
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "addr", "replace", lab.primaryAddr, "dev", lab.primary)
}

func (l *lab) impairPrimary(t *testing.T) {
	t.Helper()
	cmd := exec.Command("ip", "netns", "exec", l.hostNS, "tc", "qdisc", "replace", "dev", l.primary, "root", "netem", "loss", "100%")
	if out, err := cmd.CombinedOutput(); err == nil {
		l.lossMode = "netem"
		return
	} else {
		t.Logf("tc netem unavailable (%v: %s); dropping primary egress instead", err, out)
	}
	if _, err := exec.LookPath("iptables"); err == nil {
		l.run(t, "ip", "netns", "exec", l.hostNS, "iptables", "-I", "OUTPUT", "-o", l.primary, "-j", "DROP")
		l.lossMode = "iptables"
		return
	}
	if _, err := exec.LookPath("nft"); err == nil {
		l.run(t, "ip", "netns", "exec", l.hostNS, "nft", "add", "table", "ip", "netshift_e2e")
		l.run(t, "ip", "netns", "exec", l.hostNS, "nft", "add", "chain", "ip", "netshift_e2e", "output", "{ type filter hook output priority 0 ; }")
		l.run(t, "ip", "netns", "exec", l.hostNS, "nft", "add", "rule", "ip", "netshift_e2e", "output", "oifname", l.primary, "drop")
		l.lossMode = "nft"
		return
	}
	t.Fatal("need tc netem, iptables, or nft to simulate sustained packet loss")
}

func (l *lab) restorePrimaryPath(t *testing.T) {
	t.Helper()
	switch l.lossMode {
	case "netem":
		_ = exec.Command("ip", "netns", "exec", l.hostNS, "tc", "qdisc", "del", "dev", l.primary, "root").Run()
	case "iptables":
		_ = exec.Command("ip", "netns", "exec", l.hostNS, "iptables", "-D", "OUTPUT", "-o", l.primary, "-j", "DROP").Run()
	case "nft":
		_ = exec.Command("ip", "netns", "exec", l.hostNS, "nft", "delete", "table", "ip", "netshift_e2e").Run()
	}
	l.lossMode = ""
}

func netshiftBin(t *testing.T) string {
	t.Helper()
	if p := strings.TrimSpace(os.Getenv("NETSHIFT_BIN")); p != "" {
		return p
	}
	t.Fatal("NETSHIFT_BIN is required")
	return ""
}

func writeConfig(t *testing.T, path, primary, backup, sock, state, cooldown, recovery string) {
	t.Helper()
	clean := fmt.Sprintf(`interfaces:
  primary:
    name: %s
    gateway: 10.10.1.1
  backup:
    name: %s
    gateway: 10.10.2.1
probes:
  targets: ["9.9.9.9"]
  interval: 500ms
  timeout: 400ms
  methods: ["tcp"]
  tcp_ports: [443]
  window: 2s
  standby_probe_interval: 500ms
failover:
  packet_loss_threshold: 20
  latency_threshold: 300ms
  min_samples: 3
  cooldown: %s
  recovery_window: %s
api:
  socket: %s
web:
  enabled: false
history:
  path: %s
  size: 50
state_file: %s
auto_dhcp: false
auto_detect_usb: false
eco_standby: false
dns:
  mode: off
conntrack:
  mode: off
ipv6:
  mode: off
rp_filter:
  mode: off
recovery:
  enabled: false
vpn:
  mode: off
network_manager: disabled
`, primary, backup, cooldown, recovery, sock, filepath.Join(filepath.Dir(path), "history.jsonl"), state)
	if err := os.WriteFile(path, []byte(clean), 0o600); err != nil {
		t.Fatal(err)
	}
}

func waitActive(t *testing.T, lab *lab, bin, sock, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last api.Status
	for time.Now().Before(deadline) {
		last = statusOrEmpty(lab, bin, sock)
		if last.Active == want {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	t.Fatalf("timed out waiting for active %s, last active=%s mode=%s\n%s", want, last.Active, last.Mode, logs)
}

func mustStatus(t *testing.T, lab *lab, bin, sock string) api.Status {
	t.Helper()
	st := statusOrEmpty(lab, bin, sock)
	if st.Active == "" {
		t.Fatal("status unavailable")
	}
	return st
}

func statusOrEmpty(lab *lab, bin, sock string) api.Status {
	cmd := exec.Command("ip", "netns", "exec", lab.hostNS, bin, "status", "--json", "--socket", sock)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return api.Status{}
	}
	var st api.Status
	_ = json.Unmarshal(out, &st)
	return st
}

func configStatus(t *testing.T, lab *lab, bin, sock, cfg string) api.ConfigApplyStatus {
	t.Helper()
	cmd := exec.Command("ip", "netns", "exec", lab.hostNS, bin, "config", "status", "--json", "--socket", sock, "--config", cfg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("config status: %v\n%s", err, out)
	}
	var st api.ConfigApplyStatus
	if err := json.Unmarshal(out, &st); err != nil {
		t.Fatalf("parse config status: %v\n%s", err, out)
	}
	return st
}

const tcpServer = `
import socket, threading
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("9.9.9.9", 443))
s.listen(64)
def handle(c):
    try:
        c.recv(16)
    except Exception:
        pass
    c.close()
while True:
    c, _ = s.accept()
    threading.Thread(target=handle, args=(c,), daemon=True).start()
`
