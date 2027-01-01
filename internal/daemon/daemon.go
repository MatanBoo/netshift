package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/conntrack"
	"github.com/MatanBoo/netshift/internal/dhcp"
	"github.com/MatanBoo/netshift/internal/dns"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/health"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/ipv6"
	"github.com/MatanBoo/netshift/internal/logbuf"
	"github.com/MatanBoo/netshift/internal/metrics"
	"github.com/MatanBoo/netshift/internal/netmgr"
	"github.com/MatanBoo/netshift/internal/notify"
	"github.com/MatanBoo/netshift/internal/probe"
	"github.com/MatanBoo/netshift/internal/recovery"
	"github.com/MatanBoo/netshift/internal/route"
	"github.com/MatanBoo/netshift/internal/rpfilter"
	"github.com/MatanBoo/netshift/internal/speedtest"
	"github.com/MatanBoo/netshift/internal/tether"
	"github.com/MatanBoo/netshift/internal/usage"
	"github.com/MatanBoo/netshift/internal/virtif"
	"github.com/MatanBoo/netshift/internal/vpn"
	"github.com/MatanBoo/netshift/internal/web"
)

type ifaceRuntime struct {
	cfg        config.InterfaceConfig
	role       failover.Role
	window     *health.Window
	ring       *health.Ring
	link       probe.LinkStatus
	stats      health.Stats
	linkInit   bool
	lastGW     net.IP
	everUsable bool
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
	ifaces    []*ifaceRuntime
	notify    *notify.Manager
	cfgPath   string

	autoDHCP          bool
	dhcpSkip          string
	ecoStandby        bool
	configuredPrimary string
	configuredBackup  string
	desktop           bool
	resolveDirty      bool
	savedDefaults     []route.SavedDefault
	removedIfaces     []string
	desktopRoute      route.Spec
	desktopRouteRole  string
	routeNote         string
	routeBackoffUntil time.Time
	detector          tether.Detector
	maintainer        *dhcp.Maintainer
	primaryWake       chan struct{}
	backupWake        chan struct{}
	wakes             map[string]chan struct{}
	slowWait          map[string]bool
	dnsMgr            *dns.Manager
	dnsStatus         api.DNSStatus
	dnsMu             sync.Mutex
	dnsGen            uint64
	dnsStopping       bool
	dnsAsyncStartHook func()
	speed             *speedtest.Runner
	failoverTotal     uint64
	lastHook          *history.HookRecord
	degradedSeen      map[string]bool

	usage                *usage.Tracker
	usageReader          usage.Reader
	metrics              *metrics.Store
	dataCap              dataCapRuntime
	test                 failoverTestRuntime
	authEnabled          bool
	passwordHash         string
	sessions             map[string]time.Time
	lastUsagePersist     time.Time
	lastStateJSON        []byte
	lastStateFingerprint string

	now             func() time.Time
	nmDetect        func() bool
	netmgrDetect    func() netmgr.Snapshot
	nmDetected      bool
	nmSnap          netmgr.Snapshot
	nmIsolate       bool
	nmReconcile     uint64
	nmLastReconcile time.Time
	nmCancel        context.CancelFunc
	runCtx          context.Context
	lb              lbRuntime
	routeMu         sync.Mutex
	routeWake       chan struct{}
	routesDirty     bool
	lastRouteCommit time.Time
	lastRouteKey    string
	vpnDirty        bool
	lastVPNRefresh  time.Time
	vpnScan         vpn.Scanner
	vpnTable        vpn.Table
	vpnSnap         vpn.Snapshot
	vpnMigrated     []vpn.EndpointRoute
	ctMgr           *conntrack.Manager
	lastWANIP       map[string]string
	v6Mgr           *ipv6.Manager
	ipv6Mu          sync.Mutex
	ipv6Stopping    bool
	rpMgr           *rpfilter.Manager
	recovery        *recovery.Engine

	pendingApply *pendingApplyRuntime
	applyMu      sync.Mutex
	probeCtx     context.Context
	probeLooping map[*ifaceRuntime]bool
	logs         *logbuf.Ring
}

func New(cfg config.Config, log *slog.Logger, checker probe.LinkChecker, prober probe.Prober, routes route.Manager) *Daemon {
	if log == nil {
		log = slog.Default()
	}
	log, logs := logbuf.Wrap(log, logbuf.DefaultSize)
	primary, backup := cfg.InterfaceNames()
	d := &Daemon{
		cfg:     cfg,
		log:     log,
		logs:    logs,
		checker: checker,
		prober:  prober,
		routes:  routes,
		engine: failover.New(failover.Settings{
			PrimaryName:      primary,
			BackupName:       backup,
			Chain:            cfg.ChainNames(),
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
		autoDHCP:          cfg.AutoDHCP,
		ecoStandby:        cfg.EcoStandby,
		configuredPrimary: cfg.Interfaces.Primary.Name,
		configuredBackup:  cfg.Interfaces.Backup.Name,
		detector:          defaultDetector(),
		maintainer:        defaultMaintainer(log),
		primaryWake:       make(chan struct{}, 1),
		backupWake:        make(chan struct{}, 1),
		wakes:             map[string]chan struct{}{},
		slowWait:          map[string]bool{},
		dnsMgr:            dns.New(),
		speed:             speedtest.New(nil),
		degradedSeen:      map[string]bool{},
		now:               time.Now,
		nmDetect:          defaultNMDetect,
		vpnScan:           defaultVPNScanner(),
		vpnTable:          defaultVPNTable(),
		ctMgr:             defaultConntrackManager(),
		lastWANIP:         map[string]string{},
		v6Mgr:             defaultIPv6Manager(),
		rpMgr:             defaultRPFilterManager(),
		recovery:          defaultRecoveryEngine(),
		routeWake:         make(chan struct{}, 1),
		routesDirty:       true,
		vpnDirty:          true,
	}
	d.wakes[primary] = d.primaryWake
	d.wakes[backup] = d.backupWake
	d.rebuildIfacesLocked()
	d.refreshManagersLocked()
	d.initRuntime()
	d.syncEngineSettingsLocked()
	d.bindMaintainer(d.maintainer)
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
	if d.desktopProfileLocked() {
		d.desktop = true
	}
	d.ecoStandby = d.cfg.EcoStandby
	d.cfg.EcoStandby = d.ecoStandby
	if d.notify != nil {
		d.notify.SetConfig(d.cfg.Notifications)
	}
	d.applyLoadedState(st)
	d.restoreConfiguredAutoLocked()
	d.syncConfiguredBackupLocked()
	d.rebuildIfacesLocked()
	d.syncEngineSettingsLocked()
	return nil
}

// SetConfigPath records the loaded config file so Auto-DHCP and notification
// toggles can persist when the file is writable.
func (d *Daemon) SetConfigPath(path string) {
	d.mu.Lock()
	d.cfgPath = path
	d.mu.Unlock()
	d.applyDesktopProfile()
}

// SetMaintainer overrides the Auto-DHCP maintainer. Used by tests.
func (d *Daemon) SetMaintainer(m *dhcp.Maintainer) {
	d.mu.Lock()
	d.maintainer = m
	d.mu.Unlock()
	d.bindMaintainer(m)
}

func (d *Daemon) bindMaintainer(m *dhcp.Maintainer) {
	if m == nil {
		return
	}
	m.SetLeaseApplied(func(iface string, lease dhcp.Lease) {
		if lease.Gateway != nil {
			route.RememberGateway(iface, lease.Gateway)
		}
		_ = d.commitRoutes("dhcp-lease")
	})
}

// SetDetector overrides USB tethering detection. Used by tests.
func (d *Daemon) SetDetector(det tether.Detector) {
	d.mu.Lock()
	d.detector = det
	d.mu.Unlock()
}

func (d *Daemon) Run(ctx context.Context) error {
	d.startedAt = d.clock()
	d.mu.Lock()
	d.runCtx = ctx
	d.refreshManagersLocked()
	d.mu.Unlock()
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
	d.mu.Lock()
	d.probeCtx = probeCtx
	d.mu.Unlock()
	d.applyDesktopProfile()
	d.markDesktopResolve()
	d.rememberHostDefaults()
	d.maintainPrimary()
	d.maintainBackup()
	d.startDesktopWatch(probeCtx)
	d.startProbeLoops(probeCtx)
	d.startNMHarmony(probeCtx)
	_ = d.commitRoutes("startup")
	d.resumePendingApply()

	apiErr := make(chan error, 2)
	go func() {
		apiErr <- api.ListenAndServe(ctx, d, d.cfg.API.Socket, d.cfg.API.TCPListen)
	}()
	if d.cfg.Web.Enabled {
		go func() {
			apiErr <- web.ListenAndServe(ctx, d, d.cfg.Web, d.log)
		}()
	}

	evalEvery := d.currentEvalInterval()
	ticker := time.NewTicker(evalEvery)
	defer ticker.Stop()
	lastTick := d.clock()

	d.maintainBackup()
	d.sampleUsageAndCap()
	if !d.desktopMode() {
		d.applyRPFilter()
	}
	d.evaluate(d.clock())
	d.mu.Lock()
	startupActive := d.engine.Active()
	d.mu.Unlock()
	d.syncDNSAsync(startupActive, false)

	usageEvery := d.currentUsageInterval()
	usageTick := time.NewTicker(usageEvery)
	defer usageTick.Stop()
	metricsTick := time.NewTicker(metricsPersistEvery)
	defer metricsTick.Stop()

	for {
		select {
		case <-ctx.Done():
			d.stopNMHarmony()
			if d.maintainer != nil {
				d.maintainer.Stop()
			}
			d.restoreDNS()
			d.restoreIPv6()
			_ = d.commitRoutes("shutdown")
			d.sampleUsageAndCap()
			_ = d.persistRuntimeState()
			d.persistMetrics()
			return nil
		case err := <-apiErr:
			d.stopNMHarmony()
			if d.maintainer != nil {
				d.maintainer.Stop()
			}
			d.restoreDNS()
			d.restoreIPv6()
			_ = d.commitRoutes("shutdown")
			d.sampleUsageAndCap()
			_ = d.persistRuntimeState()
			d.persistMetrics()
			if err != nil && ctx.Err() == nil {
				return err
			}
			return nil
		case now := <-ticker.C:
			if now.Sub(lastTick) > 15*time.Second {
				d.handleResume(now)
			}
			lastTick = now
			d.refreshDesktopResolution()
			d.evaluate(now)
			d.maybeRecover(now)
			if next := d.currentEvalInterval(); next != evalEvery {
				evalEvery = next
				ticker.Reset(evalEvery)
			}
		case <-d.routeWake:
			d.refreshDesktopResolution()
			d.evaluate(d.clock())
			d.maybeRecover(d.clock())
		case <-usageTick.C:
			d.sampleUsageAndCap()
			if next := d.currentUsageInterval(); next != usageEvery {
				usageEvery = next
				usageTick.Reset(usageEvery)
			}
		case <-metricsTick.C:
			d.persistMetrics()
		}
	}
}

func (d *Daemon) handleResume(now time.Time) {
	d.log.Info("host resumed after sleep or a clock jump; refreshing links and routes", "at", now.UTC())
	d.mu.Lock()
	d.refreshManagersLocked()
	active := ""
	if d.engine != nil {
		active = d.engine.Active()
	}
	d.mu.Unlock()
	d.markDesktopResolve()
	d.maintainPrimary()
	d.maintainBackup()
	_ = d.commitRoutes("resume")
	if active != "" {
		d.syncDNSAsync(active, false)
	}
}

func (d *Daemon) startProbeLoops(ctx context.Context) {
	d.startMissingProbeLoops(ctx)
}

func (d *Daemon) startMissingProbeLoops(ctx context.Context) {
	d.mu.Lock()
	ifaces := append([]*ifaceRuntime(nil), d.ifaces...)
	if d.probeLooping == nil {
		d.probeLooping = map[*ifaceRuntime]bool{}
	}
	d.mu.Unlock()
	for _, iface := range ifaces {
		iface := iface
		name := iface.cfg.Name
		d.mu.Lock()
		if d.probeLooping[iface] {
			d.mu.Unlock()
			continue
		}
		d.probeLooping[iface] = true
		d.mu.Unlock()
		wake := d.wakeChan(name)
		go d.dynamicProbeLoop(ctx, iface, wake, func(slow bool) {
			d.mu.Lock()
			if d.slowWait == nil {
				d.slowWait = map[string]bool{}
			}
			d.slowWait[iface.cfg.Name] = slow
			d.mu.Unlock()
		})
	}
}

func (d *Daemon) wakeChan(name string) chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.wakes == nil {
		d.wakes = map[string]chan struct{}{}
	}
	if ch, ok := d.wakes[name]; ok {
		return ch
	}
	ch := make(chan struct{}, 1)
	d.wakes[name] = ch
	return ch
}

func (d *Daemon) probeTimeout() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	timeout := d.cfg.Probes.Timeout.Duration()
	if timeout <= 0 {
		return 2 * time.Second
	}
	return timeout
}

func (d *Daemon) ifaceActiveLocked(iface *ifaceRuntime) bool {
	for _, item := range d.ifaces {
		if item == iface {
			return true
		}
	}
	return false
}

func (d *Daemon) dynamicProbeLoop(ctx context.Context, iface *ifaceRuntime, wake <-chan struct{}, setSlow func(bool)) {
	d.probeOnce(ctx, iface, d.probeTimeout())
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		d.mu.Lock()
		if !d.ifaceActiveLocked(iface) {
			delete(d.probeLooping, iface)
			delete(d.slowWait, iface.cfg.Name)
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
		interval := d.probeInterval(iface)
		fast := d.fastProbeInterval()
		setSlow(interval > fast)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(interval)
		select {
		case <-ctx.Done():
			setSlow(false)
			return
		case <-wake:
			setSlow(false)
			d.probeOnce(ctx, iface, d.probeTimeout())
		case <-timer.C:
			setSlow(false)
			d.probeOnce(ctx, iface, d.probeTimeout())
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

func (d *Daemon) probeOnce(ctx context.Context, iface *ifaceRuntime, timeout time.Duration) {
	name, gateway := d.ifaceTarget(iface)
	if strings.EqualFold(name, "auto") {
		return
	}
	link, err := d.checker.Inspect(name, gateway)
	if err != nil {
		d.log.Debug("link inspect failed", "iface", name, "err", err)
	}

	now := time.Now()
	d.mu.Lock()
	if iface.cfg.Name != name {
		d.mu.Unlock()
		return
	}
	link = d.rememberGatewayLocked(iface, link)
	targets := append([]string(nil), d.cfg.Probes.Targets...)
	d.mu.Unlock()

	sample := health.Sample{Time: now}
	if link.Exists && link.LinkUp && link.HasIP && link.HasGW {
		pctx, cancel := context.WithTimeout(ctx, timeout)
		results := probe.ProbeAll(pctx, d.prober, name, link.Address, targets, timeout)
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
	d.noteLinkSnapshot(iface, prev, inited)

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

func (d *Daemon) rememberGatewayLocked(iface *ifaceRuntime, link probe.LinkStatus) probe.LinkStatus {
	if iface == nil {
		return link
	}
	// A renewed lease can advertise a new router while the old default route
	// is still installed. Prefer that lease gateway until the route guard
	// retargets the route; otherwise the stale nexthop is cached again.
	if leaseGW := cloneIPv4(route.LeaseGateway(iface.cfg.Name)); leaseGW != nil && link.Exists && link.LinkUp && link.HasIP && route.GatewayOnLink(iface.cfg.Name, leaseGW) {
		link.Gateway = leaseGW
		link.HasGW = true
		iface.lastGW = leaseGW
		route.RememberGateway(iface.cfg.Name, leaseGW)
		return link
	}
	if link.HasGW && link.Gateway != nil {
		if gw := cloneIPv4(link.Gateway); gw != nil {
			iface.lastGW = gw
			route.RememberGateway(iface.cfg.Name, gw)
		}
		return link
	}
	if link.Exists && link.LinkUp && link.HasIP {
		gw := cloneIPv4(iface.lastGW)
		if gw == nil {
			gw = cloneIPv4(route.CachedGateway(iface.cfg.Name))
		}
		if gw == nil && iface.cfg.Gateway != "" {
			gw = cloneIPv4(parseIP(iface.cfg.Gateway))
		}
		if gw != nil {
			link.Gateway = gw
			link.HasGW = true
			iface.lastGW = gw
			route.RememberGateway(iface.cfg.Name, gw)
		}
		return link
	}
	iface.lastGW = nil
	route.ForgetGateway(iface.cfg.Name)
	return link
}

func (d *Daemon) evaluate(now time.Time) {
	d.refreshLinks()
	d.refreshVPN()
	d.mu.Lock()
	snaps := d.snapshotsLocked(now)
	primary, backup := d.primaryBackupSnapsLocked(snaps)
	decision := d.engine.EvaluateAll(now, snaps)
	active := d.engine.Active()
	mode := d.engine.Mode()
	d.noteDegradedLocked(snaps)
	d.rememberWANIPsLocked(snaps)
	d.evaluateLoadBalanceLocked(now, snaps)
	d.mu.Unlock()

	if decision.Switch {
		d.log.Info("switching active WAN", "from", decision.From, "to", decision.To, "reason", decision.Reason)
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision, mode)
		d.notifySwitch(decision, mode)
		d.applyDNS(active)
		d.flushConntrackOnSwitch(decision.From, snaps)
		d.mu.Lock()
		d.failoverTotal++
		d.mu.Unlock()
		d.roamVPNEndpoints(decision.From, decision.To)
	} else {
		d.syncVPNEndpoints(active)
	}
	if d.routeCommitDue(now, decision.Switch) {
		if err := d.commitRoutes("evaluate"); err != nil {
			d.log.Warn("route reconcile failed", "err", err)
		}
	} else {
		d.desktopSafetyNet("tick")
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
		if cloned := cloneIPv4(link.Gateway); cloned != nil {
			iface.lastGW = cloned
			route.RememberGateway(iface.cfg.Name, cloned)
		}
	} else if iface.lastGW != nil && link.Exists && link.LinkUp && link.HasIP {
		gw = iface.lastGW.String()
	} else if gwIP := route.CachedGateway(iface.cfg.Name); gwIP != nil && link.Exists && link.LinkUp && link.HasIP {
		gw = gwIP.String()
	}
	connectivity := stats.LastSuccess || (stats.Samples > 0 && stats.LossPct < 100)
	return failover.Snapshot{
		Name:         iface.cfg.Name,
		Role:         iface.role,
		LinkUp:       link.Exists && link.LinkUp,
		HasIP:        link.HasIP,
		HasGateway:   link.HasGW || (gw != "" && link.Exists && link.LinkUp && link.HasIP),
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
	return d.commitRoutes("apply")
}

func (d *Daemon) applyRoutesAll(active string, snaps []failover.Snapshot) error {
	return d.commitRoutes("apply")
}

func routeSpecs(active string, snaps []failover.Snapshot, chain []string, activeMetric, standbyMetric int) []route.Spec {
	byName := map[string]failover.Snapshot{}
	for _, s := range snaps {
		byName[s.Name] = s
	}
	specs := make([]route.Spec, 0, len(snaps))
	standbyIdx := 0
	order := chain
	if len(order) == 0 {
		for _, s := range snaps {
			order = append(order, s.Name)
		}
	}
	for _, name := range order {
		s, ok := byName[name]
		if !ok {
			continue
		}
		metric := standbyMetric + standbyIdx*100
		if name == active {
			metric = activeMetric
		} else {
			standbyIdx++
		}
		gw := parseIP(s.Gateway)
		if gw == nil {
			gw = route.CachedGateway(s.Name)
		}
		if virtif.IsVirtualContainerOrVMInterface(s.Name) {
			continue
		}
		specs = append(specs, route.Spec{Iface: s.Name, Gateway: gw, Metric: metric})
	}
	return specs
}

func parseIP(s string) net.IP {
	if s == "" {
		return nil
	}
	return net.ParseIP(s)
}

func cloneIPv4(ip net.IP) net.IP {
	if ip == nil {
		return nil
	}
	v4 := ip.To4()
	if v4 == nil {
		return nil
	}
	return append(net.IP(nil), v4...)
}

func (d *Daemon) recordSwitch(now time.Time, decision failover.Decision, primary, backup failover.Snapshot) {
	d.mu.Lock()
	mode := string(d.engine.Mode())
	hook := d.lastHook
	cfg := d.cfg
	d.mu.Unlock()
	ev := history.Event{
		Time:    now.UTC(),
		From:    decision.From,
		To:      decision.To,
		Reason:  decision.Reason,
		Mode:    mode,
		Primary: metricsFrom(primary, cfg),
		Backup:  metricsFrom(backup, cfg),
		Hook:    hook,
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

func (d *Daemon) runHook(decision failover.Decision, mode failover.Mode) {
	event := d.hookEventName(decision, mode)
	d.dispatchHook(event, decision.From, decision.To, decision.Reason, decision.To, string(mode), false)
}

func (d *Daemon) hookEventName(decision failover.Decision, mode failover.Mode) string {
	if mode == failover.ModeManual {
		return "manual"
	}
	d.mu.Lock()
	chain := d.engine.Chain()
	d.mu.Unlock()
	fromPri, toPri := 0, 0
	for i, name := range chain {
		if name == decision.From {
			fromPri = i + 1
		}
		if name == decision.To {
			toPri = i + 1
		}
	}
	if toPri > 0 && fromPri > 0 && toPri < fromPri {
		return "failback"
	}
	return "failover"
}

func (d *Daemon) Status() api.Status {
	d.refreshVPN()
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.clock()
	snaps := d.snapshotsLocked(now)
	d.rememberWANIPsLocked(snaps)
	d.refreshManagersLocked()
	d.evaluateLoadBalanceLocked(now, snaps)
	active := d.engine.Active()
	role := string(d.roleForLocked(active))
	uptime := time.Since(d.startedAt)
	if d.startedAt.IsZero() {
		uptime = 0
	}
	ifaceViews := make([]api.InterfaceStatus, 0, len(d.ifaces))
	usable := 0
	for i, iface := range d.ifaces {
		snap := snaps[i]
		if usableConnection(snap) {
			usable++
			iface.everUsable = true
		}
		configured := snap.Name != "" && !strings.EqualFold(snap.Name, "auto")
		if d.desktop && !usableConnection(snap) && !configured && !iface.everUsable {
			continue
		}
		view := ifaceStatus(snap, iface, d.cfg)
		view.Priority = i + 1
		view.Metric = d.metricForLocked(iface.cfg.Name, active)
		if d.inBalancePoolLocked(iface.cfg.Name) {
			view.Metric = d.cfg.Routing.ActiveMetric
		}
		view.DNS = append([]string(nil), iface.cfg.DNS...)
		view.Manager = d.nmSnap.Owner(iface.cfg.Name)
		ifaceViews = append(ifaceViews, view)
	}
	st := api.Status{
		Mode:                string(d.engine.Mode()),
		Active:              active,
		ActiveRole:          role,
		Uptime:              uptime.Truncate(time.Second).String(),
		UptimeSec:           uptime.Seconds(),
		Interfaces:          ifaceViews,
		AutoDHCP:            d.autoDHCP,
		BackupInterface:     d.statusBackupLocked(),
		EcoStandby:          d.ecoStandby,
		CellularSaver:       d.cellularSaverStatusLocked(),
		BackupProbeInterval: d.probeIntervalLocked(d.backup, now).String(),
	}
	if d.cfg.Web.Enabled {
		st.WebListen = d.cfg.Web.Listen
	}
	st.UsableConnections = usable
	st.MonitorOnly = usable < 2
	if d.desktop {
		st.DesktopProfile = true
	}
	st.RouteNote = d.routeNote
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
	snaps := d.snapshotsLocked(now)
	d.rememberWANIPsLocked(snaps)
	primary, backup := d.primaryBackupSnapsLocked(snaps)
	decision, err := d.engine.ForceManual(now, resolved)
	active := d.engine.Active()
	d.mu.Unlock()
	if err != nil {
		return err
	}
	d.mu.Lock()
	overrode := false
	if resolved == d.backup.cfg.Name && d.dataCap.reached {
		d.dataCap.override = true
		d.engine.SetBackupBlocked(false)
		overrode = true
	}
	d.mu.Unlock()
	if overrode {
		_ = d.persistRuntimeState()
	}
	if decision.Switch {
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision, failover.ModeManual)
		d.notifySwitch(decision, failover.ModeManual)
		d.applyDNS(active)
		d.flushConntrackOnSwitch(decision.From, snaps)
		d.mu.Lock()
		d.failoverTotal++
		d.mu.Unlock()
		d.roamVPNEndpoints(decision.From, decision.To)
	} else {
		d.syncVPNEndpoints(active)
	}
	d.escalateSlowProbes()
	return d.commitRoutes("manual-switch")
}

func (d *Daemon) Auto() error {
	d.mu.Lock()
	d.engine.EnableAuto()
	now := time.Now()
	snaps := d.snapshotsLocked(now)
	d.rememberWANIPsLocked(snaps)
	primary, backup := d.primaryBackupSnapsLocked(snaps)
	decision := d.engine.EvaluateAll(now, snaps)
	active := d.engine.Active()
	mode := d.engine.Mode()
	d.mu.Unlock()
	if decision.Switch {
		d.recordSwitch(now, decision, primary, backup)
		d.runHook(decision, mode)
		d.notifySwitch(decision, mode)
		d.applyDNS(active)
		d.flushConntrackOnSwitch(decision.From, snaps)
		d.mu.Lock()
		d.failoverTotal++
		d.mu.Unlock()
		d.roamVPNEndpoints(decision.From, decision.To)
	} else {
		d.syncVPNEndpoints(active)
	}
	d.escalateSlowProbes()
	return d.commitRoutes("auto")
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

func (d *Daemon) restoreConfiguredAutoLocked() {
	if strings.EqualFold(d.configuredPrimary, "auto") {
		d.cfg.Interfaces.Primary.Name = "auto"
		if len(d.cfg.Interfaces.Chain) > 0 {
			d.cfg.Interfaces.Chain[0].Name = "auto"
		}
	}
	if strings.EqualFold(d.configuredBackup, "auto") {
		d.cfg.Interfaces.Backup.Name = "auto"
		if n := len(d.cfg.Interfaces.Chain); n > 0 {
			d.cfg.Interfaces.Chain[n-1].Name = "auto"
		}
	}
}

func (d *Daemon) maintainPrimary() {
	d.mu.Lock()
	configured := d.configuredPrimary
	detector := d.detector
	window := d.cfg.Probes.Window.Duration()
	d.mu.Unlock()
	if !strings.EqualFold(configured, "auto") {
		return
	}
	live := detector.DetectPrimary()
	d.mu.Lock()
	currentPrimary := ""
	if d.primary != nil {
		currentPrimary = d.primary.cfg.Name
	}
	d.mu.Unlock()
	// Keep the current primary while it still has a default route. A lower
	// metric installed for backup failover must not swap the roles.
	if currentPrimary != "" && !strings.EqualFold(currentPrimary, "auto") && detector.Exists(currentPrimary) && detector.LinkUp(currentPrimary) && detector.HasDefaultRoute(currentPrimary) {
		live = currentPrimary
	}
	if live == "" {
		d.mu.Lock()
		current := ""
		if d.primary != nil {
			current = d.primary.cfg.Name
		}
		d.mu.Unlock()
		// Keep the last resolved uplink across a transient detect miss so
		// auto names do not flap between the live NIC and "auto".
		if current != "" && !strings.EqualFold(current, "auto") && detector.Exists(current) {
			live = current
		} else {
			live = "auto"
		}
	}

	d.mu.Lock()
	removed := ""
	if live != "" && live != d.primary.cfg.Name {
		d.log.Info("primary interface resolved", "configured", configured, "live", live)
		old := d.primary.cfg.Name
		d.primary.cfg.Name = live
		if old != "" && old != live && !strings.EqualFold(old, "auto") {
			removed = old
		}
		if n := len(d.cfg.Interfaces.Chain); n > 0 {
			d.cfg.Interfaces.Chain[0].Name = live
		}
		if d.wakes != nil {
			if ch, ok := d.wakes[old]; ok {
				d.wakes[live] = ch
			} else if d.primaryWake != nil {
				d.wakes[live] = d.primaryWake
			}
		}
		d.engine.SetPrimaryName(live)
		d.primary.window = health.NewWindow(window)
		d.primary.ring = health.NewRing(health.DefaultRingSize)
		d.primary.link = probe.LinkStatus{}
		d.primary.linkInit = false
		d.primary.stats = health.Stats{}
		d.primary.lastGW = nil
		route.ForgetGateway(old)
		route.ForgetGateway(live)
	}
	d.mu.Unlock()
	if removed != "" {
		d.queueRemovedInterfaceRoutes([]string{removed})
	}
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
	live := ""
	d.mu.Lock()
	desktop := d.desktop
	d.mu.Unlock()
	if desktop {
		// A port with no carrier is not a backup. Do not adopt it, bring it
		// up, or run DHCP on it. Wait until primary is resolved so the
		// uplink itself is never chosen as backup.
		if strings.EqualFold(primary, "auto") || primary == "" {
			live = "auto"
		} else if detectUSB && strings.EqualFold(configured, "auto") {
			detected = detector.DetectStandbyReady(primary)
			if detected == "" || strings.EqualFold(detected, primary) {
				live = "auto"
			} else {
				live = detected
			}
		} else if !strings.EqualFold(configured, "auto") && configured != "" {
			// An explicit backup name stays configured even while the port is down.
			live = configured
		} else {
			live = "auto"
		}
	} else {
		if detectUSB {
			if strings.EqualFold(configured, "auto") {
				detected = detector.DetectStandby(primary)
			} else {
				detected = detector.Detect(primary)
			}
		}
		live = tether.ResolveBackup(configured, primary, detectUSB, exists, up, detected)
	}
	if live != "" && primary != "" && strings.EqualFold(live, primary) {
		if desktop || strings.EqualFold(configured, "auto") {
			live = "auto"
		} else {
			live = configured
		}
	}

	d.mu.Lock()
	removed := ""
	if live != "" && live != d.backup.cfg.Name {
		d.log.Info("backup interface resolved", "configured", configured, "live", live)
		old := d.backup.cfg.Name
		d.backup.cfg.Name = live
		if old != "" && old != live {
			removed = old
		}
		if n := len(d.cfg.Interfaces.Chain); n > 0 {
			d.cfg.Interfaces.Chain[n-1].Name = live
		}
		if d.wakes != nil {
			if ch, ok := d.wakes[old]; ok {
				d.wakes[live] = ch
			}
		}
		d.engine.SetBackupName(live)
		d.backup.window = health.NewWindow(window)
		d.backup.ring = health.NewRing(health.DefaultRingSize)
		d.backup.link = probe.LinkStatus{}
		d.backup.linkInit = false
		d.backup.stats = health.Stats{}
		d.backup.lastGW = nil
		route.ForgetGateway(old)
		route.ForgetGateway(live)
	}
	d.mu.Unlock()
	if removed != "" {
		d.queueRemovedInterfaceRoutes([]string{removed})
	}

	if maintainer == nil {
		return
	}
	if !autoDHCP {
		d.logDHCPSkip(live, "auto_dhcp is disabled")
		maintainer.Stop()
		return
	}
	if live == "" || strings.EqualFold(live, "auto") {
		d.logDHCPSkip(live, "backup interface is not resolved")
		maintainer.Stop()
		return
	}
	d.mu.Lock()
	d.refreshManagersLocked()
	managed := d.nmSnap.Managed(live)
	owner := d.nmSnap.Owner(live)
	d.mu.Unlock()
	maintainer.SetManagedByOS(func(iface string) bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.nmSnap.Managed(iface)
	})
	if managed {
		// NetworkManager, systemd-networkd, or dhcpcd already owns DHCP here.
		d.logDHCPSkip(live, "interface is managed by "+owner)
		maintainer.Stop()
		return
	}
	d.logDHCPSkip(live, "")
	maintainer.Ensure(live, primary, metric)
}

func (d *Daemon) logDHCPSkip(iface, reason string) {
	d.mu.Lock()
	prev := d.dhcpSkip
	d.dhcpSkip = reason
	d.mu.Unlock()
	if reason == "" || reason == prev {
		return
	}
	d.log.Info("dhcp skipped", "iface", iface, "reason", reason)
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
	var wake []chan struct{}
	for _, iface := range d.ifaces {
		name := iface.cfg.Name
		if d.slowWait[name] && d.probeIntervalLocked(iface, now) <= fast {
			if ch := d.wakes[name]; ch != nil {
				wake = append(wake, ch)
			}
		}
	}
	d.mu.Unlock()
	for _, ch := range wake {
		d.wakeProbe(ch)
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
	if d.inBalancePoolLocked(iface.cfg.Name) {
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
	// A failed probe occupies the timeout before the next interval starts.
	// Sizing the window from the interval alone can leave fewer than
	// min_samples failed rounds, so 100% loss stays unknown and never
	// fails over.
	timeout := d.cfg.Probes.Timeout.Duration()
	if timeout < 0 {
		timeout = 0
	}
	need := (interval + timeout) * time.Duration(minSamples+1)
	if need > base {
		return need
	}
	return base
}

// activeHealthyForEcoLocked reports whether selected standby links may slow down.
// It reads current stats without calling snapshotLocked, which would recurse
// through windowDurationLocked.
func (d *Daemon) activeHealthyForEcoLocked(now time.Time) bool {
	iface := d.ifaceByNameLocked(d.engine.Active())
	if iface == nil {
		iface = d.primary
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
	switch {
	case mode == failover.ModeManual:
		kind = notify.KindManual
	case d.hookEventName(decision, mode) == "failback":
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
