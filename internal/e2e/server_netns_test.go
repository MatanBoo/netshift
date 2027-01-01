//go:build linux && e2e_netns

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestServerBackupVanishKeepsPrimaryRoute(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	id := lab.primary[4:]
	lab.primary = "wlx" + id
	lab.backup = "usb0"
	lab.setupServerWifi(t)
	defer lab.cleanup()

	cfgPath := filepath.Join(lab.dir, "config.yaml")
	sock := filepath.Join(lab.dir, "netshift.sock")
	state := filepath.Join(lab.dir, "state.json")
	writeServerConfig(t, cfgPath, lab.primary, lab.backup, sock, state)

	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	pid := daemonPID(t, lab)
	cpuBefore := cpuSeconds(t, pid)
	assertPrimaryDefault(t, lab, 60*time.Second)
	cpuAfter := cpuSeconds(t, pid)
	if cpuAfter-cpuBefore > 8 {
		logs, _ := os.ReadFile(lab.daemonLog)
		t.Fatalf("daemon CPU storm while backup was absent: %.2fs\n%s", cpuAfter-cpuBefore, logs)
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	if strings.Contains(string(logs), "auto-dhcp lease failed") {
		t.Fatalf("DHCP ran against a missing backup:\n%s", logs)
	}

	lab.presentServerBackupNoCarrier(t)
	assertPrimaryDefault(t, lab, 10*time.Second)
	logs, _ = os.ReadFile(lab.daemonLog)
	if strings.Contains(string(logs), "auto-dhcp lease failed") {
		t.Fatalf("DHCP ran against a cable-less backup:\n%s", logs)
	}
	st := mustStatus(t, lab, bin, sock)
	if st.BackupInterface != "" {
		t.Fatalf("no-carrier usb0 reported as backup: %q", st.BackupInterface)
	}
	if !st.MonitorOnly || st.UsableConnections != 1 {
		t.Fatalf("expected one monitored connection, status=%+v", st)
	}
	lab.removeServerBackup(t)

	lab.plugServerBackup(t)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		st := statusOrEmpty(lab, bin, sock)
		if st.BackupInterface == lab.backup && st.UsableConnections >= 2 {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	assertPrimaryPresent(t, lab)

	lab.unplugServerBackup(t)
	assertPrimaryDefault(t, lab, 20*time.Second)
	st = mustStatus(t, lab, bin, sock)
	if st.BackupInterface != "" {
		t.Fatalf("vanished usb0 still reported as backup: %q", st.BackupInterface)
	}
	logs, _ = os.ReadFile(lab.daemonLog)
	text := string(logs)
	if strings.Count(text, "auto-dhcp lease failed") > 1 {
		t.Fatalf("DHCP retry storm after backup vanished:\n%s", text)
	}
	if strings.Count(text, "interface resolved") > 4 {
		t.Fatalf("resolution log storm:\n%s", text)
	}
}

func (l *lab) setupServerWifi(t *testing.T) {
	t.Helper()
	for _, ns := range []string{l.hostNS, l.priNS, l.bakNS, l.inetNS} {
		l.run(t, "ip", "netns", "add", ns)
		l.run(t, "ip", "netns", "exec", ns, "ip", "link", "set", "lo", "up")
		l.run(t, "ip", "netns", "exec", ns, "sysctl", "-qw", "net.ipv4.conf.all.rp_filter=0")
		l.run(t, "ip", "netns", "exec", ns, "sysctl", "-qw", "net.ipv4.conf.default.rp_filter=0")
	}
	l.wireWAN(t, l.primary, "gp"+l.primary[3:], l.priNS, "10.20.1.2/24", "10.20.1.1/24", "pw"+l.primary[3:], "ip"+l.primary[3:], "172.16.1.1/24", "172.16.1.2/24", "10.20.1.0/24")
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "replace", "default", "via", "10.20.1.1", "dev", l.primary, "metric", "600", "proto", "dhcp")
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "addr", "add", "9.9.9.9/32", "dev", "lo")
	l.run(t, "ip", "netns", "exec", l.inetNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
	l.run(t, "ip", "netns", "exec", l.priNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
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

func (l *lab) presentServerBackupNoCarrier(t *testing.T) {
	t.Helper()
	peer := "nc" + l.primary[3:]
	l.run(t, "ip", "link", "add", l.backup, "type", "veth", "peer", "name", peer)
	l.run(t, "ip", "link", "set", l.backup, "netns", l.hostNS)
	l.run(t, "ip", "link", "set", peer, "netns", l.bakNS)
}

func (l *lab) plugServerBackup(t *testing.T) {
	t.Helper()
	l.wireWAN(t, l.backup, "gbusb"+l.primary[3:], l.bakNS, "10.20.2.2/24", "10.20.2.1/24", "bwusb"+l.primary[3:], "ibusb"+l.primary[3:], "172.16.2.1/24", "172.16.2.2/24", "10.20.2.0/24")
	l.run(t, "ip", "netns", "exec", l.bakNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "replace", "default", "via", "10.20.2.1", "dev", l.backup, "metric", "700", "proto", "dhcp")
}

func (l *lab) unplugServerBackup(t *testing.T) {
	t.Helper()
	l.removeServerBackup(t)
}

func (l *lab) removeServerBackup(t *testing.T) {
	t.Helper()
	_ = exec.Command("ip", "netns", "exec", l.hostNS, "ip", "link", "del", l.backup).Run()
}

func assertPrimaryDefault(t *testing.T, lab *lab, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		assertPrimaryPresent(t, lab)
		time.Sleep(2 * time.Second)
	}
}

func assertPrimaryPresent(t *testing.T, lab *lab) {
	t.Helper()
	got := lab.defaultRoutes(t)
	if !strings.Contains(got, lab.primary) {
		logs, _ := os.ReadFile(lab.daemonLog)
		t.Fatalf("primary default route lost:\n%s\n%s", got, logs)
	}
}

func daemonPID(t *testing.T, lab *lab) int {
	t.Helper()
	out, err := exec.Command("ip", "netns", "pids", lab.hostNS).CombinedOutput()
	if err != nil {
		t.Fatalf("find daemon pid: %v\n%s", err, out)
	}
	for _, field := range strings.Fields(string(out)) {
		pid, convErr := strconv.Atoi(field)
		if convErr != nil {
			continue
		}
		cmd, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if readErr != nil {
			continue
		}
		if strings.Contains(string(cmd), "daemon") {
			return pid
		}
	}
	t.Fatalf("netshift daemon pid not found in %s: %s", lab.hostNS, out)
	return 0
}

func cpuSeconds(t *testing.T, pid int) float64 {
	t.Helper()
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(data))
	if len(fields) < 15 {
		t.Fatalf("short /proc/%d/stat", pid)
	}
	utime, err1 := strconv.ParseFloat(fields[13], 64)
	stime, err2 := strconv.ParseFloat(fields[14], 64)
	if err1 != nil || err2 != nil {
		t.Fatalf("parse cpu ticks: %v %v", err1, err2)
	}
	return (utime + stime) / 100
}

func writeServerConfig(t *testing.T, path, primary, backup, sock, state string) {
	t.Helper()
	clean := fmt.Sprintf(`interfaces:
  primary:
    name: %s
  backup:
    name: %s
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
  cooldown: 2s
  recovery_window: 3s
routing:
  active_metric: 100
  standby_metric: 500
api:
  socket: %s
web:
  enabled: true
  listen: 127.0.0.1:0
history:
  path: %s
  size: 50
state_file: %s
auto_dhcp: true
auto_detect_usb: true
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
`, primary, backup, sock, filepath.Join(filepath.Dir(path), "history.jsonl"), state)
	if err := os.WriteFile(path, []byte(clean), 0o600); err != nil {
		t.Fatal(err)
	}
}
