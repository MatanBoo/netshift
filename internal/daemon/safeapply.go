package daemon

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/route"
)

const (
	defaultConfirmTimeout = 60 * time.Second
	minConfirmTimeout     = 5 * time.Second
	maxConfirmTimeout     = 10 * time.Minute
)

type pendingApplyRuntime struct {
	state config.PendingApply
	timer *time.Timer
}

func (d *Daemon) pendingPathLocked() string {
	return config.PendingApplyPath(d.cfg.StateFile)
}

func (d *Daemon) ConfigDocument() (api.ConfigDocument, error) {
	d.mu.Lock()
	path := d.cfgPath
	d.mu.Unlock()
	if strings.TrimSpace(path) == "" {
		return api.ConfigDocument{}, fmt.Errorf("config path is not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return api.ConfigDocument{}, err
	}
	return api.ConfigDocument{Path: path, YAML: string(data)}, nil
}

func (d *Daemon) ValidateConfigYAML(yamlText string) error {
	_, err := config.LoadBytes("candidate", []byte(yamlText))
	return err
}

func (d *Daemon) ApplyConfig(req api.ConfigApplyRequest) (api.ConfigApplyStatus, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	yamlText := req.YAML
	if strings.TrimSpace(yamlText) == "" {
		return api.ConfigApplyStatus{}, fmt.Errorf("yaml is required")
	}
	if _, err := config.LoadBytes("candidate", []byte(yamlText)); err != nil {
		return api.ConfigApplyStatus{}, err
	}

	timeout := defaultConfirmTimeout
	if strings.TrimSpace(req.Timeout) != "" {
		parsed, err := time.ParseDuration(req.Timeout)
		if err != nil {
			return api.ConfigApplyStatus{}, fmt.Errorf("timeout must be a duration such as 60s")
		}
		timeout = parsed
	}
	if req.Confirm {
		if timeout < minConfirmTimeout {
			timeout = minConfirmTimeout
		}
		if timeout > maxConfirmTimeout {
			timeout = maxConfirmTimeout
		}
	}

	d.mu.Lock()
	if d.pendingApply != nil && d.pendingApply.state.Pending {
		d.mu.Unlock()
		return api.ConfigApplyStatus{}, fmt.Errorf("a safe apply is already pending; confirm or rollback first")
	}
	cfgPath := d.cfgPath
	statePath := d.cfg.StateFile
	d.mu.Unlock()

	prevYAML := ""
	if cfgPath != "" {
		if data, err := os.ReadFile(cfgPath); err == nil {
			prevYAML = string(data)
		}
	}
	prevState := ""
	if statePath != "" {
		if data, err := os.ReadFile(statePath); err == nil {
			prevState = string(data)
		}
	}

	if req.Confirm && prevYAML == "" {
		return api.ConfigApplyStatus{}, fmt.Errorf("safe apply needs a readable current config to roll back to")
	}
	if err := d.writeAndReload([]byte(yamlText)); err != nil {
		if prevYAML != "" {
			_ = d.writeAndReload([]byte(prevYAML))
		}
		return api.ConfigApplyStatus{}, err
	}

	if !req.Confirm {
		d.recordConfigEvent("apply", "config applied")
		return d.ConfigApplyStatus(), nil
	}

	now := d.clock()
	pending := config.PendingApply{
		Pending:        true,
		Deadline:       now.Add(timeout).UTC(),
		TimeoutSeconds: int(timeout / time.Second),
		ConfigPath:     cfgPath,
		PreviousYAML:   prevYAML,
		AppliedYAML:    yamlText,
		PreviousState:  prevState,
		AppliedAt:      now.UTC(),
	}
	d.mu.Lock()
	d.pendingApply = &pendingApplyRuntime{state: pending}
	path := d.pendingPathLocked()
	d.mu.Unlock()
	if err := config.SavePendingApply(path, pending); err != nil {
		if _, rbErr := d.rollbackPendingLocked("rollback", "safe apply rolled back because pending state could not be persisted"); rbErr != nil {
			d.log.Warn("rollback after pending persist failure failed", "err", rbErr)
		}
		return api.ConfigApplyStatus{}, fmt.Errorf("persist pending safe-apply: %w", err)
	}
	d.armPendingTimer(timeout)
	d.recordConfigEvent("safe-apply", fmt.Sprintf("safe apply started; confirm within %s", timeout))
	return d.ConfigApplyStatus(), nil
}

func (d *Daemon) ConfirmConfig() (api.ConfigApplyStatus, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	d.mu.Lock()
	pending := d.pendingApply
	if pending == nil || !pending.state.Pending {
		d.mu.Unlock()
		return api.ConfigApplyStatus{}, fmt.Errorf("no pending safe apply to confirm")
	}
	if pending.timer != nil {
		pending.timer.Stop()
	}
	path := d.pendingPathLocked()
	d.pendingApply = nil
	d.mu.Unlock()
	_ = config.ClearPendingApply(path)
	d.recordConfigEvent("confirm", "safe apply confirmed")
	return d.ConfigApplyStatus(), nil
}

func (d *Daemon) RollbackConfig() (api.ConfigApplyStatus, error) {
	return d.rollbackPending("rollback", "safe apply rolled back")
}

func (d *Daemon) ConfigApplyStatus() api.ConfigApplyStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.configApplyStatusLocked()
}

func (d *Daemon) configApplyStatusLocked() api.ConfigApplyStatus {
	st := api.ConfigApplyStatus{ConfigPath: d.cfgPath}
	if d.pendingApply == nil || !d.pendingApply.state.Pending {
		return st
	}
	remain := d.pendingApply.state.Deadline.Sub(d.clock()).Seconds()
	if remain < 0 {
		remain = 0
	}
	st.Pending = true
	st.RemainingSeconds = remain
	st.TimeoutSeconds = d.pendingApply.state.TimeoutSeconds
	st.Deadline = d.pendingApply.state.Deadline.UTC().Format(time.RFC3339)
	return st
}

func (d *Daemon) resumePendingApply() {
	d.mu.Lock()
	path := d.pendingPathLocked()
	d.mu.Unlock()
	pending, err := config.LoadPendingApply(path)
	if err != nil {
		d.log.Warn("failed to load pending safe-apply", "err", err)
		return
	}
	if !pending.Pending {
		return
	}
	remain := pending.Deadline.Sub(d.clock())
	d.mu.Lock()
	d.pendingApply = &pendingApplyRuntime{state: pending}
	d.mu.Unlock()
	if remain <= 0 {
		if _, err := d.rollbackPending("auto-rollback", "safe apply auto-rolled back after daemon restart"); err != nil {
			d.log.Warn("pending safe-apply rollback failed", "err", err)
		}
		return
	}
	d.armPendingTimer(remain)
	d.log.Info("resumed pending safe-apply rollback timer", "remaining", remain.Truncate(time.Second))
}

func (d *Daemon) armPendingTimer(timeout time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pendingApply == nil {
		return
	}
	if d.pendingApply.timer != nil {
		d.pendingApply.timer.Stop()
	}
	d.pendingApply.timer = time.AfterFunc(timeout, func() {
		if _, err := d.rollbackPending("auto-rollback", "safe apply auto-rolled back"); err != nil {
			d.log.Warn("automatic config rollback failed", "err", err)
		}
	})
}

func (d *Daemon) rollbackPending(mode, reason string) (api.ConfigApplyStatus, error) {
	d.applyMu.Lock()
	defer d.applyMu.Unlock()
	return d.rollbackPendingLocked(mode, reason)
}

func (d *Daemon) rollbackPendingLocked(mode, reason string) (api.ConfigApplyStatus, error) {
	d.mu.Lock()
	pending := d.pendingApply
	if pending == nil || !pending.state.Pending {
		d.mu.Unlock()
		return api.ConfigApplyStatus{}, fmt.Errorf("no pending safe apply to roll back")
	}
	if pending.timer != nil {
		pending.timer.Stop()
	}
	snap := pending.state
	path := d.pendingPathLocked()
	statePath := d.cfg.StateFile
	d.mu.Unlock()

	if snap.PreviousYAML != "" {
		if err := d.writeAndReload([]byte(snap.PreviousYAML)); err != nil {
			d.log.Warn("rollback reload failed", "err", err)
			d.armPendingTimer(30 * time.Second)
			return api.ConfigApplyStatus{}, err
		}
	}
	if statePath != "" && snap.PreviousState != "" {
		_ = os.WriteFile(statePath, []byte(snap.PreviousState), 0o600)
		_ = d.LoadRuntimeState()
		d.mu.Lock()
		probeCtx := d.probeCtx
		d.mu.Unlock()
		if probeCtx != nil {
			d.startMissingProbeLoops(probeCtx)
		}
	}
	d.mu.Lock()
	d.pendingApply = nil
	d.mu.Unlock()
	_ = config.ClearPendingApply(path)
	d.ensureDefaultRoute("config-rollback")
	d.recordConfigEvent(mode, reason)
	return d.ConfigApplyStatus(), nil
}

func (d *Daemon) writeAndReload(yamlBytes []byte) error {
	if len(strings.TrimSpace(string(yamlBytes))) == 0 {
		return fmt.Errorf("config document is empty")
	}
	cfg, err := config.LoadBytes("apply", yamlBytes)
	if err != nil {
		return err
	}
	d.mu.Lock()
	prev := d.cfg
	prevIfaces := d.cfg.ChainNames()
	cfgPath := d.cfgPath
	d.mu.Unlock()
	cfg = preserveOmittedUISettings(prev, cfg, yamlBytes)
	if cfgPath != "" {
		if err := os.WriteFile(cfgPath, yamlBytes, 0o600); err != nil {
			return err
		}
	}
	if err := d.reloadConfig(cfg); err != nil {
		return err
	}
	d.dropRemovedInterfaceRoutes(removedInterfaceNames(prevIfaces, cfg.ChainNames()))
	return d.persistRuntimeState()
}

func (d *Daemon) reloadConfig(cfg config.Config) error {
	d.mu.Lock()
	d.cfg = cfg
	d.configuredPrimary = cfg.Interfaces.Primary.Name
	d.configuredBackup = cfg.Interfaces.Backup.Name
	d.autoDHCP = cfg.AutoDHCP
	if d.desktopProfileLocked() {
		d.desktop = true
		d.autoDHCP = false
		d.cfg.AutoDHCP = false
	}
	d.ecoStandby = cfg.EcoStandby
	d.cfg.EcoStandby = d.ecoStandby
	if d.notify != nil {
		d.notify.SetConfig(cfg.Notifications)
	}
	d.rebuildIfacesLocked()
	d.syncEngineSettingsLocked()
	d.refreshManagersLocked()
	probeCtx := d.probeCtx
	d.mu.Unlock()
	if probeCtx != nil {
		d.startMissingProbeLoops(probeCtx)
	}
	if err := d.applyCurrentRoutes(); err != nil {
		d.ensureDefaultRoute("config-reload")
		return err
	}
	d.ensureDefaultRoute("config-reload")
	return nil
}

func removedInterfaceNames(prev, next []string) []string {
	keep := map[string]bool{}
	for _, name := range next {
		keep[name] = true
	}
	var removed []string
	seen := map[string]bool{}
	for _, name := range prev {
		if name == "" || keep[name] || seen[name] {
			continue
		}
		seen[name] = true
		removed = append(removed, name)
	}
	return removed
}

func (d *Daemon) dropRemovedInterfaceRoutes(ifaces []string) {
	if len(ifaces) == 0 {
		return
	}
	d.mu.Lock()
	desktop := d.desktop
	d.mu.Unlock()
	if desktop {
		// NetworkManager owns these defaults. Desktop mode never deletes them.
		return
	}
	if err := route.DropRemoved(d.routes, ifaces...); err != nil {
		d.log.Warn("could not remove stale default route after interface change", "interfaces", strings.Join(ifaces, ","), "err", err)
	}
}

func (d *Daemon) recordConfigEvent(mode, reason string) {
	ev := history.Event{
		Time:   d.clock().UTC(),
		From:   "config",
		To:     "config",
		Reason: reason,
		Mode:   mode,
	}
	if err := d.hist.Append(ev); err != nil {
		d.log.Warn("failed to persist config history", "err", err)
	}
}
