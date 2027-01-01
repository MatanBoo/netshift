package daemon

import (
	"fmt"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/recovery"
)

func defaultRecoveryEngine() *recovery.Engine {
	host := recovery.NewLiveHost()
	return recovery.New(host)
}

// SetRecoveryEngine overrides USB / modem auto-recovery. Used by tests.
func (d *Daemon) SetRecoveryEngine(eng *recovery.Engine) {
	d.mu.Lock()
	d.recovery = eng
	d.mu.Unlock()
}

func (d *Daemon) recoveryEngineLocked() *recovery.Engine {
	if d.recovery == nil {
		d.recovery = defaultRecoveryEngine()
	}
	d.cfg.NormalizeRecovery()
	d.recovery.SetSettings(recoverySettings(d.cfg.Recovery))
	return d.recovery
}

func recoverySettings(cfg config.RecoveryConfig) recovery.Settings {
	cfgEnabled := cfg.IsEnabled()
	return recovery.Settings{
		Enabled:      cfgEnabled,
		After:        cfg.After.Duration(),
		Cooldown:     cfg.Cooldown.Duration(),
		MaxAttempts:  cfg.MaxAttempts,
		Scope:        cfg.Scope,
		Interfaces:   append([]string(nil), cfg.Interfaces...),
		HookCommand:  cfg.HookCommand,
		HookTimeout:  cfg.HookTimeout.Duration(),
		BackoffCap:   cfg.BackoffCap.Duration(),
		IntentWindow: cfg.IntentWindow.Duration(),
	}.Normalize()
}

func (d *Daemon) maybeRecover(now time.Time) {
	if d.desktopMode() {
		return
	}
	d.mu.Lock()
	eng := d.recoveryEngineLocked()
	obs := d.recoveryObservationsLocked(now, eng)
	due := eng.Tick(now, obs)
	byName := map[string]recovery.Observation{}
	for _, ob := range obs {
		byName[ob.Name] = ob
	}
	d.mu.Unlock()

	for _, name := range due {
		ob := byName[name]
		go func() {
			d.logRecovery(eng.Recover(now, ob, false))
		}()
	}
}

func (d *Daemon) recoveryObservationsLocked(now time.Time, eng *recovery.Engine) []recovery.Observation {
	snaps := d.snapshotsLocked(now)
	active := d.engine.Active()
	mode := d.engine.Mode()
	activeHealthy := false
	for _, snap := range snaps {
		if snap.Name == active {
			activeHealthy = snap.Healthy(d.cfg.Failover.MinSamples, d.cfg.Failover.PacketLossThreshold, d.cfg.Failover.LatencyThreshold.Duration())
			break
		}
	}
	out := make([]recovery.Observation, 0, len(snaps))
	minSamples := d.cfg.Failover.MinSamples
	for _, snap := range snaps {
		link := eng.Inspect(snap.Name)
		if !link.Exists && snap.LinkUp {
			link.Exists = true
			link.AdminUp = true
			link.OperUp = snap.LinkUp
			link.Carrier = snap.LinkUp
		}
		unhealthy := snap.Unreachable(minSamples) || (snap.Samples >= minSamples && snap.LossPct >= 100)
		out = append(out, recovery.Observation{
			Name:          snap.Name,
			Healthy:       !unhealthy,
			Active:        snap.Name == active,
			ActiveHealthy: snap.Name == active && activeHealthy,
			ManualMode:    mode == failover.ModeManual,
			Pinned:        active,
			Link:          link,
		})
	}
	return out
}

func (d *Daemon) logRecovery(ev recovery.Event) {
	if ev.Iface == "" {
		return
	}
	if ev.Result == "skipped" {
		d.log.Info("auto-recovery skipped", "iface", ev.Iface, "reason", ev.Reason)
		return
	}
	if ev.Result == "failed" {
		d.log.Warn("auto-recovery failed", "iface", ev.Iface, "step", ev.Step, "attempt", ev.Attempt, "err", ev.Reason)
		if hint := recovery.PermissionHint(fmt.Errorf("%s", ev.Reason)); hint != "" {
			d.log.Warn("auto-recovery USB reset permission", "hint", hint)
		}
		return
	}
	d.log.Info("auto-recovery completed", "iface", ev.Iface, "step", ev.Step, "attempt", ev.Attempt, "manual", ev.Manual)
}

func (d *Daemon) recoveryStatusLocked() api.RecoveryStatus {
	eng := d.recoveryEngineLocked()
	names := d.wanNamesLocked()
	links := map[string]recovery.LinkInfo{}
	for _, name := range names {
		links[name] = eng.Inspect(name)
	}
	st := eng.Status(names, links)
	return toAPIRecovery(st)
}

func toAPIRecovery(st recovery.Status) api.RecoveryStatus {
	out := api.RecoveryStatus{
		Enabled:      st.Enabled,
		After:        st.After,
		Cooldown:     st.Cooldown,
		MaxAttempts:  st.MaxAttempts,
		Scope:        st.Scope,
		Interfaces:   append([]string(nil), st.Interfaces...),
		HookCommand:  st.HookCommand,
		HookTimeout:  st.HookTimeout,
		BackoffCap:   st.BackoffCap,
		IntentWindow: st.IntentWindow,
		Links:        []api.RecoveryLinkStatus{},
		Events:       []api.RecoveryEvent{},
	}
	for _, link := range st.Links {
		out.Links = append(out.Links, api.RecoveryLinkStatus{
			Name:                link.Name,
			State:               link.State,
			Reason:              link.Reason,
			USB:                 link.USB,
			ConsecutiveAttempts: link.ConsecutiveAttempts,
			LastAttemptAt:       link.LastAttemptAt,
			LastStep:            link.LastStep,
			LastResult:          link.LastResult,
			NextEligibleAt:      link.NextEligibleAt,
			StalledSince:        link.StalledSince,
			Paused:              link.Paused,
		})
	}
	for _, ev := range st.Events {
		out.Events = append(out.Events, api.RecoveryEvent{
			Time:    ev.Time,
			Iface:   ev.Iface,
			Step:    ev.Step,
			Attempt: ev.Attempt,
			Result:  ev.Result,
			Reason:  ev.Reason,
			Manual:  ev.Manual,
		})
	}
	return out
}

// Recovery returns live USB / modem auto-recovery status.
func (d *Daemon) Recovery() api.RecoveryStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.recoveryStatusLocked()
}

// UpdateRecovery changes the live policy and optionally triggers one interface.
func (d *Daemon) UpdateRecovery(req api.RecoveryRequest) error {
	d.mu.Lock()
	d.cfg.NormalizeRecovery()
	if req.Enabled != nil {
		d.cfg.Recovery.Enabled = config.BoolPtr(*req.Enabled)
	}
	if req.After != nil {
		dur, err := time.ParseDuration(strings.TrimSpace(*req.After))
		if err != nil || dur <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("recovery.after must be a duration such as 30s")
		}
		d.cfg.Recovery.After = config.Duration(dur)
	}
	if req.Cooldown != nil {
		dur, err := time.ParseDuration(strings.TrimSpace(*req.Cooldown))
		if err != nil || dur <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("recovery.cooldown must be a duration such as 120s")
		}
		d.cfg.Recovery.Cooldown = config.Duration(dur)
	}
	if req.MaxAttempts != nil {
		d.cfg.Recovery.MaxAttempts = *req.MaxAttempts
	}
	if req.Scope != nil {
		d.cfg.Recovery.Scope = strings.ToLower(strings.TrimSpace(*req.Scope))
	}
	if req.Interfaces != nil {
		d.cfg.Recovery.Interfaces = append([]string(nil), (*req.Interfaces)...)
	}
	if req.HookCommand != nil {
		d.cfg.Recovery.HookCommand = strings.TrimSpace(*req.HookCommand)
	}
	d.cfg.NormalizeRecovery()
	tmp := config.Config{Recovery: d.cfg.Recovery}
	tmp.NormalizeRecovery()
	if err := tmp.ValidateRecoveryOnly(); err != nil {
		d.mu.Unlock()
		return err
	}
	path := d.cfgPath
	rec := d.cfg.Recovery
	eng := d.recoveryEngineLocked()
	trigger := strings.TrimSpace(req.Trigger)
	var ob recovery.Observation
	if trigger != "" {
		obs := d.recoveryObservationsLocked(d.clock(), eng)
		found := false
		for _, item := range obs {
			if strings.EqualFold(item.Name, trigger) {
				ob = item
				found = true
				break
			}
		}
		if !found {
			ob = recovery.Observation{Name: trigger, Link: eng.Inspect(trigger)}
		}
	}
	now := d.clock()
	d.mu.Unlock()

	settingsChanged := req.Enabled != nil || req.After != nil || req.Cooldown != nil || req.MaxAttempts != nil || req.Scope != nil || req.Interfaces != nil || req.HookCommand != nil
	if path != "" && settingsChanged {
		if err := config.UpdateRecovery(path, rec); err != nil {
			d.log.Warn("could not persist recovery settings to config.yaml; keeping the runtime setting", "path", path, "err", err)
		}
	}
	if trigger != "" {
		ev := eng.Recover(now, ob, true)
		d.logRecovery(ev)
		if ev.Result == "skipped" || ev.Result == "failed" {
			return fmt.Errorf("%s", ev.Reason)
		}
	}
	return d.persistRuntimeState()
}
