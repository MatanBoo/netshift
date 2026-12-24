package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/health"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/metrics"
	"github.com/MatanBoo/netshift/internal/notify"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/tether"
	"github.com/MatanBoo/netshift/internal/usage"
	"github.com/MatanBoo/netshift/internal/web"
)

type ifaceRuntime struct {
	cfg      config.InterfaceConfig
	role     failover.Role
	window   *health.Window
	ring     *health.Ring
	link     probe.LinkStatus
	stats    health.Stats
	linkInit bool
}

// Daemon owns probing, failover decisions, routing, history, and the control API.
type Daemon struct {
	cfg     config.Config
	log     *slog.Logger
	checker probe.LinkChecker
	prober  probe.Prober
	routes  route.Manager
	engine  *failover.Engine
	hist    *history.Log

	mu        sync.Mutex
	startedAt time.Time
	primary   *ifaceRuntime
	backup    *ifaceRuntime
	notify    *notify.Manager
	cfgPath   string

	autoDHCP         bool
	ecoStandby       bool
	configuredBackup string
	liveBackup       string
	detector         tether.Detector
	maintainer       *dhcp.Maintainer
	primaryWake      chan struct{}
	backupWake       chan struct{}
	primarySlowWait  bool
	backupSlowWait   bool

	usage            *usage.Tracker
	usageReader      usage.Reader
	metrics          *metrics.Store
	dataCap          dataCapRuntime
	test             failoverTestRuntime
	authEnabled      bool
	passwordHash     string
	sessions         map[string]time.Time
	lastUsagePersist time.Time
}

func New(cfg config.Config, log *slog.Logger, checker probe.LinkChecker, prober probe.Prober, routes route.Manager) *Daemon {
	if log == nil {
		log = slog.Default()
	}
	primary, backup := cfg.InterfaceNames()
	d := &Daemon{
		cfg:     cfg,
		log:     log,
		checker: checker,
		prober:  prober,
		routes:  routes,
		engine: failover.New(failover.Settings{
			PrimaryName:      primary,
			BackupName:       backup,
			MinSamples:       cfg.Failover.MinSamples,
			LossThreshold:    cfg.Failover.PacketLossThreshold,
			LatencyThreshold: cfg.Failover.LatencyThreshold.Duration(),
			Cooldown:         cfg.Failover.Cooldown.Duration(),
			RecoveryWindow:   cfg.Failover.RecoveryWindow.Duration(),
		}),
		hist:   history.New(cfg.History.Size, cfg.History.Path),
		notify: notify.NewManager(cfg.Notifications, log),
		primary: &ifaceRuntime{
			cfg:    cfg.Interfaces.Primary,
			role:   failover.RolePrimary,
			window: health.NewWindow(cfg.Probes.Window.Duration()),
			ring:   health.NewRing(health.DefaultRingSize),
		},
		backup: &ifaceRuntime{
			cfg:    cfg.Interfaces.Backup,
			role:   failover.RoleBackup,
			window: health.NewWindow(cfg.Probes.Window.Duration()),
			ring:   health.NewRing(health.DefaultRingSize),
		},
		autoDHCP:         cfg.AutoDHCP,
		ecoStandby:       cfg.EcoStandby,
		configuredBackup: cfg.Interfaces.Backup.Name,
		liveBackup:       cfg.Interfaces.Backup.Name,
		detector:         defaultDetector(),
		maintainer:       defaultMaintainer(log),
		primaryWake:      make(chan struct{}, 1),
		backupWake:       make(chan struct{}, 1),
	}
	d.initRuntime()
	return d
}

// LoadRuntimeState overlays /var/lib/netshift/state.json (or cfg.StateFile)
// on top of config.yaml values already stored on the daemon.
func (d *Daemon) LoadRuntimeState() error {
	d.mu.Lock()
	path := d.cfg.StateFile
	d.mu.Unlock()
	st, err := config.LoadState(path)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cfg = config.ApplyState(d.cfg, st)
	d.autoDHCP = d.cfg.AutoDHCP
	d.ecoStandby = d.cfg.EcoStandby
	d.cfg.EcoStandby = d.ecoStandby
	if d.notify != nil {
		d.notify.SetConfig(d.cfg.Notifications)
	}
	d.applyLoadedState(st)
	return nil
}

// SetConfigPath records the loaded config file so Auto-DHCP and notification
// toggles can persist when the file is writable.
func (d *Daemon) SetConfigPath(path string) {
	d.mu.Lock()
	d.cfgPath = path
	d.mu.Unlock()
}

// SetMaintainer overrides the Auto-DHCP maintainer. Used by tests.
func (d *Daemon) SetMaintainer(m *dhcp.Maintainer) {
	d.mu.Lock()
	d.maintainer = m
	d.mu.Unlock()
}

// SetDetector overrides USB tethering detection. Used by tests.
func (d *Daemon) SetDetector(det tether.Detector) {
	d.mu.Lock()
	d.detector = det
	d.mu.Unlock()
}

func (d *Daemon) Run(ctx context.Context) error {
	d.startedAt = time.Now()
	if err := d.hist.Load(); err != nil {
		d.log.Warn("failed to load history", "err", err)
	}
	if err := d.LoadRuntimeState(); err != nil {
		d.log.Warn("failed to load runtime state; using config.yaml values", "err", err)
	}
	if d.metrics != nil {
		if err := d.metrics.Load(); err != nil {
			d.log.Warn("failed to load metrics history", "err", err)
		}
	}

	probeCtx, cancelProbes := context.WithCancel(ctx)
	defer cancelProbes()
	go d.probeLoop(probeCtx, d.primary)
	go d.backupProbeLoop(probeCtx)

	apiErr := make(chan error, 2)
	go func() {
		apiErr <- api.ListenAndServe(ctx, d, d.cfg.API.Socket, d.cfg.API.TCPListen)
	}()
	if d.cfg.Web.Enabled {
		go func() {
			apiErr <- web.ListenAndServe(ctx, d, d.cfg.Web, d.log)
		}()
	}

	evalEvery := time.Second
	if d.cfg.Probes.Interval.Duration() < evalEvery {
		evalEvery = d.cfg.Probes.Interval.Duration()
	}
	ticker := time.NewTicker(evalEvery)
	defer ticker.Stop()

	d.maintainBackup()
	d.sampleUsageAndCap()
	d.evaluate(time.Now())

	usageTick := time.NewTicker(2 * time.Second)
	defer usageTick.Stop()
	metricsTick := time.NewTicker(metricsPersistEvery)
	defer metricsTick.Stop()

	for {
		select {
		case <-ctx.Done():
			if d.maintainer != nil {
				d.maintainer.Stop()
			}
			d.sampleUsageAndCap()
			_ = d.persistRuntimeState()
			d.persistMetrics()
			return nil
		case err := <-apiErr:
			if d.maintainer != nil {
				d.maintainer.Stop()
			}
			d.sampleUsageAndCap()
			_ = d.persistRuntimeState()
			d.persistMetrics()
			if err != nil && ctx.Err() == nil {
				return err
			}
			return nil
		case now := <-ticker.C:
			d.maintainBackup()
			d.evaluate(now)
		case <-usageTick.C:
			d.sampleUsageAndCap()
		case <-metricsTick.C:
			d.persistMetrics()
		}
	}
}

func (d *Daemon) probeLoop(ctx context.Context, iface *ifaceRuntime) {
	d.dynamicProbeLoop(ctx, iface, d.primaryWake, func(slow bool) {
		d.mu.Lock()
		d.primarySlowWait = slow
		d.mu.Unlock()
	})
}

func (d *Daemon) backupProbeLoop(ctx context.Context) {
	d.dynamicProbeLoop(ctx, d.backup, d.backupWake, func(slow bool) {
		d.mu.Lock()
		d.backupSlowWait = slow
		d.mu.Unlock()
	})
}

func (d *Daemon) dynamicProbeLoop(ctx context.Context, iface *ifaceRuntime, wake <-chan struct{}, setSlow func(bool)) {
	timeout := d.cfg.Probes.Timeout.Duration()
	d.probeOnce(ctx, iface, timeout)
	for {
		interval := d.probeInterval(iface)
		fast := d.fastProbeInterval()
		setSlow(interval > fast)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			setSlow(false)
			return
		case <-wake:
			timer.Stop()
			setSlow(false)
			d.probeOnce(ctx, iface, timeout)
		case <-timer.C:
			setSlow(false)
			d.probeOnce(ctx, iface, timeout)
		}
	}
}

func (d *Daemon) wakeProbe(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (d *Daemon) wakeBackupProbe() {
	d.wakeProbe(d.backupWake)
}

func (d *Daemon) probeOnce(ctx context.Context, iface *ifaceRuntime, timeout time.Duration) {
	name, gateway := d.ifaceTarget(iface)
	link, err := d.checker.Inspect(name, gateway)
	if err != nil {
		d.log.Debug("link inspect failed", "iface", name, "err", err)
	}

	now := time.Now()
	sample := health.Sample{Time: now}
	if link.Exists && link.LinkUp && link.HasIP && link.HasGW {
		pctx, cancel := context.WithTimeout(ctx, timeout)
		results := probe.ProbeAll(pctx, d.prober, name, link.Address, d.cfg.Probes.Targets, timeout)
		cancel()
		round := probe.AggregateRound(results)
		sample.Success = round.Success
		sample.Latency = round.Latency
	}

	d.mu.Lock()
	if iface.cfg.Name != name {
		d.mu.Unlock()
		return
	}
	prev := iface.link
	inited := iface.linkInit
	iface.link = link
	iface.linkInit = true
	iface.window.SetDuration(d.windowDurationLocked(iface, now))
	iface.window.Add(sample)
	iface.ring.Add(health.Point{Time: now, Success: sample.Success, Latency: sample.Latency})
	iface.stats = iface.window.Stats(now)
	d.mu.Unlock()

	d.recordMetric(name, sample.Success, sample.Latency, now)

	d.escalateSlowProbes()
	if inited {
		wasUp := prev.Exists && prev.LinkUp
		isUp := link.Exists && link.LinkUp
		if wasUp != isUp {
			d.notifyLink(iface.cfg.Name, isUp)
		}
	}
}

func (d *Daemon) ifaceTarget(iface *ifaceRuntime) (string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return iface.cfg.Name, iface.cfg.Gateway
}

func (d *Daemon) evaluate(now time.Time) {
	d.mu.Lock()
	primary := d.snapshotLocked(d.primary, now)
	backup := d.snapshotLocked(d.backup, now)
	decision := d.engine.Evaluate(now, primary, backup)
	active := d.engine.Active()
	mode := d.engine.Mode()
	d.mu.Unlock()

	if decision.Switch {
		d.log.Info("switching active WAN", "from", decision.From, "to", decision.To, "reason", decision.Reason)
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision)
		d.notifySwitch(decision, mode)
	}
	if err := d.applyRoutes(active, primary, backup); err != nil {
		d.log.Warn("route reconcile failed", "err", err)
	}
	d.escalateSlowProbes()
}

func (d *Daemon) snapshotLocked(iface *ifaceRuntime, now time.Time) failover.Snapshot {
	iface.window.SetDuration(d.windowDurationLocked(iface, now))
	stats := iface.window.Stats(now)
	iface.stats = stats
	link := iface.link
	addr, gw := "", ""
	if link.Address != nil {
		addr = link.Address.String()
	}
	if link.Gateway != nil {
		gw = link.Gateway.String()
	}
	connectivity := stats.LastSuccess || (stats.Samples > 0 && stats.LossPct < 100)
	return failover.Snapshot{
		Name:         iface.cfg.Name,
		Role:         iface.role,
		LinkUp:       link.Exists && link.LinkUp,
		HasIP:        link.HasIP,
		HasGateway:   link.HasGW,
		Address:      addr,
		Gateway:      gw,
		Samples:      stats.Samples,
		LossPct:      stats.LossPct,
		AvgLatency:   stats.AvgLatency,
		P95Latency:   stats.P95Latency,
		LastSuccess:  stats.LastSuccess,
		Connectivity: connectivity,
	}
}

func (d *Daemon) applyRoutes(active string, primary, backup failover.Snapshot) error {
	activeMetric := d.cfg.Routing.ActiveMetric
	standbyMetric := d.cfg.Routing.StandbyMetric
	pSpec := route.Spec{Iface: primary.Name, Gateway: parseIP(primary.Gateway), Metric: standbyMetric}
	bSpec := route.Spec{Iface: backup.Name, Gateway: parseIP(backup.Gateway), Metric: standbyMetric}
	if active == primary.Name {
		pSpec.Metric = activeMetric
	} else {
		bSpec.Metric = activeMetric
	}
	return d.routes.Reconcile(pSpec, bSpec)
}

func parseIP(s string) net.IP {
	if s == "" {
		return nil
	}
	return net.ParseIP(s)
}

func (d *Daemon) recordSwitch(now time.Time, decision failover.Decision, primary, backup failover.Snapshot) {
	ev := history.Event{
		Time:    now.UTC(),
		From:    decision.From,
		To:      decision.To,
		Reason:  decision.Reason,
		Mode:    string(d.engine.Mode()),
		Primary: metricsFrom(primary, d.cfg),
		Backup:  metricsFrom(backup, d.cfg),
	}
	if err := d.hist.Append(ev); err != nil {
		d.log.Warn("failed to persist history", "err", err)
	}
}

func metricsFrom(s failover.Snapshot, cfg config.Config) history.Metrics {
	return history.Metrics{
		State:      string(s.Classify(cfg.Failover.MinSamples, cfg.Failover.PacketLossThreshold, cfg.Failover.LatencyThreshold.Duration())),
		LossPct:    s.LossPct,
		AvgLatency: s.AvgLatency.String(),
		P95Latency: s.P95Latency.String(),
		LinkUp:     s.LinkUp,
		HasIP:      s.HasIP,
		HasGateway: s.HasGateway,
	}
}

func (d *Daemon) runHook(decision failover.Decision) {
	hook := d.cfg.Hooks.OnSwitch
	if hook == "" {
		return
	}
	timeout := d.cfg.Hooks.OnSwitchTimeout.Duration()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, hook)
	cmd.Env = append(os.Environ(),
		"NETSHIFT_FROM="+decision.From,
		"NETSHIFT_TO="+decision.To,
		"NETSHIFT_REASON="+decision.Reason,
		"NETSHIFT_MODE="+string(d.engine.Mode()),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		d.log.Warn("on_switch hook failed", "err", err, "output", string(out))
	}
}

func (d *Daemon) Status() api.Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	primary := d.snapshotLocked(d.primary, now)
	backup := d.snapshotLocked(d.backup, now)
	active := d.engine.Active()
	role := "primary"
	if active == backup.Name {
		role = "backup"
	}
	uptime := time.Since(d.startedAt)
	if d.startedAt.IsZero() {
		uptime = 0
	}
	st := api.Status{
		Mode:       string(d.engine.Mode()),
		Active:     active,
		ActiveRole: role,
		Uptime:     uptime.Truncate(time.Second).String(),
		UptimeSec:  uptime.Seconds(),
		Interfaces: []api.InterfaceStatus{
			ifaceStatus(primary, d.primary, d.cfg),
			ifaceStatus(backup, d.backup, d.cfg),
		},
		AutoDHCP:            d.autoDHCP,
		BackupInterface:     d.backup.cfg.Name,
		EcoStandby:          d.ecoStandby,
		CellularSaver:       d.cellularSaverStatusLocked(),
		BackupProbeInterval: d.probeIntervalLocked(d.backup, now).String(),
	}
	if d.cfg.Web.Enabled {
		st.WebListen = d.cfg.Web.Listen
	}
	d.fillStatusLocked(&st)
	if ev, ok := d.hist.Last(); ok {
		st.LastSwitch = &api.LastSwitch{
			Time:   ev.Time,
			From:   ev.From,
			To:     ev.To,
			Reason: ev.Reason,
			Mode:   ev.Mode,
		}
	}
	return st
}

func ifaceStatus(s failover.Snapshot, iface *ifaceRuntime, cfg config.Config) api.InterfaceStatus {
	st := api.InterfaceStatus{
		Name:       s.Name,
		Role:       string(s.Role),
		State:      string(s.Classify(cfg.Failover.MinSamples, cfg.Failover.PacketLossThreshold, cfg.Failover.LatencyThreshold.Duration())),
		LossPct:    s.LossPct,
		AvgLatency: s.AvgLatency.String(),
		P95Latency: s.P95Latency.String(),
		LinkUp:     s.LinkUp,
		HasIP:      s.HasIP,
		HasGateway: s.HasGateway,
		Address:    s.Address,
		Gateway:    s.Gateway,
	}
	if iface != nil && iface.ring != nil {
		points := iface.ring.Snapshot()
		samples := make([]api.ProbeSample, len(points))
		for i, p := range points {
			ms := 0.0
			if p.Success {
				ms = float64(p.Latency) / float64(time.Millisecond)
			}
			samples[i] = api.ProbeSample{Time: p.Time.UTC(), Success: p.Success, LatencyMs: ms}
		}
		st.Samples = samples
		if last, ok := iface.ring.Last(); ok && last.Success {
			st.CurrentLatency = last.Latency.String()
			st.CurrentLatencyMs = float64(last.Latency) / float64(time.Millisecond)
		}
	}
	return st
}

func (d *Daemon) Switch(target string) error {
	d.mu.Lock()
	resolved, err := d.engine.ResolveTarget(target)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	now := time.Now()
	primary := d.snapshotLocked(d.primary, now)
	backup := d.snapshotLocked(d.backup, now)
	decision, err := d.engine.ForceManual(now, resolved)
	active := d.engine.Active()
	d.mu.Unlock()
	if err != nil {
		return err
	}
	d.mu.Lock()
	if resolved == d.backup.cfg.Name && d.dataCap.reached {
		d.dataCap.override = true
		d.engine.SetBackupBlocked(false)
	}
	d.mu.Unlock()
	if decision.Switch {
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision)
		d.notifySwitch(decision, failover.ModeManual)
	}
	d.escalateSlowProbes()
	return d.applyRoutes(active, primary, backup)
}

func (d *Daemon) Auto() error {
	d.mu.Lock()
	d.engine.EnableAuto()
	now := time.Now()
	primary := d.snapshotLocked(d.primary, now)
	backup := d.snapshotLocked(d.backup, now)
	decision := d.engine.Evaluate(now, primary, backup)
	active := d.engine.Active()
	mode := d.engine.Mode()
	d.mu.Unlock()
	if decision.Switch {
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision)
		d.notifySwitch(decision, mode)
	}
	d.escalateSlowProbes()
	return d.applyRoutes(active, primary, backup)
}

func (d *Daemon) History(limit int) any {
	return d.hist.Recent(limit)
}

func (d *Daemon) SetAutoDHCP(enabled bool) error {
	d.mu.Lock()
	d.autoDHCP = enabled
	d.cfg.AutoDHCP = enabled
	path := d.cfgPath
	maintainer := d.maintainer
	d.mu.Unlock()

	if !enabled && maintainer != nil {
		maintainer.Stop()
	}
	if enabled {
		d.maintainBackup()
	}
	if path != "" {
		if err := config.UpdateAutoDHCP(path, enabled); err != nil {
			d.log.Warn("could not persist auto_dhcp to config.yaml; keeping the runtime setting", "path", path, "err", err)
		}
	}
	d.persistRuntimeState()
	return nil
}

func (d *Daemon) SetEcoStandby(enabled bool) error {
	return d.UpdateEcoStandby(api.EcoStandbyRequest{Enabled: &enabled})
}

func (d *Daemon) UpdateEcoStandby(req api.EcoStandbyRequest) error {
	if !req.HasUpdate() {
		return fmt.Errorf("enabled, interfaces, or interval_seconds is required")
	}
	if req.IntervalSeconds != nil && (*req.IntervalSeconds < 5 || *req.IntervalSeconds > 300) {
		return fmt.Errorf("interval_seconds must be between 5 and 300")
	}

	d.mu.Lock()
	if req.Enabled != nil {
		d.ecoStandby = *req.Enabled
		d.cfg.EcoStandby = *req.Enabled
		d.cfg.CellularSaver.Enabled = config.BoolPtr(*req.Enabled)
	}
	if req.Interfaces != nil {
		d.cfg.CellularSaver.Interfaces = uniqueIfaceNames(*req.Interfaces)
	}
	if req.IntervalSeconds != nil {
		d.cfg.CellularSaver.IntervalSeconds = *req.IntervalSeconds
		d.cfg.Probes.StandbyProbeInterval = config.Duration(time.Duration(*req.IntervalSeconds) * time.Second)
	}
	d.mu.Unlock()

	d.persistRuntimeState()
	d.wakeProbe(d.primaryWake)
	d.wakeProbe(d.backupWake)
	return nil
}

func uniqueIfaceNames(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		name := strings.TrimSpace(raw)
		if name == "" || strings.EqualFold(name, "auto") || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func (d *Daemon) maintainBackup() {
	d.mu.Lock()
	autoDHCP := d.autoDHCP
	detectUSB := d.cfg.USBDetectEnabled()
	configured := d.configuredBackup
	primary := d.primary.cfg.Name
	metric := dhcp.SafeBackupMetric(d.cfg.Routing.ActiveMetric, d.cfg.Routing.StandbyMetric)
	detector := d.detector
	maintainer := d.maintainer
	window := d.cfg.Probes.Window.Duration()
	d.mu.Unlock()

	exists, up := false, false
	if configured != "" && !strings.EqualFold(configured, "auto") && d.checker != nil {
		st, _ := d.checker.Inspect(configured, "")
		exists, up = st.Exists, st.LinkUp
	}
	detected := ""
	if detectUSB {
		detected = detector.Detect(primary)
	}
	live := tether.ResolveBackup(configured, primary, detectUSB, exists, up, detected)

	d.mu.Lock()
	if live != "" && live != d.backup.cfg.Name {
		d.log.Info("backup interface resolved", "configured", configured, "live", live)
		d.backup.cfg.Name = live
		d.engine.SetBackupName(live)
		d.backup.window = health.NewWindow(window)
		d.backup.ring = health.NewRing(health.DefaultRingSize)
		d.backup.link = probe.LinkStatus{}
		d.backup.linkInit = false
		d.backup.stats = health.Stats{}
	}
	d.liveBackup = d.backup.cfg.Name
	d.mu.Unlock()

	if maintainer == nil {
		return
	}
	if !autoDHCP {
		maintainer.Stop()
		return
	}
	maintainer.Ensure(live, primary, metric)
}

func ParseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func (d *Daemon) String() string {
	return fmt.Sprintf("netshift daemon active=%s mode=%s", d.engine.Active(), d.engine.Mode())
}

func (d *Daemon) Notifications() notify.View {
	return d.notify.View()
}

func (d *Daemon) UpdateNotifications(upd notify.Update) (notify.View, error) {
	next, err := d.notify.Apply(upd)
	if err != nil {
		return notify.View{}, err
	}
	d.mu.Lock()
	d.cfg.Notifications = next.Clone()
	path := d.cfgPath
	d.mu.Unlock()

	view := notify.PublicView(next)
	var yamlErr error
	if path != "" {
		yamlErr = config.SaveNotifications(path, next)
		if yamlErr != nil {
			d.log.Warn("could not persist notification settings to config.yaml; applied in memory", "path", path, "err", yamlErr)
		}
	}
	stateErr := d.persistRuntimeState()
	d.mu.Lock()
	statePath := strings.TrimSpace(d.cfg.StateFile)
	d.mu.Unlock()
	if statePath != "" && stateErr == nil {
		view.Persisted = true
		return view, nil
	}
	if path != "" && yamlErr == nil {
		view.Persisted = true
		return view, nil
	}
	view.Persisted = false
	if path == "" && statePath == "" {
		view.PersistWarning = "config path is not set; notification settings applied in memory only"
		return view, nil
	}
	view.PersistWarning = "runtime settings could not be written to disk; applied until restart"
	return view, nil
}

func (d *Daemon) fastProbeInterval() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fastProbeIntervalLocked()
}

func (d *Daemon) fastProbeIntervalLocked() time.Duration {
	fast := d.cfg.Probes.Interval.Duration()
	if fast <= 0 {
		return 2 * time.Second
	}
	return fast
}

func (d *Daemon) probeInterval(iface *ifaceRuntime) time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.probeIntervalLocked(iface, time.Now())
}

func (d *Daemon) escalateSlowProbes() {
	d.mu.Lock()
	now := time.Now()
	fast := d.fastProbeIntervalLocked()
	wakePrimary := d.primarySlowWait && d.probeIntervalLocked(d.primary, now) <= fast
	wakeBackup := d.backupSlowWait && d.probeIntervalLocked(d.backup, now) <= fast
	d.mu.Unlock()
	if wakePrimary {
		d.wakeProbe(d.primaryWake)
	}
	if wakeBackup {
		d.wakeProbe(d.backupWake)
	}
}

func (d *Daemon) probeIntervalLocked(iface *ifaceRuntime, now time.Time) time.Duration {
	fast := d.fastProbeIntervalLocked()
	if iface == nil || !d.ecoStandby {
		return fast
	}
	// The currently active WAN always stays on the fast interval so failover
	// and health monitoring of the live path are never slowed down.
	if d.engine.Active() == iface.cfg.Name {
		return fast
	}
	if !d.saverAppliesToLocked(iface.cfg.Name) {
		return fast
	}
	// Always return to full-speed probing as soon as the active link drops or degrades.
	if !d.activeHealthyForEcoLocked(now) {
		return fast
	}
	slow := d.cfg.EcoInterval()
	if slow < fast {
		return fast
	}
	return slow
}

func (d *Daemon) saverAppliesToLocked(name string) bool {
	targets := d.cfg.CellularSaver.Interfaces
	if len(targets) == 0 {
		backup := d.backup.cfg.Name
		return backup != "" && !strings.EqualFold(backup, "auto") && name == backup
	}
	for _, target := range targets {
		if target == name {
			return true
		}
	}
	return false
}

func (d *Daemon) cellularSaverStatusLocked() api.CellularSaverStatus {
	ifaces := append([]string(nil), d.cfg.CellularSaver.Interfaces...)
	if len(ifaces) == 0 {
		if backup := d.backup.cfg.Name; backup != "" && !strings.EqualFold(backup, "auto") {
			ifaces = []string{backup}
		}
	}
	return api.CellularSaverStatus{
		Enabled:         d.ecoStandby,
		Interfaces:      ifaces,
		IntervalSeconds: d.cfg.EcoIntervalSeconds(),
	}
}

func (d *Daemon) windowDurationLocked(iface *ifaceRuntime, now time.Time) time.Duration {
	base := d.cfg.Probes.Window.Duration()
	interval := d.probeIntervalLocked(iface, now)
	minSamples := d.cfg.Failover.MinSamples
	if minSamples < 1 {
		minSamples = 1
	}
	need := interval * time.Duration(minSamples+1)
	if need > base {
		return need
	}
	return base
}

// activeHealthyForEcoLocked reports whether selected standby links may slow down.
// It reads current stats without calling snapshotLocked, which would recurse
// through windowDurationLocked.
func (d *Daemon) activeHealthyForEcoLocked(now time.Time) bool {
	iface := d.primary
	if d.engine.Active() == d.backup.cfg.Name {
		iface = d.backup
	}
	link := iface.link
	if !(link.Exists && link.LinkUp && link.HasIP && link.HasGW) {
		return false
	}
	stats := iface.window.Stats(now)
	iface.stats = stats
	if stats.Samples == 0 || !stats.LastSuccess || stats.LossPct > 0 {
		return false
	}
	latencyLimit := d.cfg.Failover.LatencyThreshold.Duration()
	if stats.AvgLatency > 0 && stats.AvgLatency > latencyLimit {
		return false
	}
	if stats.LastLatency > latencyLimit {
		return false
	}
	snap := failover.Snapshot{
		LinkUp:       true,
		HasIP:        true,
		HasGateway:   true,
		Samples:      stats.Samples,
		LossPct:      stats.LossPct,
		AvgLatency:   stats.AvgLatency,
		LastSuccess:  stats.LastSuccess,
		Connectivity: stats.LastSuccess || stats.LossPct < 100,
	}
	return snap.Classify(d.cfg.Failover.MinSamples, d.cfg.Failover.PacketLossThreshold, latencyLimit) == failover.StateUp
}

func (d *Daemon) TestNotifications(ctx context.Context, channel string) notify.TestResponse {
	return d.notify.Test(ctx, channel)
}

func (d *Daemon) notifySwitch(decision failover.Decision, mode failover.Mode) {
	if d.notify == nil {
		return
	}
	kind := notify.KindFailover
	primary, _ := d.cfg.InterfaceNames()
	switch {
	case mode == failover.ModeManual:
		kind = notify.KindManual
	case decision.To == primary:
		kind = notify.KindFailback
	}
	d.notify.Notify(notify.Event{
		Kind:    kind,
		From:    decision.From,
		To:      decision.To,
		Reason:  decision.Reason,
		Summary: fmt.Sprintf("%s: %s → %s (%s)", kind, decision.From, decision.To, decision.Reason),
	})
}

func (d *Daemon) notifyLink(iface string, up bool) {
	if d.notify == nil {
		return
	}
	kind := notify.KindLinkDown
	reason := iface + " link down"
	if up {
		kind = notify.KindLinkUp
		reason = iface + " link up"
	}
	d.notify.Notify(notify.Event{
		Kind:    kind,
		Iface:   iface,
		Reason:  reason,
		Summary: reason,
	})
}
