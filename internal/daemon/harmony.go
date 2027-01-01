package daemon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/netmgr"
	"github.com/MatanBoo/netshift/internal/route"
)

func defaultNMDetect() bool {
	return netmgr.Detect()
}

func (d *Daemon) clock() time.Time {
	if d.now != nil {
		return d.now()
	}
	return time.Now()
}

func (d *Daemon) wanNamesLocked() []string {
	names := make([]string, 0, len(d.ifaces)+2)
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || strings.EqualFold(name, "auto") || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	if d.primary != nil {
		add(d.primary.cfg.Name)
	}
	if d.backup != nil {
		add(d.backup.cfg.Name)
	}
	for _, iface := range d.ifaces {
		if iface != nil {
			add(iface.cfg.Name)
		}
	}
	return names
}

func (d *Daemon) detectNMLocked() bool {
	if d.nmDetect != nil {
		return d.nmDetect()
	}
	return netmgr.Detect()
}

func (d *Daemon) refreshManagersLocked() {
	var snap netmgr.Snapshot
	switch {
	case d.nmIsolate:
		snap = netmgr.Snapshot{NetworkManager: d.detectNMLocked()}
		manager := netmgr.ManagerNone
		if snap.NetworkManager {
			manager = netmgr.ManagerNetworkManager
			snap.DetectedManagers = []string{netmgr.ManagerNetworkManager}
		}
		for _, name := range d.wanNamesLocked() {
			snap.Interfaces = append(snap.Interfaces, netmgr.InterfaceOwner{Name: name, Manager: manager})
		}
	case d.netmgrDetect != nil:
		snap = d.netmgrDetect()
	default:
		snap = netmgr.Inspect(d.wanNamesLocked())
	}
	d.nmSnap = snap
	d.nmDetected = snap.NetworkManager
}

func (d *Daemon) harmonyDetectedLocked() bool {
	return d.nmSnap.AnyRuntime()
}

// SetClock overrides time for deterministic tests.
func (d *Daemon) SetClock(now func() time.Time) {
	d.mu.Lock()
	d.now = now
	d.mu.Unlock()
}

// SetNMDetect overrides NetworkManager detection. Used by tests.
func (d *Daemon) SetNMDetect(fn func() bool) {
	d.mu.Lock()
	d.nmDetect = fn
	d.nmIsolate = fn != nil
	d.refreshManagersLocked()
	d.mu.Unlock()
}

// SetNetmgrDetect overrides multi-manager detection. Used by tests.
func (d *Daemon) SetNetmgrDetect(fn func() netmgr.Snapshot) {
	d.mu.Lock()
	d.netmgrDetect = fn
	d.nmIsolate = false
	d.refreshManagersLocked()
	d.mu.Unlock()
}

func (d *Daemon) startNMHarmony(ctx context.Context) {
	d.mu.Lock()
	active := netmgr.HarmonyActive(d.cfg.NetworkManager, d.harmonyDetectedLocked())
	d.mu.Unlock()
	if !active {
		return
	}
	d.restartNMWatch(ctx)
}

func (d *Daemon) stopNMHarmony() {
	d.mu.Lock()
	cancel := d.nmCancel
	d.nmCancel = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (d *Daemon) restartNMWatch(parent context.Context) {
	d.stopNMHarmony()
	if parent == nil {
		return
	}
	d.mu.Lock()
	active := netmgr.HarmonyActive(d.cfg.NetworkManager, d.harmonyDetectedLocked())
	d.mu.Unlock()
	if !active {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	d.mu.Lock()
	d.nmCancel = cancel
	d.mu.Unlock()
	go d.nmWatchLoop(ctx)
}

func (d *Daemon) nmWatchLoop(ctx context.Context) {
	raw := make(chan struct{}, 1)
	debounced := make(chan struct{}, 1)
	go func() {
		if err := route.WatchDefaultRoutes(ctx, raw); err != nil && ctx.Err() == nil {
			d.log.Debug("network manager route watch stopped", "err", err)
		}
	}()
	go route.Debounce(ctx, raw, route.DefaultDebounce, debounced)
	for {
		select {
		case <-ctx.Done():
			return
		case <-debounced:
			d.reconcileNMDrift(d.clock())
		}
	}
}

func (d *Daemon) reconcileNMDrift(now time.Time) {
	d.mu.Lock()
	if !netmgr.HarmonyActive(d.cfg.NetworkManager, d.harmonyDetectedLocked()) {
		d.mu.Unlock()
		return
	}
	snaps := d.snapshotsLocked(now)
	active := d.engine.Active()
	d.refreshVPNLocked()
	d.evaluateLoadBalanceLocked(now, snaps)
	plan := d.buildRoutePlanLocked(active, snaps)
	v6Drift := d.ipv6DriftedLocked()
	d.mu.Unlock()

	if !route.PlanDrifted(d.routes, plan) && !v6Drift {
		return
	}
	// Re-read the live engine state before writing routes so a concurrent
	// failover cannot be clobbered by a plan captured before the drift check.
	if err := d.commitRoutes("nm-drift"); err != nil {
		d.log.Warn("network manager route reconcile failed", "err", err)
		return
	}
	d.mu.Lock()
	d.nmReconcile++
	d.nmLastReconcile = now.UTC()
	d.mu.Unlock()
}

func (d *Daemon) profileStatusLocked() api.ProfileStatus {
	presets := config.BuiltinProfiles()
	views := make([]api.ProfilePreset, 0, len(presets))
	for _, p := range presets {
		views = append(views, api.ProfilePreset{
			Name:                p.Name,
			LatencyThresholdMs:  float64(p.LatencyThreshold) / float64(time.Millisecond),
			PacketLossThreshold: p.PacketLossThreshold,
			ProbeInterval:       p.ProbeInterval.String(),
			Cooldown:            p.Cooldown.String(),
			RecoveryWindow:      p.RecoveryWindow.String(),
		})
	}
	current := d.cfg.Profile
	if current == "" {
		current = d.cfg.DetectProfile()
	}
	return api.ProfileStatus{Current: current, Presets: views}
}

func (d *Daemon) nmStatusLocked() api.NetworkManagerStatus {
	st := api.NetworkManagerStatus{
		Detected:         d.nmDetected,
		Mode:             d.cfg.NetworkManager,
		Active:           netmgr.HarmonyActive(d.cfg.NetworkManager, d.harmonyDetectedLocked()),
		Reconciliations:  d.nmReconcile,
		DetectedManagers: append([]string(nil), d.nmSnap.DetectedManagers...),
		NetplanRenderer:  d.nmSnap.NetplanRenderer,
	}
	if st.Mode == "" {
		st.Mode = config.NetworkManagerAuto
	}
	if !d.nmLastReconcile.IsZero() {
		t := d.nmLastReconcile.UTC()
		st.LastReconcileAt = &t
	}
	for _, iface := range d.nmSnap.Interfaces {
		st.Interfaces = append(st.Interfaces, api.NetworkManagerInterface{Name: iface.Name, Manager: iface.Manager})
	}
	return st
}

// SetProfile applies a named preset live and persists it.
func (d *Daemon) SetProfile(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if _, ok := config.LookupProfile(name); !ok {
		return fmt.Errorf("profile must be balanced, gaming, or server")
	}
	d.mu.Lock()
	if !d.cfg.ApplyProfile(name) {
		d.mu.Unlock()
		return fmt.Errorf("profile must be balanced, gaming, or server")
	}
	d.syncEngineSettingsLocked()
	d.mu.Unlock()
	d.wakeAllProbes()
	return d.persistRuntimeState()
}

// WebLanguage returns the configured default dashboard language.
func (d *Daemon) WebLanguage() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return config.NormalizeWebLanguage(d.cfg.Web.Language)
}

// TrustUSBTether reports whether passwordless USB tethering access is enabled.
func (d *Daemon) TrustUSBTether() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg.Web.TrustUSBTether
}

// SetTrustUSBTether updates passwordless USB tethering access and persists it.
func (d *Daemon) SetTrustUSBTether(enabled bool) error {
	d.mu.Lock()
	d.cfg.Web.TrustUSBTether = enabled
	d.mu.Unlock()
	return d.persistRuntimeState()
}

// SetWebLanguage updates the default dashboard language and persists it.
func (d *Daemon) SetWebLanguage(code string) error {
	raw := strings.TrimSpace(code)
	lang := config.NormalizeWebLanguage(raw)
	if raw != "" && lang == "" && !strings.EqualFold(raw, "auto") {
		return fmt.Errorf("web.language must be empty, auto, or one of en, he, ar, ru, es, pt, fr, de, zh")
	}
	if lang != "" && !config.ValidWebLanguage(lang) {
		return fmt.Errorf("web.language must be empty, auto, or one of en, he, ar, ru, es, pt, fr, de, zh")
	}
	d.mu.Lock()
	d.cfg.Web.Language = lang
	d.mu.Unlock()
	return d.persistRuntimeState()
}

// SetNetworkManagerMode updates auto/enabled/disabled and persists it.
func (d *Daemon) SetNetworkManagerMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" || !config.ValidNetworkManagerMode(mode) {
		return fmt.Errorf("network_manager must be auto, enabled, or disabled")
	}
	d.mu.Lock()
	d.cfg.NetworkManager = mode
	d.cfg.NormalizeNetworkManager()
	d.refreshManagersLocked()
	parent := d.runCtx
	d.mu.Unlock()
	if parent != nil {
		d.restartNMWatch(parent)
	}
	return d.persistRuntimeState()
}

// RefreshNetworkManager re-runs detection for explicit status checks.
func (d *Daemon) RefreshNetworkManager() api.NetworkManagerStatus {
	d.mu.Lock()
	d.refreshManagersLocked()
	st := d.nmStatusLocked()
	d.mu.Unlock()
	return st
}

func (d *Daemon) wakeAllProbes() {
	d.mu.Lock()
	wakes := make([]chan struct{}, 0, len(d.wakes)+2)
	wakes = append(wakes, d.primaryWake, d.backupWake)
	for _, ch := range d.wakes {
		wakes = append(wakes, ch)
	}
	d.mu.Unlock()
	seen := map[chan struct{}]bool{}
	for _, ch := range wakes {
		if ch == nil || seen[ch] {
			continue
		}
		seen[ch] = true
		d.wakeProbe(ch)
	}
}

// Profile returns the current profile and presets.
func (d *Daemon) Profile() api.ProfileStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.profileStatusLocked()
}
