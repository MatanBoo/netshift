package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/health"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/notify"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/route"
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

	mu         sync.Mutex
	startedAt  time.Time
	primary    *ifaceRuntime
	backup     *ifaceRuntime
	notify     *notify.Manager
	configPath string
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
	}
	return d
}

// SetConfigPath records the YAML file used for live notification persistence.
func (d *Daemon) SetConfigPath(path string) {
	d.mu.Lock()
	d.configPath = path
	d.mu.Unlock()
}

func (d *Daemon) Run(ctx context.Context) error {
	d.startedAt = time.Now()
	if err := d.hist.Load(); err != nil {
		d.log.Warn("failed to load history", "err", err)
	}

	probeCtx, cancelProbes := context.WithCancel(ctx)
	defer cancelProbes()
	go d.probeLoop(probeCtx, d.primary)
	go d.probeLoop(probeCtx, d.backup)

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

	d.evaluate(time.Now())

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-apiErr:
			if err != nil && ctx.Err() == nil {
				return err
			}
			return nil
		case now := <-ticker.C:
			d.evaluate(now)
		}
	}
}

func (d *Daemon) probeLoop(ctx context.Context, iface *ifaceRuntime) {
	interval := d.cfg.Probes.Interval.Duration()
	timeout := d.cfg.Probes.Timeout.Duration()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	d.probeOnce(ctx, iface, timeout)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.probeOnce(ctx, iface, timeout)
		}
	}
}

func (d *Daemon) probeOnce(ctx context.Context, iface *ifaceRuntime, timeout time.Duration) {
	link, err := d.checker.Inspect(iface.cfg.Name, iface.cfg.Gateway)
	if err != nil {
		d.log.Debug("link inspect failed", "iface", iface.cfg.Name, "err", err)
	}

	now := time.Now()
	sample := health.Sample{Time: now}
	if link.Exists && link.LinkUp && link.HasIP && link.HasGW {
		pctx, cancel := context.WithTimeout(ctx, timeout)
		results := probe.ProbeAll(pctx, d.prober, iface.cfg.Name, link.Address, d.cfg.Probes.Targets, timeout)
		cancel()
		round := probe.AggregateRound(results)
		sample.Success = round.Success
		sample.Latency = round.Latency
	}

	d.mu.Lock()
	prev := iface.link
	inited := iface.linkInit
	iface.link = link
	iface.linkInit = true
	iface.window.Add(sample)
	iface.ring.Add(health.Point{Time: now, Success: sample.Success, Latency: sample.Latency})
	iface.stats = iface.window.Stats(now)
	d.mu.Unlock()

	if inited {
		wasUp := prev.Exists && prev.LinkUp
		isUp := link.Exists && link.LinkUp
		if wasUp != isUp {
			d.notifyLink(iface.cfg.Name, isUp)
		}
	}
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
}

func (d *Daemon) snapshotLocked(iface *ifaceRuntime, now time.Time) failover.Snapshot {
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
	}
	if d.cfg.Web.Enabled {
		st.WebListen = d.cfg.Web.Listen
		st.WebAuth = d.cfg.Web.AuthRequired()
	}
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
	if decision.Switch {
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision)
		d.notifySwitch(decision, failover.ModeManual)
	}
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
	return d.applyRoutes(active, primary, backup)
}

func (d *Daemon) History(limit int) any {
	return d.hist.Recent(limit)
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
	path := d.configPath
	d.mu.Unlock()

	view := notify.PublicView(next)
	if path == "" {
		view.Persisted = false
		view.PersistWarning = "config path is not set; notification settings applied in memory only"
		return view, nil
	}
	if err := config.SaveNotifications(path, next); err != nil {
		d.log.Warn("could not persist notification settings; applied in memory only", "path", path, "err", err)
		view.Persisted = false
		view.PersistWarning = "config file is read-only or unwritable; settings applied until restart"
		return view, nil
	}
	view.Persisted = true
	return view, nil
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
