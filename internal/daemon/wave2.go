package daemon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/dns"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/health"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/hooks"
	"github.com/MatanBoo/netshift/internal/prommetrics"
	"github.com/MatanBoo/netshift/internal/speedtest"
)

// syncConfiguredBackupLocked follows a user reorder that moved the configured backup.
func (d *Daemon) syncConfiguredBackupLocked() {
	chain := d.cfg.ChainNames()
	if len(chain) < 2 || strings.EqualFold(d.configuredBackup, "auto") {
		return
	}
	for _, name := range chain[:len(chain)-1] {
		if name == d.configuredBackup {
			d.configuredBackup = chain[len(chain)-1]
			return
		}
	}
}

func (d *Daemon) rebuildIfacesLocked() {
	chain := d.cfg.Chain()
	if len(chain) == 0 {
		chain = []config.InterfaceConfig{d.cfg.Interfaces.Primary, d.cfg.Interfaces.Backup}
	}
	existing := map[string]*ifaceRuntime{}
	for _, iface := range d.ifaces {
		if iface != nil {
			existing[iface.cfg.Name] = iface
		}
	}
	if d.primary != nil {
		existing[d.primary.cfg.Name] = d.primary
	}
	if d.backup != nil {
		existing[d.backup.cfg.Name] = d.backup
	}
	window := d.cfg.Probes.Window.Duration()
	next := make([]*ifaceRuntime, 0, len(chain))
	used := map[*ifaceRuntime]bool{}
	for i, cfgIface := range chain {
		role := failover.RoleForPriority(i+1, len(chain))
		var rt *ifaceRuntime
		// primary=auto and backup=auto share the name "auto". Index identity
		// keeps those roles on separate runtime objects.
		if i < len(d.ifaces) && d.ifaces[i] != nil && !used[d.ifaces[i]] {
			rt = d.ifaces[i]
		}
		if rt == nil {
			if cand := existing[cfgIface.Name]; cand != nil && !used[cand] {
				rt = cand
			}
		}
		if rt == nil {
			rt = &ifaceRuntime{
				cfg:    cfgIface,
				role:   role,
				window: health.NewWindow(window),
				ring:   health.NewRing(health.DefaultRingSize),
			}
		} else {
			liveName := rt.cfg.Name
			rt.cfg = cfgIface
			if strings.EqualFold(cfgIface.Name, "auto") && liveName != "" && !strings.EqualFold(liveName, "auto") {
				rt.cfg.Name = liveName
			}
			rt.role = role
		}
		used[rt] = true
		next = append(next, rt)
		if d.wakes == nil {
			d.wakes = map[string]chan struct{}{}
		}
		if _, ok := d.wakes[cfgIface.Name]; !ok {
			d.wakes[cfgIface.Name] = make(chan struct{}, 1)
		}
	}
	d.ifaces = next
	if len(next) > 0 {
		d.primary = next[0]
		d.backup = next[len(next)-1]
		d.primaryWake = d.wakes[d.primary.cfg.Name]
		d.backupWake = d.wakes[d.backup.cfg.Name]
	}
	live := map[string]bool{}
	for _, iface := range next {
		live[iface.cfg.Name] = true
	}
	for name := range d.wakes {
		if !live[name] {
			delete(d.wakes, name)
		}
	}
	for name := range d.slowWait {
		if !live[name] {
			delete(d.slowWait, name)
		}
	}
	for name := range d.degradedSeen {
		if !live[name] {
			delete(d.degradedSeen, name)
		}
	}
}

func (d *Daemon) snapshotsLocked(now time.Time) []failover.Snapshot {
	out := make([]failover.Snapshot, 0, len(d.ifaces))
	for _, iface := range d.ifaces {
		out = append(out, d.snapshotLocked(iface, now))
	}
	return out
}

func (d *Daemon) primaryBackupSnapsLocked(snaps []failover.Snapshot) (failover.Snapshot, failover.Snapshot) {
	var primary, backup failover.Snapshot
	if len(snaps) > 0 {
		primary = snaps[0]
		backup = snaps[len(snaps)-1]
	}
	return primary, backup
}

func (d *Daemon) ifaceByNameLocked(name string) *ifaceRuntime {
	for _, iface := range d.ifaces {
		if iface.cfg.Name == name {
			return iface
		}
	}
	return nil
}

func (d *Daemon) ifaceNamesLocked() []string {
	out := make([]string, 0, len(d.ifaces))
	for _, iface := range d.ifaces {
		if iface.cfg.Name != "" {
			out = append(out, iface.cfg.Name)
		}
	}
	if len(out) == 0 {
		return []string{d.primary.cfg.Name, d.backup.cfg.Name}
	}
	return out
}

func (d *Daemon) roleForLocked(name string) failover.Role {
	for i, iface := range d.ifaces {
		if iface.cfg.Name == name {
			return failover.RoleForPriority(i+1, len(d.ifaces))
		}
	}
	if d.backup != nil && name == d.backup.cfg.Name {
		return failover.RoleBackup
	}
	return failover.RolePrimary
}

func (d *Daemon) metricForLocked(name, active string) int {
	if name == active {
		return d.cfg.Routing.ActiveMetric
	}
	standbyIdx := 0
	for _, iface := range d.ifaces {
		if iface.cfg.Name == active {
			continue
		}
		if iface.cfg.Name == name {
			return d.cfg.Routing.StandbyMetric + standbyIdx*100
		}
		standbyIdx++
	}
	return d.cfg.Routing.StandbyMetric
}

func (d *Daemon) noteDegradedLocked(snaps []failover.Snapshot) {
	if d.degradedSeen == nil {
		d.degradedSeen = map[string]bool{}
	}
	for _, snap := range snaps {
		state := snap.Classify(d.cfg.Failover.MinSamples, d.cfg.Failover.PacketLossThreshold, d.cfg.Failover.LatencyThreshold.Duration())
		degraded := state == failover.StateDegraded
		if degraded && !d.degradedSeen[snap.Name] {
			d.degradedSeen[snap.Name] = true
			name := snap.Name
			go d.dispatchHook("degraded", name, d.engine.Active(), unstableReasonSafe(snap, d.cfg), d.engine.Active(), string(d.engine.Mode()), false)
		}
		if !degraded {
			d.degradedSeen[snap.Name] = false
		}
	}
}

func unstableReasonSafe(s failover.Snapshot, cfg config.Config) string {
	if s.LossPct > cfg.Failover.PacketLossThreshold {
		return fmt.Sprintf("%s sustained packet loss %.1f%%", s.Name, s.LossPct)
	}
	return fmt.Sprintf("%s degraded", s.Name)
}

func (d *Daemon) dispatchHook(event, from, to, reason, active, mode string, wait bool) hooks.Result {
	d.mu.Lock()
	cfg := d.cfg.Hooks
	d.mu.Unlock()
	if !cfg.IsEnabled() {
		return hooks.Result{Event: event, Error: "hooks disabled"}
	}
	command := hookCommand(cfg, event)
	if command == "" && event != "test" {
		if cfg.OnSwitch != "" && (event == "failover" || event == "failback" || event == "manual") {
			command = cfg.OnSwitch
		}
	}
	if command == "" {
		return hooks.Result{Event: event}
	}
	timeout := cfg.TimeoutDuration()
	run := func() hooks.Result {
		res := hooks.Run(context.Background(), command, hooks.Event{
			Name: event, From: from, To: to, Reason: reason, Active: active, Mode: mode,
		}, timeout)
		rec := history.HookRecord{
			Event: res.Event, Command: res.Command, ExitCode: res.ExitCode,
			DurationMs: res.DurationMs, Output: res.Output, Error: res.Error, TimedOut: res.TimedOut,
		}
		d.mu.Lock()
		d.lastHook = &rec
		d.mu.Unlock()
		if res.ExitCode != 0 || res.Error != "" {
			d.log.Warn("hook failed", "event", event, "err", res.Error, "output", res.Output)
		} else {
			d.log.Info("hook completed", "event", event, "duration_ms", res.DurationMs)
		}
		_ = d.hist.Append(history.Event{
			Time: time.Now().UTC(), From: from, To: to, Mode: mode,
			Reason: fmt.Sprintf("hook %s exit=%d duration=%dms", event, res.ExitCode, res.DurationMs),
			Hook:   &rec,
		})
		return res
	}
	if wait {
		return run()
	}
	go run()
	return hooks.Result{Event: event, Command: command}
}

func hookCommand(cfg config.HooksConfig, event string) string {
	switch event {
	case "failover", "manual":
		if cfg.OnFailover != "" {
			return cfg.OnFailover
		}
	case "failback":
		if cfg.OnFailback != "" {
			return cfg.OnFailback
		}
	case "degraded":
		return cfg.OnDegraded
	case "test":
		if cfg.OnFailover != "" {
			return cfg.OnFailover
		}
		return cfg.OnSwitch
	}
	return ""
}

func (d *Daemon) applyDNS(active string) {
	d.syncDNSAsync(active, false)
}

func (d *Daemon) restoreDNS() {
	d.dnsMu.Lock()
	defer d.dnsMu.Unlock()
	d.dnsStopping = true
	d.dnsGen++
	d.mu.Lock()
	mgr := d.dnsMgr
	d.mu.Unlock()
	if mgr == nil {
		return
	}
	if err := mgr.Restore(); err != nil {
		d.log.Debug("dns restore skipped", "err", err)
	}
}

func (d *Daemon) syncDNSAsync(active string, wait bool) {
	d.dnsMu.Lock()
	d.dnsGen++
	gen := d.dnsGen
	hook := d.dnsAsyncStartHook
	d.dnsMu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if hook != nil {
			hook()
		}
		d.syncDNSGen(active, gen)
	}()
	if wait {
		<-done
	}
}

func (d *Daemon) syncDNS(active string) {
	d.syncDNSGen(active, 0)
}

func (d *Daemon) syncDNSGen(active string, gen uint64) {
	d.dnsMu.Lock()
	defer d.dnsMu.Unlock()
	if d.dnsStopping {
		return
	}
	if gen != 0 && gen != d.dnsGen {
		return
	}
	d.mu.Lock()
	mgr := d.dnsMgr
	mode := d.cfg.DNS.Mode
	fallback := append([]string(nil), d.cfg.DNS.FallbackServers...)
	wans := d.cfg.ChainNames()
	if strings.TrimSpace(active) == "" {
		active = d.engine.Active()
	}
	d.mu.Unlock()
	if mgr == nil {
		return
	}
	st := mgr.Sync(dns.SyncRequest{
		Mode:            mode,
		Active:          active,
		WANs:            wans,
		FallbackServers: fallback,
	})
	d.mu.Lock()
	d.dnsStatus = dnsStatusFromManager(st, mode)
	d.mu.Unlock()
	if st.LastError != "" && mode != dns.ModeOff {
		d.log.Debug("dns sync", "iface", active, "backend", st.Backend, "err", st.LastError)
	}
}

func dnsStatusFromManager(st dns.Status, mode string) api.DNSStatus {
	if mode == "" {
		mode = st.Mode
	}
	servers := append([]string(nil), st.Servers...)
	if servers == nil {
		servers = []string{}
	}
	return api.DNSStatus{
		Mode:            mode,
		Backend:         st.Backend,
		ActiveInterface: st.ActiveInterface,
		Servers:         servers,
		Healthy:         st.Healthy,
		FallbackActive:  st.FallbackActive,
		LastSyncAt:      st.LastSyncAt,
		LastError:       st.LastError,
	}
}

func (d *Daemon) hooksStatusLocked() api.HooksStatus {
	h := d.cfg.Hooks
	st := api.HooksStatus{
		Enabled: h.IsEnabled(), OnFailover: h.OnFailover, OnFailback: h.OnFailback,
		OnDegraded: h.OnDegraded, OnSwitch: h.OnSwitch, Timeout: h.TimeoutDuration().String(),
	}
	if d.lastHook != nil {
		st.Last = &api.HookResult{
			Event: d.lastHook.Event, Command: d.lastHook.Command, ExitCode: d.lastHook.ExitCode,
			DurationMs: d.lastHook.DurationMs, Output: d.lastHook.Output, Error: d.lastHook.Error, TimedOut: d.lastHook.TimedOut,
		}
	}
	return st
}

func (d *Daemon) dnsStatusLocked() api.DNSStatus {
	st := d.dnsStatus
	if st.Mode == "" {
		st.Mode = d.cfg.DNS.Mode
		if st.Mode == "" {
			st.Mode = config.DNSModeAuto
		}
	}
	if st.Backend == "" && d.dnsMgr != nil {
		st.Backend = d.dnsMgr.Status().Backend
	}
	if st.Servers == nil {
		st.Servers = []string{}
	}
	if st.ActiveInterface == "" {
		st.ActiveInterface = d.engine.Active()
	}
	return st
}

func (d *Daemon) speedtestStatusLocked() api.SpeedtestResponse {
	out := api.SpeedtestResponse{Results: map[string]api.SpeedtestResult{}}
	if d.speed == nil {
		return out
	}
	out.Running = d.speed.Running()
	for name, res := range d.speed.Latest() {
		out.Results[name] = toAPISpeedtest(res)
	}
	return out
}

func (d *Daemon) integrationsStatusLocked() api.IntegrationsStatus {
	listen := ""
	if d.cfg.Web.Enabled {
		listen = d.cfg.Web.Listen
	}
	base := "http://127.0.0.1:8080"
	if listen != "" {
		base = "http://" + listen
	}
	return api.IntegrationsStatus{
		PrometheusEnabled: d.cfg.Prometheus.IsEnabled(),
		PrometheusURL:     base + "/metrics",
		HomeAssistantURL:  base + "/api/v1/integrations/homeassistant",
		HomeAssistantYAML: homeAssistantYAML(base),
	}
}

func homeAssistantYAML(base string) string {
	return fmt.Sprintf(`sensor:
  - platform: rest
    name: netshift
    resource: %s/api/v1/integrations/homeassistant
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
`, base)
}

func (d *Daemon) Interfaces() api.InterfacesResponse {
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

func (d *Daemon) ReorderInterfaces(names []string) error {
	cleaned := uniqueIfaceNames(names)
	if len(cleaned) < 2 {
		return fmt.Errorf("reorder requires at least two interfaces")
	}
	d.mu.Lock()
	current := map[string]config.InterfaceConfig{}
	for _, iface := range d.cfg.Chain() {
		current[iface.Name] = iface
	}
	if d.backup != nil {
		current[d.backup.cfg.Name] = d.backup.cfg
	}
	next := make([]config.InterfaceConfig, 0, len(cleaned))
	for _, name := range cleaned {
		cfgIface, ok := current[name]
		if !ok {
			d.mu.Unlock()
			return fmt.Errorf("unknown interface %q", name)
		}
		cfgIface.Name = name
		next = append(next, cfgIface)
	}
	d.cfg.Interfaces.Chain = next
	d.cfg.NormalizeInterfaces()
	d.syncConfiguredBackupLocked()
	d.rebuildIfacesLocked()
	d.syncEngineSettingsLocked()
	d.mu.Unlock()
	d.persistRuntimeState()
	now := time.Now()
	d.mu.Lock()
	snaps := d.snapshotsLocked(now)
	active := d.engine.Active()
	d.mu.Unlock()
	return d.applyRoutesAll(active, snaps)
}

func (d *Daemon) Hooks() api.HooksStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	h := d.cfg.Hooks
	st := api.HooksStatus{
		Enabled:    h.IsEnabled(),
		OnFailover: h.OnFailover,
		OnFailback: h.OnFailback,
		OnDegraded: h.OnDegraded,
		OnSwitch:   h.OnSwitch,
		Timeout:    h.TimeoutDuration().String(),
	}
	if d.lastHook != nil {
		st.Last = &api.HookResult{
			Event: d.lastHook.Event, Command: d.lastHook.Command, ExitCode: d.lastHook.ExitCode,
			DurationMs: d.lastHook.DurationMs, Output: d.lastHook.Output, Error: d.lastHook.Error, TimedOut: d.lastHook.TimedOut,
		}
	}
	return st
}

func (d *Daemon) UpdateHooks(req api.HooksRequest) error {
	d.mu.Lock()
	if req.Enabled != nil {
		d.cfg.Hooks.Enabled = config.BoolPtr(*req.Enabled)
	}
	if req.OnFailover != nil {
		d.cfg.Hooks.OnFailover = strings.TrimSpace(*req.OnFailover)
	}
	if req.OnFailback != nil {
		d.cfg.Hooks.OnFailback = strings.TrimSpace(*req.OnFailback)
	}
	if req.OnDegraded != nil {
		d.cfg.Hooks.OnDegraded = strings.TrimSpace(*req.OnDegraded)
	}
	if req.Timeout != nil {
		parsed, err := time.ParseDuration(strings.TrimSpace(*req.Timeout))
		if err != nil || parsed <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("timeout must be a duration such as 15s")
		}
		d.cfg.Hooks.Timeout = config.Duration(parsed)
	}
	d.mu.Unlock()
	return d.persistRuntimeState()
}

func (d *Daemon) TestHook(event string) (api.HookResult, error) {
	event = strings.ToLower(strings.TrimSpace(event))
	if event == "" {
		event = "failover"
	}
	switch event {
	case "failover", "failback", "degraded", "test", "manual":
	default:
		return api.HookResult{}, fmt.Errorf("event must be failover, failback, or degraded")
	}
	d.mu.Lock()
	active := d.engine.Active()
	mode := string(d.engine.Mode())
	d.mu.Unlock()
	res := d.dispatchHook(event, active, active, "dry-run test", active, mode, true)
	return api.HookResult{
		Event: res.Event, Command: res.Command, ExitCode: res.ExitCode,
		DurationMs: res.DurationMs, Output: res.Output, Error: res.Error, TimedOut: res.TimedOut,
	}, nil
}

func (d *Daemon) DNS() api.DNSStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dnsStatusLocked()
}

func (d *Daemon) UpdateDNS(req api.DNSRequest) error {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if mode != "" && mode != config.DNSModeAuto && mode != config.DNSModeOff {
		return fmt.Errorf("dns.mode must be auto or off")
	}
	if action != "" && action != "flush" {
		return fmt.Errorf("dns.action must be flush")
	}
	d.mu.Lock()
	if mode != "" {
		d.cfg.DNS.Mode = mode
		d.cfg.NormalizeDNS()
	}
	path := d.cfgPath
	dnsCfg := d.cfg.DNS
	active := d.engine.Active()
	d.mu.Unlock()

	if mode != "" && path != "" {
		if err := config.UpdateDNS(path, dnsCfg); err != nil {
			d.log.Warn("could not persist dns.mode to config.yaml; keeping the runtime setting", "path", path, "err", err)
		}
	}
	d.syncDNS(active)
	return d.persistRuntimeState()
}

func (d *Daemon) StartSpeedtest(iface string) (api.SpeedtestResult, error) {
	iface = strings.TrimSpace(iface)
	d.mu.Lock()
	if iface == "" {
		iface = d.engine.Active()
	}
	if d.ifaceByNameLocked(iface) == nil && iface != d.backup.cfg.Name {
		d.mu.Unlock()
		return api.SpeedtestResult{}, fmt.Errorf("unknown interface %q", iface)
	}
	warning := ""
	if d.dataCap.enabled && d.isCellularLocked(iface, string(d.roleForLocked(iface))) {
		warning = "cellular interface: speedtest is capped to a short transfer to limit data use"
		if d.dataCap.reached && !d.dataCap.override {
			d.mu.Unlock()
			return api.SpeedtestResult{}, fmt.Errorf("cellular data cap reached; speedtest blocked on %s", iface)
		}
	}
	runner := d.speed
	d.mu.Unlock()
	if runner == nil {
		d.mu.Lock()
		if d.speed == nil {
			d.speed = speedtest.New(nil)
		}
		runner = d.speed
		d.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	res, err := runner.Run(ctx, iface, warning)
	out := toAPISpeedtest(res)
	if err != nil && out.Error == "" {
		out.Error = err.Error()
	}
	return out, err
}

func (d *Daemon) SpeedtestResults() api.SpeedtestResponse {
	d.mu.Lock()
	runner := d.speed
	d.mu.Unlock()
	out := api.SpeedtestResponse{Results: map[string]api.SpeedtestResult{}}
	if runner == nil {
		return out
	}
	out.Running = runner.Running()
	for name, res := range runner.Latest() {
		out.Results[name] = toAPISpeedtest(res)
	}
	return out
}

func toAPISpeedtest(res speedtest.Result) api.SpeedtestResult {
	return api.SpeedtestResult{
		Interface: res.Interface, DownloadMbps: res.DownloadMbps, UploadMbps: res.UploadMbps,
		PingMs: res.PingMs, DownloadBytes: res.DownloadBytes, UploadBytes: res.UploadBytes,
		DurationMs: res.DurationMs, StartedAt: res.StartedAt, FinishedAt: res.FinishedAt,
		Running: res.Running, Error: res.Error, Warning: res.Warning,
	}
}

func (d *Daemon) PrometheusText() string {
	st := d.Status()
	d.mu.Lock()
	failovers := d.failoverTotal
	d.mu.Unlock()
	snap := prommetrics.Snapshot{
		Up: true, FailoverTotal: failovers, SaverEnabled: st.EcoStandby,
		CapUsed: st.DataCap.UsedBytes, CapLimit: st.DataCap.LimitBytes,
	}
	for _, iface := range st.Interfaces {
		snap.Interfaces = append(snap.Interfaces, prommetrics.Sample{
			Name: iface.Name, Up: iface.LinkUp && iface.HasIP && iface.HasGateway,
			Active: iface.Name == st.Active, LatencyMs: iface.CurrentLatencyMs, LossPct: iface.LossPct,
			RXBytes: iface.RXBytes, TXBytes: iface.TXBytes,
		})
	}
	return prommetrics.Render(snap)
}

func (d *Daemon) PrometheusEnabled() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg.Prometheus.IsEnabled()
}

func (d *Daemon) HomeAssistant() api.HomeAssistantStatus {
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

func (d *Daemon) Integrations() api.IntegrationsStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.integrationsStatusLocked()
}
