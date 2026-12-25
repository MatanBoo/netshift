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

func (d *Daemon) detectNMLocked() bool {
	if d.nmDetect != nil {
		return d.nmDetect()
	}
	return netmgr.Detect()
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
	if fn != nil {
		d.nmDetected = fn()
	}
	d.mu.Unlock()
}

func (d *Daemon) startNMHarmony(ctx context.Context) {
	d.mu.Lock()
	active := netmgr.HarmonyActive(d.cfg.NetworkManager, d.nmDetected)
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
	active := netmgr.HarmonyActive(d.cfg.NetworkManager, d.nmDetected)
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
			d.log.Debug("networkmanager route watch stopped", "err", err)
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
	if !netmgr.HarmonyActive(d.cfg.NetworkManager, d.nmDetected) {
		d.mu.Unlock()
		return
	}
	snaps := d.snapshotsLocked(now)
	active := d.engine.Active()
	d.refreshVPNLocked()
	d.evaluateLoadBalanceLocked(now, snaps)
	plan := d.buildRoutePlanLocked(active, snaps)
	d.mu.Unlock()

	if !route.PlanDrifted(d.routes, plan) {
		return
	}
	// Re-read the live engine state before writing routes so a concurrent
	// failover cannot be clobbered by a plan captured before the drift check.
	if err := d.applyCurrentRoutes(); err != nil {
		d.log.Warn("networkmanager route reconcile failed", "err", err)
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
		Detected:        d.nmDetected,
		Mode:            d.cfg.NetworkManager,
		Active:          netmgr.HarmonyActive(d.cfg.NetworkManager, d.nmDetected),
		Reconciliations: d.nmReconcile,
	}
	if st.Mode == "" {
		st.Mode = config.NetworkManagerAuto
	}
	if !d.nmLastReconcile.IsZero() {
		t := d.nmLastReconcile.UTC()
		st.LastReconcileAt = &t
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
	d.nmDetected = d.detectNMLocked()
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
	d.nmDetected = d.detectNMLocked()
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
