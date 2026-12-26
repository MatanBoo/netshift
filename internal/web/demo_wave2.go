package web

import (
	"fmt"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
)

func (d *DemoController) demoRoleLocked(name string) string {
	for i, n := range d.chain {
		if n == name {
			if i == 0 {
				return "primary"
			}
			if i == len(d.chain)-1 {
				return "backup"
			}
			return "standby"
		}
	}
	return "standby"
}

func (d *DemoController) resolveDemoTargetLocked(target string) string {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "", "primary":
		if len(d.chain) > 0 {
			return d.chain[0]
		}
		return "eth0"
	case "backup":
		if len(d.chain) > 0 {
			return d.chain[len(d.chain)-1]
		}
		return "usb0"
	}
	for _, name := range d.chain {
		if name == target {
			return name
		}
	}
	return d.chain[0]
}

func (d *DemoController) demoInterfacesLocked() []api.InterfaceStatus {
	byName := map[string]api.InterfaceStatus{
		"eth0":  demoIface("eth0", d.demoRoleLocked("eth0"), "192.168.1.24", "192.168.1.1", d.primary, 1.2),
		"wlan0": demoIface("wlan0", d.demoRoleLocked("wlan0"), "192.168.1.88", "192.168.1.1", d.wlan, 2.4),
		"usb0":  demoIface("usb0", d.demoRoleLocked("usb0"), "192.168.42.18", "192.168.42.129", d.backup, 4.8),
	}
	out := make([]api.InterfaceStatus, 0, len(d.chain))
	activeMetric := 100
	standby := 0
	for i, name := range d.chain {
		st := byName[name]
		st.Priority = i + 1
		st.Role = d.demoRoleLocked(name)
		st.DNS = []string{"1.1.1.1", "8.8.8.8"}
		if name == d.active {
			st.Metric = activeMetric
		} else {
			st.Metric = 500 + standby*100
			standby++
		}
		if name == "usb0" {
			st.Manager = "none"
		} else {
			st.Manager = "networkmanager"
		}
		switch name {
		case "eth0":
			st.RXBytes, st.TXBytes = d.primaryRX, d.primaryTX
		case "wlan0":
			st.RXBytes, st.TXBytes = d.wlanRX, d.wlanTX
		case "usb0":
			st.RXBytes, st.TXBytes = d.backupRX, d.backupTX
			st.Cellular = true
		}
		st.TotalBytes = st.RXBytes + st.TXBytes
		v6 := d.ipv6StatusLocked()
		for _, iface := range v6.Interfaces {
			if iface.Name != name {
				continue
			}
			st.IPv6Address = iface.Address
			st.IPv6Gateway = iface.Gateway
			st.IPv6Default = iface.DefaultActive
			st.IPv6Suppressed = iface.Suppressed
		}
		out = append(out, st)
	}
	return out
}

func (d *DemoController) Interfaces() api.InterfacesResponse {
	st := d.Status()
	out := api.InterfacesResponse{Active: st.Active, Mode: st.Mode}
	for _, iface := range st.Interfaces {
		out.Chain = append(out.Chain, iface.Name)
		out.Interfaces = append(out.Interfaces, api.InterfacePriority{
			Name: iface.Name, Priority: iface.Priority, Role: iface.Role, State: iface.State,
			Metric: iface.Metric, Latency: iface.CurrentLatency, LossPct: iface.LossPct,
			Active: iface.Name == st.Active,
		})
	}
	return out
}

func (d *DemoController) ReorderInterfaces(names []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(names) < 2 {
		return fmt.Errorf("reorder requires at least two interfaces")
	}
	known := map[string]bool{}
	for _, name := range d.chain {
		known[name] = true
	}
	next := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		if !known[name] {
			return fmt.Errorf("unknown interface %q", name)
		}
		seen[name] = true
		next = append(next, name)
	}
	if len(next) != len(d.chain) {
		return fmt.Errorf("reorder must include every configured interface")
	}
	d.chain = next
	return nil
}

func (d *DemoController) Hooks() api.HooksStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hooks
}

func (d *DemoController) UpdateHooks(req api.HooksRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.Enabled != nil {
		d.hooks.Enabled = *req.Enabled
	}
	if req.OnFailover != nil {
		d.hooks.OnFailover = strings.TrimSpace(*req.OnFailover)
	}
	if req.OnFailback != nil {
		d.hooks.OnFailback = strings.TrimSpace(*req.OnFailback)
	}
	if req.OnDegraded != nil {
		d.hooks.OnDegraded = strings.TrimSpace(*req.OnDegraded)
	}
	if req.Timeout != nil {
		d.hooks.Timeout = strings.TrimSpace(*req.Timeout)
	}
	return nil
}

func (d *DemoController) TestHook(event string) (api.HookResult, error) {
	event = strings.ToLower(strings.TrimSpace(event))
	if event == "" {
		event = "failover"
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	res := api.HookResult{Event: event, Command: d.hooks.OnFailover, ExitCode: 0, DurationMs: 12, Output: "dry-run ok"}
	d.hooks.Last = &res
	return res, nil
}

func (d *DemoController) dnsStatusLocked() api.DNSStatus {
	mode := d.dnsMode
	if mode == "" {
		mode = "auto"
	}
	servers := []string{"1.1.1.1", "8.8.8.8"}
	if d.active == "usb0" {
		servers = []string{"1.1.1.1", "9.9.9.9"}
	}
	return api.DNSStatus{
		Mode:            mode,
		Backend:         "systemd-resolved",
		ActiveInterface: d.active,
		Servers:         servers,
		Healthy:         true,
		FallbackActive:  d.dnsFallback && mode != "off",
		LastSyncAt:      time.Now().UTC(),
	}
}

func (d *DemoController) DNS() api.DNSStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dnsStatusLocked()
}

func (d *DemoController) UpdateDNS(req api.DNSRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "" {
		if mode != "auto" && mode != "off" {
			return fmt.Errorf("dns.mode must be auto or off")
		}
		d.dnsMode = mode
	}
	if strings.EqualFold(strings.TrimSpace(req.Action), "flush") {
		d.dnsFlushed = true
		d.dnsFallback = d.active != "eth0" && d.dnsMode != "off"
	}
	if d.dnsMode == "off" {
		d.dnsFallback = false
	}
	return nil
}

func (d *DemoController) conntrackStatusLocked() api.ConntrackStatus {
	mode := d.ctMode
	if mode == "" {
		mode = "auto"
	}
	st := api.ConntrackStatus{
		Mode:            mode,
		Available:       true,
		DetectedBridges: []string{"docker0", "br-demo"},
	}
	if d.ctFlushed {
		now := time.Now().UTC()
		st.LastFlushAt = &now
		st.LastFlushIP = d.ctLastIP
		st.LastFlushedCount = d.ctLastCount
	}
	return st
}

func (d *DemoController) Conntrack() api.ConntrackStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.conntrackStatusLocked()
}

func (d *DemoController) UpdateConntrack(req api.ConntrackRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "" {
		if mode != "auto" && mode != "off" {
			return fmt.Errorf("conntrack.mode must be auto or off")
		}
		d.ctMode = mode
	}
	if strings.EqualFold(strings.TrimSpace(req.Action), "flush") {
		d.ctFlushed = true
		d.ctLastIP = "192.168.1.10"
		d.ctLastCount = 0
	}
	return nil
}

func (d *DemoController) ipv6StatusLocked() api.IPv6Status {
	mode := d.ipv6Mode
	if mode == "" {
		mode = "auto"
	}
	activeHasV6 := d.active != "usb0"
	suppress := mode == "auto" && !activeHasV6
	ifaces := []api.IPv6InterfaceStatus{
		{Name: "eth0", Address: "2001:db8:1::24", Gateway: "fe80::1", DefaultActive: !suppress, Suppressed: suppress, Metric: demoIPv6Metric(d, "eth0")},
		{Name: "wlan0", Address: "2001:db8:1::88", Gateway: "fe80::1", DefaultActive: !suppress, Suppressed: suppress, Metric: demoIPv6Metric(d, "wlan0")},
		{Name: "usb0"},
	}
	return api.IPv6Status{Mode: mode, Available: true, Interfaces: ifaces}
}

func demoIPv6Metric(d *DemoController, name string) int {
	if name == d.active {
		return 100
	}
	return 500
}

func (d *DemoController) IPv6() api.IPv6Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ipv6StatusLocked()
}

func (d *DemoController) rpfilterStatusLocked() api.RPFilterStatus {
	mode := d.rpMode
	if mode == "" {
		mode = "auto"
	}
	return api.RPFilterStatus{
		Mode:    mode,
		All:     2,
		Healthy: true,
		Interfaces: []api.RPFilterInterface{
			{Name: "eth0", Value: 2, Effective: 2, Adjusted: true},
			{Name: "wlan0", Value: 2, Effective: 2, Adjusted: true},
			{Name: "usb0", Value: 2, Effective: 2},
		},
	}
}

func (d *DemoController) RPFilter() api.RPFilterStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rpfilterStatusLocked()
}

func (d *DemoController) recoveryStatusLocked() api.RecoveryStatus {
	st := d.recovery
	if st.After == "" {
		st.Enabled = true
		st.After = "30s"
		st.Cooldown = "120s"
		st.MaxAttempts = 5
		st.Scope = "usb"
	}
	if st.Links == nil {
		st.Links = []api.RecoveryLinkStatus{}
	}
	if st.Events == nil {
		st.Events = []api.RecoveryEvent{}
	}
	return st
}

func (d *DemoController) Recovery() api.RecoveryStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.recoveryStatusLocked()
}

func (d *DemoController) UpdateRecovery(req api.RecoveryRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.Enabled != nil {
		d.recovery.Enabled = *req.Enabled
	}
	if req.After != nil {
		d.recovery.After = *req.After
	}
	if req.Cooldown != nil {
		d.recovery.Cooldown = *req.Cooldown
	}
	if req.MaxAttempts != nil {
		d.recovery.MaxAttempts = *req.MaxAttempts
	}
	if req.Scope != nil {
		d.recovery.Scope = *req.Scope
	}
	if req.HookCommand != nil {
		d.recovery.HookCommand = *req.HookCommand
	}
	if req.Interfaces != nil {
		d.recovery.Interfaces = append([]string(nil), (*req.Interfaces)...)
	}
	if strings.TrimSpace(req.Trigger) != "" {
		d.recovery.Events = append(d.recovery.Events, api.RecoveryEvent{
			Time: time.Now().UTC(), Iface: req.Trigger, Step: "bounce", Result: "ok", Manual: true,
		})
	}
	return nil
}

func (d *DemoController) UpdateRPFilter(req api.RPFilterRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		return fmt.Errorf("mode is required")
	}
	if mode != "auto" && mode != "off" {
		return fmt.Errorf("rp_filter.mode must be auto or off")
	}
	d.rpMode = mode
	return nil
}

func (d *DemoController) Doctor() api.DoctorReport {
	d.mu.Lock()
	defer d.mu.Unlock()
	return api.DoctorReport{
		OK: true, Passed: 8, Warned: 1,
		Checks: []api.DoctorCheck{
			{ID: "daemon", Name: "Daemon, socket, and config", Status: "PASS", Detail: "demo daemon is reachable"},
			{ID: "wan", Name: "Managed WAN interfaces", Status: "PASS", Detail: "demo WANs are healthy"},
			{ID: "rp_filter", Name: "Reverse path filtering", Status: "PASS", Detail: "effective rp_filter is loose (2)"},
			{ID: "firewall", Name: "Firewall", Status: "WARN", Detail: "demo ufw is active", Hint: "Allow the Web UI port if the dashboard is exposed."},
			{ID: "vpn", Name: "VPN compatibility", Status: "PASS", Detail: "no VPN tunnels detected"},
			{ID: "dns", Name: "DNS failover", Status: "PASS", Detail: "dns.mode is auto"},
			{ID: "netmgr", Name: "Network manager coexistence", Status: "PASS", Detail: "NetworkManager detected"},
			{ID: "conntrack", Name: "Docker / VM and conntrack", Status: "PASS", Detail: "no container bridges detected"},
			{ID: "ipv6", Name: "IPv6 failover", Status: "PASS", Detail: "dual-stack demo routes"},
			{ID: "recovery", Name: "USB / modem auto-recovery", Status: "PASS", Detail: "auto-recovery is enabled"},
		},
	}
}

func (d *DemoController) UpdateIPv6(req api.IPv6Request) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		return fmt.Errorf("mode is required")
	}
	if mode != "auto" && mode != "off" {
		return fmt.Errorf("ipv6.mode must be auto or off")
	}
	d.ipv6Mode = mode
	return nil
}

func (d *DemoController) StartSpeedtest(iface string) (api.SpeedtestResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if iface == "" {
		iface = d.active
	}
	found := false
	for _, name := range d.chain {
		if name == iface {
			found = true
			break
		}
	}
	if !found {
		return api.SpeedtestResult{}, fmt.Errorf("unknown interface %q", iface)
	}
	now := time.Now().UTC()
	res := api.SpeedtestResult{
		Interface: iface, DownloadMbps: 86.4, UploadMbps: 22.1, PingMs: 18.2,
		DownloadBytes: 12 << 20, UploadBytes: 4 << 20, DurationMs: 8200,
		StartedAt: now.Add(-8 * time.Second), FinishedAt: now,
	}
	if iface == "usb0" {
		res.DownloadMbps, res.UploadMbps, res.PingMs = 18.6, 7.4, 46.0
		res.Warning = "cellular interface: speedtest is capped to a short transfer to limit data use"
	}
	if d.speed.Results == nil {
		d.speed.Results = map[string]api.SpeedtestResult{}
	}
	d.speed.Results[iface] = res
	return res, nil
}

func (d *DemoController) SpeedtestResults() api.SpeedtestResponse {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := api.SpeedtestResponse{Running: d.speed.Running, Results: map[string]api.SpeedtestResult{}}
	for k, v := range d.speed.Results {
		out.Results[k] = v
	}
	return out
}

func (d *DemoController) PrometheusText() string {
	st := d.Status()
	var b strings.Builder
	b.WriteString("# HELP netshift_up 1 if the netshift daemon is running\n# TYPE netshift_up gauge\nnetshift_up 1\n")
	fmt.Fprintf(&b, "# HELP netshift_failover_total Total automatic and manual WAN switches\n# TYPE netshift_failover_total counter\nnetshift_failover_total 2\n")
	saver := 0
	if st.EcoStandby {
		saver = 1
	}
	fmt.Fprintf(&b, "# HELP netshift_cellular_saver_enabled 1 if Cellular Saver is enabled\n# TYPE netshift_cellular_saver_enabled gauge\nnetshift_cellular_saver_enabled %d\n", saver)
	fmt.Fprintf(&b, "# HELP netshift_data_cap_used_bytes Cellular data-cap bytes used\n# TYPE netshift_data_cap_used_bytes gauge\nnetshift_data_cap_used_bytes %d\n", st.DataCap.UsedBytes)
	fmt.Fprintf(&b, "# HELP netshift_data_cap_limit_bytes Cellular data-cap limit in bytes\n# TYPE netshift_data_cap_limit_bytes gauge\nnetshift_data_cap_limit_bytes %d\n", st.DataCap.LimitBytes)
	for _, iface := range st.Interfaces {
		up, active := 0, 0
		if iface.LinkUp {
			up = 1
		}
		if iface.Name == st.Active {
			active = 1
		}
		fmt.Fprintf(&b, "netshift_interface_up{interface=%q} %d\n", iface.Name, up)
		fmt.Fprintf(&b, "netshift_interface_active{interface=%q} %d\n", iface.Name, active)
		fmt.Fprintf(&b, "netshift_interface_latency_ms{interface=%q} %g\n", iface.Name, iface.CurrentLatencyMs)
		fmt.Fprintf(&b, "netshift_interface_packet_loss_percent{interface=%q} %g\n", iface.Name, iface.LossPct)
		fmt.Fprintf(&b, "netshift_interface_rx_bytes_total{interface=%q} %d\n", iface.Name, iface.RXBytes)
		fmt.Fprintf(&b, "netshift_interface_tx_bytes_total{interface=%q} %d\n", iface.Name, iface.TXBytes)
	}
	return b.String()
}

func (d *DemoController) PrometheusEnabled() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.prometheusOn
}

func (d *DemoController) HomeAssistant() api.HomeAssistantStatus {
	st := d.Status()
	out := api.HomeAssistantStatus{
		Active: st.Active, Mode: st.Mode, ActiveRole: st.ActiveRole,
		CellularSaver: st.EcoStandby, DataCapEnabled: st.DataCap.Enabled,
		DataCapReached: st.DataCap.Reached, DataCapUsedPercent: st.DataCap.UsedPercent,
		UptimeSeconds: st.UptimeSec,
	}
	if st.LastSwitch != nil {
		out.LastFailover = st.LastSwitch.Time.UTC().Format(time.RFC3339)
		out.LastFailoverFrom = st.LastSwitch.From
		out.LastFailoverTo = st.LastSwitch.To
		out.LastFailoverReason = st.LastSwitch.Reason
	}
	for _, iface := range st.Interfaces {
		out.Interfaces = append(out.Interfaces, api.HomeAssistantInterface{
			Name: iface.Name, Role: iface.Role, Priority: iface.Priority, State: iface.State,
			LatencyMs: iface.CurrentLatencyMs, LossPct: iface.LossPct, Active: iface.Name == st.Active,
			RXBytes: iface.RXBytes, TXBytes: iface.TXBytes,
		})
	}
	return out
}

func (d *DemoController) Integrations() api.IntegrationsStatus {
	base := "http://127.0.0.1:8080"
	return api.IntegrationsStatus{
		PrometheusEnabled: d.prometheusOn,
		PrometheusURL:     base + "/metrics",
		HomeAssistantURL:  base + "/api/v1/integrations/homeassistant",
		HomeAssistantYAML: `sensor:
  - platform: rest
    name: netshift
    resource: http://127.0.0.1:8080/api/v1/integrations/homeassistant
    value_template: "{{ value_json.active }}"
    json_attributes:
      - mode
      - active_role
      - cellular_saver
      - data_cap_enabled
      - data_cap_reached
      - data_cap_used_percent
      - last_failover
      - interfaces
    scan_interval: 15
`,
	}
}
