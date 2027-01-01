//go:build linux && e2e_netns

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopLaptopMonitorOnlyAndFailover(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "enp" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()

	cfgPath := filepath.Join(lab.dir, "config.yaml")
	sock := filepath.Join(lab.dir, "netshift.sock")
	state := filepath.Join(lab.dir, "state.json")
	writeDesktopConfig(t, cfgPath, sock, state)
	if err := os.WriteFile(filepath.Join(lab.dir, "desktop-profile"), []byte("desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	before := lab.defaultRoutes(t)
	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		got := lab.defaultRoutes(t)
		if got != before {
			logs, _ := os.ReadFile(lab.daemonLog)
			t.Fatalf("desktop daemon changed the default route\nbefore:\n%s\nafter:\n%s\n%s", before, got, logs)
		}
		if !strings.Contains(got, "metric 600") || !strings.Contains(got, lab.primary) {
			t.Fatalf("NetworkManager-style default route disappeared:\n%s", got)
		}
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	text := string(logs)
	if strings.Contains(text, "auto-dhcp") {
		t.Fatalf("desktop profile ran DHCP:\n%s", text)
	}
	if strings.Count(text, "interface resolved") > 2 {
		t.Fatalf("interface resolution flapped:\n%s", text)
	}
	st := mustStatus(t, lab, bin, sock)
	if !st.MonitorOnly || st.UsableConnections != 1 {
		t.Fatalf("expected one monitored connection, status=%+v", st)
	}
	if st.BackupInterface != "" {
		t.Fatalf("cable-less ethernet must not be a backup: %q", st.BackupInterface)
	}
	for _, iface := range st.Interfaces {
		if iface.Name == lab.backup {
			t.Fatalf("down ethernet was shown as a connection: %+v", iface)
		}
	}

	lab.bringDesktopBackup(t)
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "iptables", "-I", "OUTPUT", "-o", lab.primary, "-j", "DROP")
	waitActive(t, lab, bin, sock, lab.backup, 30*time.Second)
	after := lab.defaultRoutes(t)
	if !strings.Contains(after, lab.primary) || !strings.Contains(after, "metric 600") {
		t.Fatalf("failover deleted the primary default route:\n%s", after)
	}
	if !strings.Contains(after, lab.backup) {
		t.Fatalf("failover did not add a backup route:\n%s", after)
	}
}

func TestDesktopNMAutoKeepsMetric600OnRenewAndUSB(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "usb" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()

	createdNM := false
	if _, err := os.Stat("/run/NetworkManager"); err != nil {
		if err := os.MkdirAll("/run/NetworkManager", 0o755); err != nil {
			t.Fatal(err)
		}
		createdNM = true
	}
	if createdNM {
		defer os.RemoveAll("/run/NetworkManager")
	}

	cfgPath := filepath.Join(lab.dir, "config.yaml")
	sock := filepath.Join(lab.dir, "netshift.sock")
	state := filepath.Join(lab.dir, "state.json")
	writeDesktopConfig(t, cfgPath, sock, state)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), "network_manager: disabled", "network_manager: auto", 1)
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lab.dir, "desktop-profile"), []byte("desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	assertNMDefault := func(when string) {
		t.Helper()
		got := lab.defaultRoutes(t)
		if !strings.Contains(got, lab.primary) || !strings.Contains(got, "metric 600") {
			logs, _ := os.ReadFile(lab.daemonLog)
			t.Fatalf("%s: NetworkManager metric-600 default was deleted or replaced:\n%s\n%s", when, got, logs)
		}
		if strings.Contains(got, "metric 100") || strings.Contains(got, "metric 500") {
			t.Fatalf("%s: daemon installed a server metric route:\n%s", when, got)
		}
	}

	deadline := time.Now().Add(8 * time.Second)
	var stReady bool
	for time.Now().Before(deadline) {
		st := statusOrEmpty(lab, bin, sock)
		if st.NetworkManager.Active && st.NetworkManager.Mode == "auto" {
			stReady = true
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !stReady {
		logs, _ := os.ReadFile(lab.daemonLog)
		t.Fatalf("network_manager auto did not activate harmony\n%s", logs)
	}
	assertNMDefault("startup")

	// DHCP renew replaces the same default route. Harmony must not treat
	// metric 600 as drift and install metric 100 while only Wi-Fi is usable.
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "del", "default", "via", "10.211.21.167", "dev", lab.primary, "metric", "600")
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "add", "default", "via", "10.211.21.167", "dev", lab.primary, "metric", "600", "proto", "dhcp")
	time.Sleep(4 * time.Second)
	assertNMDefault("dhcp renew")
	st := mustStatus(t, lab, bin, sock)
	if st.UsableConnections != 1 || !st.MonitorOnly {
		t.Fatalf("dhcp renew should stay monitor-only, status=%+v", st)
	}

	lab.bringDesktopBackup(t)
	time.Sleep(4 * time.Second)
	assertNMDefault("usb plug")
	afterPlug := lab.defaultRoutes(t)
	if !strings.Contains(afterPlug, lab.backup) {
		t.Fatalf("usb tether default route missing after plug:\n%s", afterPlug)
	}

	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "link", "set", lab.backup, "down")
	// Link-down already drops the tether default route.
	_ = exec.Command("ip", "netns", "exec", lab.hostNS, "ip", "route", "del", "default", "dev", lab.backup).Run()
	time.Sleep(4 * time.Second)
	assertNMDefault("usb unplug")
	st = mustStatus(t, lab, bin, sock)
	if st.UsableConnections != 1 {
		t.Fatalf("after usb unplug expected one usable link, status=%+v", st)
	}
}

func TestDesktopAutoDHCPBackupDoesNotBeatHealthyWifi(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "enp" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()
	lab.startBackupDHCP(t)

	cfgPath := filepath.Join(lab.dir, "config.yaml")
	sock := filepath.Join(lab.dir, "netshift.sock")
	state := filepath.Join(lab.dir, "state.json")
	writeDesktopConfig(t, cfgPath, sock, state)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), "auto_dhcp: false", "auto_dhcp: true", 1)
	updated = strings.Replace(updated, "network_manager: disabled", "network_manager: auto", 1)
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lab.dir, "desktop-profile"), []byte("desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	createdNM := false
	if _, err := os.Stat("/run/NetworkManager"); err != nil {
		if err := os.MkdirAll("/run/NetworkManager", 0o755); err != nil {
			t.Fatal(err)
		}
		createdNM = true
	}
	if createdNM {
		defer os.RemoveAll("/run/NetworkManager")
	}

	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	deadline := time.Now().Add(25 * time.Second)
	leased := false
	for time.Now().Before(deadline) {
		addr := lab.output(t, "ip", "netns", "exec", lab.hostNS, "ip", "-4", "addr", "show", "dev", lab.backup)
		if strings.Contains(addr, "10.10.2.2") {
			leased = true
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !leased {
		logs, _ := os.ReadFile(lab.daemonLog)
		dhcpLog, _ := os.ReadFile(filepath.Join(lab.dir, "dhcp-server.log"))
		t.Fatalf("auto-dhcp did not lease the unmanaged backup\n%s\n%s", logs, dhcpLog)
	}
	assertPrimaryPreferred(t, lab, bin, sock)
}

func TestDesktopStandbyFailoverOnPrimaryLoss(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "enp" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()

	cfgPath, sock := lab.writeDesktopAutoConfig(t, false)
	pinDesktopInterfaces(t, cfgPath, lab.primary, lab.backup)
	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()
	plantRecordedStandby(t, lab)
	waitStandbyBackup(t, lab, bin, sock)

	// Prefer tc netem so the primary default route stays installed while
	// probes fail. Fall back to dropping primary egress on kernels without
	// sch_netem; the route still remains present.
	lab.impairPrimary(t)
	defer lab.restorePrimaryPath(t)
	if !lab.primaryProbeUnreachable(t) {
		t.Fatalf("primary probe target stayed reachable after %s impairment\n%s", lab.lossMode, lab.failoverDump(t, bin, sock))
	}

	waitActive(t, lab, bin, sock, lab.backup, 30*time.Second)
	waitRouteDev(t, lab, lab.backup, 30*time.Second)
	routes := lab.defaultRoutes(t)
	if !strings.Contains(routes, lab.primary) || !strings.Contains(routes, "metric 600") {
		t.Fatalf("primary route disappeared during loss failover:\n%s", routes)
	}
	if metric := backupDefaultMetric(routes, lab.backup); metric <= 0 || metric >= 600 {
		t.Fatalf("failover left backup metric %d, want below primary metric 600:\n%s", metric, routes)
	}

	lab.restorePrimaryPath(t)
	waitActive(t, lab, bin, sock, lab.primary, 30*time.Second)
	waitRouteDev(t, lab, lab.primary, 15*time.Second)
	waitStandbyBackup(t, lab, bin, sock)
}

func TestDesktopFailoverWhenPrimaryRouteDisappears(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "enp" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()

	cfgPath, sock := lab.writeDesktopAutoConfig(t, false)
	pinDesktopInterfaces(t, cfgPath, lab.primary, lab.backup)
	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()
	plantRecordedStandby(t, lab)
	waitStandbyBackup(t, lab, bin, sock)

	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "del", "default", "dev", lab.primary)
	waitActive(t, lab, bin, sock, lab.backup, 30*time.Second)
	waitRouteDev(t, lab, lab.backup, 30*time.Second)
	routes := lab.defaultRoutes(t)
	if strings.Contains(routes, "dev "+lab.primary) {
		t.Fatalf("primary default route came back unexpectedly:\n%s", routes)
	}
	if metric := backupDefaultMetric(routes, lab.backup); metric <= 0 || metric >= 600 {
		logs, _ := os.ReadFile(lab.daemonLog)
		t.Fatalf("failover left backup metric %d after the primary route disappeared:\n%s\n%s", metric, routes, logs)
	}
}

func pinDesktopInterfaces(t *testing.T, cfgPath, primary, backup string) {
	t.Helper()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(raw), "name: auto", "name: "+primary, 1)
	updated = strings.Replace(updated, "name: auto", "name: "+backup, 1)
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
}

func plantRecordedStandby(t *testing.T, lab *lab) {
	t.Helper()
	lab.bringDesktopBackup(t)
	// A proto-dhcp default is OS-owned and is left unchanged. Replace it with
	// a route the daemon can raise to standby metric 601 and record.
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "del", "default", "dev", lab.backup)
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "add", "default", "via", "10.10.2.1", "dev", lab.backup, "metric", "500")
}

func waitStandbyBackup(t *testing.T, lab *lab, bin, sock string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		routes := lab.defaultRoutes(t)
		got := lab.output(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "get", "9.9.9.9")
		if backupDefaultMetric(routes, lab.backup) == 601 && strings.Contains(got, "dev "+lab.primary) {
			st := mustStatus(t, lab, bin, sock)
			if st.Active == lab.primary {
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	t.Fatalf("standby backup route was not recorded above the primary:\n%s\n%s", lab.defaultRoutes(t), logs)
}

func waitRouteDev(t *testing.T, lab *lab, iface string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var got string
	for time.Now().Before(deadline) {
		got = lab.output(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "get", "9.9.9.9")
		if strings.Contains(got, "dev "+iface) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	t.Fatalf("route get 9.9.9.9 did not use %s:\n%s\ndefaults:\n%s\n%s", iface, got, lab.defaultRoutes(t), logs)
}

func TestDesktopPreexistingBackupMetric500YieldsToWifi(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "enp" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()

	cfgPath, sock := lab.writeDesktopAutoConfig(t, false)
	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	deadlineReady := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadlineReady) {
		if strings.Contains(lab.defaultRoutes(t), lab.primary) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	lab.bringDesktopBackup(t)
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "del", "default", "dev", lab.backup)
	lab.run(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "add", "default", "via", "10.10.2.1", "dev", lab.backup, "metric", "500")

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		routes := lab.defaultRoutes(t)
		metric := backupDefaultMetric(routes, lab.backup)
		if metric > 600 {
			assertPrimaryPreferred(t, lab, bin, sock)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	t.Fatalf("backup metric 500 was not raised above Wi-Fi metric 600 in one step:\n%s\n%s", lab.defaultRoutes(t), logs)
}

func TestDesktopDHCPRenewalUpdatesBackupGateway(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("netns E2E requires root")
	}
	bin := netshiftBin(t)
	lab := newLab(t)
	lab.primary = "wlp" + lab.primary[4:]
	lab.backup = "enp" + lab.backup[4:]
	lab.setupDesktopLaptop(t)
	defer lab.cleanup()
	lab.startBackupDHCP(t)

	cfgPath, sock := lab.writeDesktopAutoConfig(t, true)
	daemon := lab.startDaemon(t, bin, cfgPath)
	defer daemon.stop()

	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if backupDefaultMetric(lab.defaultRoutes(t), lab.backup) > 600 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if backupDefaultMetric(lab.defaultRoutes(t), lab.backup) <= 600 {
		logs, _ := os.ReadFile(lab.daemonLog)
		t.Fatalf("backup default was not installed above the primary:\n%s\n%s", lab.defaultRoutes(t), logs)
	}

	gwIf := "gb" + lab.backup[3:]
	lab.run(t, "ip", "netns", "exec", lab.bakNS, "ip", "addr", "add", "10.10.2.254/24", "dev", gwIf)
	if err := os.WriteFile(filepath.Join(lab.dir, "dhcp-gateway"), []byte("10.10.2.254\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		routes := lab.defaultRoutes(t)
		if strings.Contains(routes, "via 10.10.2.254") && strings.Contains(routes, lab.backup) {
			assertPrimaryPreferred(t, lab, bin, sock)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	logs, _ := os.ReadFile(lab.daemonLog)
	t.Fatalf("DHCP renewal did not move the backup default to the new gateway:\n%s\n%s", lab.defaultRoutes(t), logs)
}

func assertPrimaryPreferred(t *testing.T, lab *lab, bin, sock string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var routes string
	for time.Now().Before(deadline) {
		routes = lab.defaultRoutes(t)
		if backupDefaultMetric(routes, lab.backup) > 600 {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !strings.Contains(routes, lab.primary) || !strings.Contains(routes, "metric 600") {
		t.Fatalf("healthy Wi-Fi default route disappeared:\n%s", routes)
	}
	metric := backupDefaultMetric(routes, lab.backup)
	if metric <= 600 {
		t.Fatalf("backup default route missing or metric %d is not above Wi-Fi metric 600:\n%s", metric, routes)
	}
	got := lab.output(t, "ip", "netns", "exec", lab.hostNS, "ip", "route", "get", "9.9.9.9")
	if !strings.Contains(got, "dev "+lab.primary) {
		t.Fatalf("backup route beat the healthy Wi-Fi primary:\nroute get: %s\ndefaults:\n%s", got, routes)
	}
	st := mustStatus(t, lab, bin, sock)
	if st.Active != lab.primary {
		t.Fatalf("active uplink=%s, want healthy primary %s", st.Active, lab.primary)
	}
}

func (l *lab) writeDesktopAutoConfig(t *testing.T, autoDHCP bool) (string, string) {
	t.Helper()
	cfgPath := filepath.Join(l.dir, "config.yaml")
	sock := filepath.Join(l.dir, "netshift.sock")
	state := filepath.Join(l.dir, "state.json")
	writeDesktopConfig(t, cfgPath, sock, state)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := string(raw)
	if autoDHCP {
		updated = strings.Replace(updated, "auto_dhcp: false", "auto_dhcp: true", 1)
	}
	updated = strings.Replace(updated, "network_manager: disabled", "network_manager: auto", 1)
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.dir, "desktop-profile"), []byte("desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("/run/NetworkManager"); err != nil {
		if err := os.MkdirAll("/run/NetworkManager", 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return cfgPath, sock
}

func backupDefaultMetric(routes, iface string) int {
	for _, line := range strings.Split(routes, "\n") {
		if !strings.Contains(line, "dev "+iface) {
			continue
		}
		fields := strings.Fields(line)
		for i, field := range fields {
			if field == "metric" && i+1 < len(fields) {
				n := 0
				for _, ch := range fields[i+1] {
					if ch < '0' || ch > '9' {
						return 0
					}
					n = n*10 + int(ch-'0')
				}
				return n
			}
		}
	}
	return 0
}

func (l *lab) startBackupDHCP(t *testing.T) {
	t.Helper()
	gwIf := "gb" + l.backup[3:]
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "link", "set", l.backup, "up")
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "link", "set", gwIf, "up")
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "addr", "add", "10.10.2.1/24", "dev", gwIf)
	if err := os.WriteFile(filepath.Join(l.dir, "dhcp-gateway"), []byte("10.10.2.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ip", "netns", "exec", l.bakNS, "python3", "-c", dhcpServer)
	cmd.Env = append(os.Environ(), "DHCP_IFACE="+gwIf, "DHCP_DIR="+l.dir, "DHCP_LEASE=6")
	logf, err := os.Create(filepath.Join(l.dir, "dhcp-server.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start dhcp server: %v", err)
	}
	l.procs = append(l.procs, cmd)
	time.Sleep(200 * time.Millisecond)
}

const dhcpServer = `
import os, socket, struct
sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
sock.setsockopt(socket.SOL_SOCKET, socket.SO_BROADCAST, 1)
sock.setsockopt(socket.SOL_SOCKET, 25, os.environ["DHCP_IFACE"].encode())
sock.bind(("0.0.0.0", 67))
offer_ip = bytes([10, 10, 2, 2])
mask = bytes([255, 255, 255, 0])

def gateway():
    path = os.path.join(os.environ.get("DHCP_DIR", "."), "dhcp-gateway")
    try:
        text = open(path).read().strip()
    except OSError:
        text = "10.10.2.1"
    parts = [int(p) for p in text.split(".")]
    return bytes(parts)

def reply(req, kind):
    server = gateway()
    lease = int(os.environ.get("DHCP_LEASE", "600"))
    pkt = bytearray(240)
    pkt[0] = 2
    pkt[1] = 1
    pkt[2] = 6
    pkt[4:8] = req[4:8]
    pkt[10:12] = req[10:12]
    pkt[16:20] = offer_ip
    pkt[20:24] = server
    pkt[28:34] = req[28:34]
    pkt[236:240] = b"\x63\x82\x53\x63"
    opts = bytes([53, 1, kind, 54, 4]) + server + bytes([1, 4]) + mask + bytes([3, 4]) + server + bytes([51, 4]) + struct.pack("!I", lease) + bytes([255])
    return bytes(pkt) + opts

while True:
    data, _ = sock.recvfrom(1500)
    if len(data) < 240:
        continue
    kind = None
    i = 240
    while i < len(data):
        if data[i] == 255:
            break
        if data[i] == 0:
            i += 1
            continue
        if i + 1 >= len(data):
            break
        ln = data[i+1]
        if data[i] == 53 and ln >= 1:
            kind = data[i+2]
        i += 2 + ln
    if kind == 1:
        sock.sendto(reply(data, 2), ("255.255.255.255", 68))
    elif kind == 3:
        sock.sendto(reply(data, 5), ("255.255.255.255", 68))
`

func (l *lab) setupDesktopLaptop(t *testing.T) {
	t.Helper()
	for _, ns := range []string{l.hostNS, l.priNS, l.bakNS, l.inetNS} {
		l.run(t, "ip", "netns", "add", ns)
		l.run(t, "ip", "netns", "exec", ns, "ip", "link", "set", "lo", "up")
		l.run(t, "ip", "netns", "exec", ns, "sysctl", "-qw", "net.ipv4.conf.all.rp_filter=0")
		l.run(t, "ip", "netns", "exec", ns, "sysctl", "-qw", "net.ipv4.conf.default.rp_filter=0")
	}
	l.wireWAN(t, l.primary, "gp"+l.primary[3:], l.priNS, "10.211.21.20/24", "10.211.21.167/24", "pw"+l.primary[3:], "ip"+l.primary[3:], "172.16.1.1/24", "172.16.1.2/24", "10.211.21.0/24")
	// Second NIC exists but has no cable: leave it DOWN with no address.
	gwIf := "gb" + l.backup[3:]
	l.run(t, "ip", "link", "add", l.backup, "type", "veth", "peer", "name", gwIf)
	l.run(t, "ip", "link", "set", l.backup, "netns", l.hostNS)
	l.run(t, "ip", "link", "set", gwIf, "netns", l.bakNS)
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "replace", "default", "via", "10.211.21.167", "dev", l.primary, "metric", "600", "proto", "dhcp")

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

func (l *lab) bringDesktopBackup(t *testing.T) {
	t.Helper()
	gwIf := "gb" + l.backup[3:]
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "addr", "add", "10.10.2.2/24", "dev", l.backup)
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "addr", "add", "10.10.2.1/24", "dev", gwIf)
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "link", "set", l.backup, "up")
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "link", "set", gwIf, "up")
	l.run(t, "ip", "netns", "exec", l.bakNS, "sysctl", "-qw", "net.ipv4.ip_forward=1")
	l.run(t, "ip", "netns", "exec", l.hostNS, "sysctl", "-qw", "net.ipv4.conf."+l.backup+".rp_filter=0")
	l.run(t, "ip", "netns", "exec", l.bakNS, "sysctl", "-qw", "net.ipv4.conf."+gwIf+".rp_filter=0")

	gwWanIf := "bw" + l.backup[3:]
	inetIf := "ib" + l.backup[3:]
	l.run(t, "ip", "link", "add", gwWanIf, "type", "veth", "peer", "name", inetIf)
	l.run(t, "ip", "link", "set", gwWanIf, "netns", l.bakNS)
	l.run(t, "ip", "link", "set", inetIf, "netns", l.inetNS)
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "addr", "add", "172.16.2.1/24", "dev", gwWanIf)
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "addr", "add", "172.16.2.2/24", "dev", inetIf)
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "link", "set", gwWanIf, "up")
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "link", "set", inetIf, "up")
	l.run(t, "ip", "netns", "exec", l.bakNS, "ip", "route", "replace", "default", "via", "172.16.2.2")
	l.run(t, "ip", "netns", "exec", l.inetNS, "ip", "route", "replace", "10.10.2.0/24", "via", "172.16.2.1")
	// Backup has carrier and a gateway, but NetworkManager has not made it the default.
	l.run(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "replace", "default", "via", "10.10.2.1", "dev", l.backup, "metric", "700", "proto", "dhcp")
}

func (l *lab) defaultRoutes(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(l.output(t, "ip", "netns", "exec", l.hostNS, "ip", "route", "show", "default"))
}

func (l *lab) output(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeDesktopConfig(t *testing.T, path, sock, state string) {
	t.Helper()
	clean := fmt.Sprintf(`interfaces:
  primary:
    name: auto
  backup:
    name: auto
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
api:
  socket: %s
web:
  enabled: false
history:
  path: %s
  size: 50
state_file: %s
auto_dhcp: false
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
`, sock, filepath.Join(filepath.Dir(path), "history.jsonl"), state)
	if err := os.WriteFile(path, []byte(clean), 0o600); err != nil {
		t.Fatal(err)
	}
}
