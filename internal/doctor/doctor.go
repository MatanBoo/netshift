package doctor

import (
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/rpfilter"
)

const (
	Pass = "PASS"
	Warn = "WARN"
	Fail = "FAIL"
)

// Check is one diagnostic result.
type Check struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

// Report is the full doctor output.
type Report struct {
	OK     bool    `json:"ok"`
	Passed int     `json:"passed"`
	Warned int     `json:"warned"`
	Failed int     `json:"failed"`
	Checks []Check `json:"checks"`
}

// Input is everything doctor needs. Status may be empty when the daemon is down.
type Input struct {
	ConfigPath      string
	SocketPath      string
	DaemonReachable bool
	DaemonError     string
	Status          api.Status
	RPFilter        rpfilter.Status
	Firewall        FirewallReport
	Stat            func(string) (os.FileInfo, error)
}

// Run executes the read-only diagnostic checks.
func Run(in Input) Report {
	if in.Stat == nil {
		in.Stat = os.Stat
	}
	checks := []Check{
		checkDaemon(in),
		checkWANs(in),
		checkRPFilter(in),
		checkFirewall(in),
		checkVPN(in),
		checkDNS(in),
		checkNetmgr(in),
		checkConntrack(in),
		checkIPv6(in),
		checkRecovery(in),
	}
	rep := Report{Checks: checks, OK: true}
	for _, c := range checks {
		switch c.Status {
		case Fail:
			rep.Failed++
			rep.OK = false
		case Warn:
			rep.Warned++
		default:
			rep.Passed++
		}
	}
	return rep
}

func checkDaemon(in Input) Check {
	c := Check{ID: "daemon", Name: "Daemon, socket, and config"}
	var notes []string
	fail := false
	warn := false

	cfgPath := strings.TrimSpace(in.ConfigPath)
	if cfgPath == "" {
		cfgPath = "/etc/netshift/config.yaml"
	}
	info, err := in.Stat(cfgPath)
	if err != nil {
		fail = true
		notes = append(notes, fmt.Sprintf("config %s is missing (%v)", cfgPath, err))
		c.Hint = "Create the file with netshift init --output " + cfgPath + " and chmod 0600."
	} else {
		perm := info.Mode().Perm()
		if perm != 0o600 {
			fail = true
			notes = append(notes, fmt.Sprintf("config permissions are %04o, want 0600", perm))
			c.Hint = "chmod 0600 " + cfgPath
		} else {
			notes = append(notes, "config permissions are 0600")
		}
	}

	sock := strings.TrimSpace(in.SocketPath)
	if sock == "" {
		sock = "/run/netshift/netshift.sock"
	}
	if in.DaemonReachable {
		notes = append(notes, "daemon is reachable on "+sock)
	} else {
		fail = true
		msg := "daemon is not reachable on " + sock
		if in.DaemonError != "" {
			msg += ": " + in.DaemonError
		}
		notes = append(notes, msg)
		if c.Hint == "" {
			c.Hint = "Start the service with systemctl start netshift, or run netshift daemon --config " + cfgPath
		}
	}

	c.Detail = strings.Join(notes, "; ")
	switch {
	case fail:
		c.Status = Fail
	case warn:
		c.Status = Warn
	default:
		c.Status = Pass
	}
	return c
}

func checkWANs(in Input) Check {
	c := Check{ID: "wan", Name: "Managed WAN interfaces"}
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "skipped live WAN health because the daemon is not reachable"
		c.Hint = "Start netshift and re-run doctor to inspect link, IP, gateway, and probe health."
		return c
	}
	ifaces := in.Status.Interfaces
	if len(ifaces) == 0 {
		c.Status = Fail
		c.Detail = "daemon reported no managed WAN interfaces"
		c.Hint = "Set interfaces.primary.name and interfaces.backup.name in config.yaml."
		return c
	}
	var bad, weak []string
	active := in.Status.Active
	missingStandby := false
	probeHint := ""
	for _, iface := range ifaces {
		label := iface.Name
		if !iface.LinkUp || !iface.HasIP || !iface.HasGateway {
			item := label + " (link/IP/gateway incomplete)"
			if iface.Name == active {
				bad = append(bad, item)
			} else {
				weak = append(weak, item)
				missingStandby = true
			}
			continue
		}
		state := strings.ToLower(iface.State)
		if state == "down" || state == "degraded" {
			item := label + " state=" + iface.State
			if iface.Name == active {
				bad = append(bad, item)
			} else {
				weak = append(weak, item)
				probeHint = fmt.Sprintf("%s is up with IP and gateway but upstream probes are failing (loss_pct=%.0f)", label, iface.LossPct)
			}
		}
	}
	if len(bad) > 0 {
		c.Status = Fail
		c.Detail = "active WAN is not healthy: " + strings.Join(bad, ", ")
		c.Hint = "Check cabling, DHCP, and the gateway on the active interface, then run netshift status."
		return c
	}
	if len(weak) > 0 {
		c.Status = Warn
		c.Detail = "standby WAN needs attention: " + strings.Join(weak, ", ")
		if missingStandby {
			c.Hint = "Bring the backup link up and confirm it has an IPv4 address and gateway."
		} else {
			c.Hint = probeHint
		}
		return c
	}
	c.Status = Pass
	c.Detail = fmt.Sprintf("%d managed WAN interfaces are up with IP and gateway", len(ifaces))
	return c
}

func checkRPFilter(in Input) Check {
	c := Check{ID: "rp_filter", Name: "Reverse path filtering"}
	st := in.RPFilter
	if st.LastError != "" && len(st.Interfaces) == 0 && st.All == 0 {
		c.Status = Warn
		c.Detail = st.LastError
		c.Hint = "Run doctor as root or grant the daemon write access to /proc/sys/net/ipv4/conf/*/rp_filter."
		return c
	}
	var strict []string
	for _, iface := range st.Interfaces {
		if iface.Effective == rpfilter.Strict {
			strict = append(strict, fmt.Sprintf("%s effective=%d (iface=%d all=%d)", iface.Name, iface.Effective, iface.Value, st.All))
		}
	}
	if len(strict) > 0 {
		c.Status = Fail
		c.Detail = "strict rp_filter=1 on " + strings.Join(strict, "; ")
		c.Hint = "Set net.ipv4.conf.all.rp_filter=2 and net.ipv4.conf.<wan>.rp_filter=2. netshift never disables filtering (never writes 0). Or set rp_filter.mode: auto so the daemon loosens strict mode."
		return c
	}
	if st.LastError != "" {
		c.Status = Warn
		c.Detail = st.LastError
		c.Hint = "Auto mode could not write /proc/sys. Dual-WAN return traffic may still be dropped if filtering stays strict."
		return c
	}
	c.Status = Pass
	if len(st.Interfaces) == 0 {
		c.Detail = fmt.Sprintf("all=%d; no managed WAN rp_filter values were read", st.All)
		return c
	}
	parts := make([]string, 0, len(st.Interfaces))
	for _, iface := range st.Interfaces {
		parts = append(parts, fmt.Sprintf("%s value=%d effective=%d", iface.Name, iface.Value, iface.Effective))
	}
	c.Detail = fmt.Sprintf("mode=%s all=%d; %s", emptyAuto(st.Mode), st.All, strings.Join(parts, ", "))
	return c
}

func checkFirewall(in Input) Check {
	c := Check{ID: "firewall", Name: "Firewall"}
	fw := in.Firewall
	listen := strings.TrimSpace(in.Status.WebListen)
	exposed, port := webExposed(listen)
	if len(fw.Active) == 0 {
		c.Status = Pass
		if len(fw.Details) == 0 {
			c.Detail = "no active ufw, firewalld, nftables, or iptables policy detected"
		} else {
			c.Detail = strings.Join(fw.Details, "; ")
		}
		return c
	}
	c.Detail = "active: " + strings.Join(fw.Active, ", ")
	if len(fw.Details) > 0 {
		c.Detail += " (" + strings.Join(fw.Details, "; ") + ")"
	}
	if exposed {
		c.Status = Warn
		c.Hint = fmt.Sprintf("Web UI listens on %s. Allow TCP port %s through %s if phones or other LAN clients should reach the dashboard.", listen, port, strings.Join(fw.Active, "/"))
		return c
	}
	c.Status = Pass
	return c
}

func checkVPN(in Input) Check {
	c := Check{ID: "vpn", Name: "VPN compatibility"}
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "skipped live VPN status because the daemon is not reachable"
		return c
	}
	vpn := in.Status.VPN
	mode := emptyAuto(vpn.Mode)
	if len(vpn.Interfaces) == 0 {
		c.Status = Pass
		c.Detail = "mode=" + mode + "; no VPN tunnels detected"
		return c
	}
	names := make([]string, 0, len(vpn.Interfaces))
	for _, iface := range vpn.Interfaces {
		names = append(names, iface.Name+"/"+iface.Kind)
	}
	c.Status = Pass
	c.Detail = "mode=" + mode + "; tunnels: " + strings.Join(names, ", ")
	if vpn.PauseECMP {
		c.Detail += "; ECMP paused for VPN protection"
	}
	return c
}

func checkDNS(in Input) Check {
	c := Check{ID: "dns", Name: "DNS failover"}
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "skipped live DNS status because the daemon is not reachable"
		return c
	}
	dns := in.Status.DNS
	mode := emptyAuto(dns.Mode)
	if mode == "off" {
		c.Status = Pass
		c.Detail = "dns.mode is off; host resolver is left untouched"
		return c
	}
	if dns.LastError != "" {
		c.Status = Warn
		c.Detail = dns.LastError
		c.Hint = "Check systemd-resolved or /etc/resolv.conf, or set dns.mode: off if another tool owns DNS."
		return c
	}
	if !dns.Healthy && dns.Backend != "" && dns.Backend != "none" {
		c.Status = Warn
		c.Detail = "DNS backend " + dns.Backend + " is not healthy"
		c.Hint = "Run netshift dns status and confirm the active WAN resolvers answer probes."
		return c
	}
	c.Status = Pass
	c.Detail = fmt.Sprintf("mode=%s backend=%s healthy=%v", mode, emptyDash(dns.Backend), dns.Healthy || dns.Backend == "")
	return c
}

func checkNetmgr(in Input) Check {
	c := Check{ID: "netmgr", Name: "Network manager coexistence"}
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "skipped live network-manager status because the daemon is not reachable"
		return c
	}
	nm := in.Status.NetworkManager
	managers := nm.DetectedManagers
	if len(managers) == 0 && nm.Detected {
		managers = []string{"NetworkManager"}
	}
	mode := nm.Mode
	if mode == "" {
		mode = "auto"
	}
	if len(managers) == 0 {
		c.Status = Pass
		c.Detail = "mode=" + mode + "; no NetworkManager, systemd-networkd, netplan, or dhcpcd detected"
		return c
	}
	c.Status = Pass
	c.Detail = "mode=" + mode + "; detected " + strings.Join(managers, ", ")
	if mode == "disabled" {
		c.Status = Warn
		c.Hint = "network_manager is disabled while a host manager is present. Auto-DHCP may fight the OS on backup links."
	}
	return c
}

func checkConntrack(in Input) Check {
	c := Check{ID: "conntrack", Name: "Docker / VM and conntrack"}
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "skipped live conntrack status because the daemon is not reachable"
		return c
	}
	ct := in.Status.Conntrack
	mode := emptyAuto(ct.Mode)
	bridges := ct.DetectedBridges
	if ct.LastError != "" {
		c.Status = Warn
		c.Detail = ct.LastError
		c.Hint = "Install the conntrack tool if you want targeted NAT cleanup after failover."
		return c
	}
	if mode != "off" && !ct.Available && len(bridges) > 0 {
		c.Status = Warn
		c.Detail = "container bridges detected (" + strings.Join(bridges, ", ") + ") but conntrack is unavailable"
		c.Hint = "Install conntrack so failover can delete NAT entries pinned to the old WAN IP."
		return c
	}
	c.Status = Pass
	if len(bridges) == 0 {
		c.Detail = "mode=" + mode + "; no Docker/Podman/VM bridges detected"
	} else {
		c.Detail = "mode=" + mode + "; bridges " + strings.Join(bridges, ", ")
	}
	return c
}

func checkIPv6(in Input) Check {
	c := Check{ID: "ipv6", Name: "IPv6 failover"}
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "skipped live IPv6 status because the daemon is not reachable"
		return c
	}
	v6 := in.Status.IPv6
	mode := emptyAuto(v6.Mode)
	if mode == "off" {
		c.Status = Pass
		c.Detail = "ipv6.mode is off; IPv6 routes are left untouched"
		return c
	}
	if !v6.Available {
		c.Status = Pass
		c.Detail = "mode=" + mode + "; no IPv6 default routes on this host"
		return c
	}
	c.Status = Pass
	c.Detail = fmt.Sprintf("mode=%s; %d WAN IPv6 entries", mode, len(v6.Interfaces))
	return c
}

func checkRecovery(in Input) Check {
	c := Check{ID: "recovery", Name: "USB / modem auto-recovery"}
	st := in.Status.Recovery
	if !in.DaemonReachable {
		c.Status = Warn
		c.Detail = "daemon is down; recovery readiness cannot be confirmed"
		c.Hint = "Start netshift, then re-run doctor to confirm bounce and USB reset permissions."
		return c
	}
	notes := []string{}
	if st.Enabled {
		notes = append(notes, "enabled")
	} else {
		notes = append(notes, "disabled")
	}
	if st.Scope != "" {
		notes = append(notes, "scope="+st.Scope)
	}
	if st.After != "" {
		notes = append(notes, "after="+st.After)
	}
	usbReady := false
	usbDenied := false
	for _, link := range st.Links {
		if !link.USB {
			continue
		}
		usbReady = true
		if strings.Contains(strings.ToLower(link.LastResult+" "+link.Reason), "permission") {
			usbDenied = true
		}
	}
	if usbDenied {
		c.Status = Warn
		notes = append(notes, "USB reset was denied")
		c.Hint = "Soft bounce still works with CAP_NET_ADMIN. USB reset needs access to /dev/bus/usb or the sysfs authorized flag; the packaged service keeps PrivateDevices=true."
		c.Detail = strings.Join(notes, "; ")
		return c
	}
	if st.Enabled && !usbReady && len(st.Links) > 0 {
		notes = append(notes, "no USB/modem WAN currently detected")
	}
	c.Status = Pass
	c.Detail = strings.Join(notes, "; ")
	if c.Detail == "" {
		c.Detail = "auto-recovery status is available"
	}
	return c
}

func webExposed(listen string) (bool, string) {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		return false, ""
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return false, ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		return true, port
	}
	ip := net.ParseIP(host)
	if ip != nil && !ip.IsLoopback() {
		return true, port
	}
	return false, port
}

func emptyAuto(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return "auto"
	}
	return mode
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// ExitCode is 0 when no FAIL checks exist.
func ExitCode(rep Report) int {
	if rep.Failed > 0 {
		return 1
	}
	return 0
}
