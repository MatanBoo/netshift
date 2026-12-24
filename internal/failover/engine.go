package failover

import (
	"fmt"
	"time"
)

type Mode string

const (
	ModeAuto   Mode = "auto"
	ModeManual Mode = "manual"
)

type Role string

const (
	RolePrimary Role = "primary"
	RoleBackup  Role = "backup"
)

type State string

const (
	StateUnknown  State = "unknown"
	StateUp       State = "up"
	StateDegraded State = "degraded"
	StateDown     State = "down"
)

// Snapshot is the live health view of one WAN interface.
type Snapshot struct {
	Name         string
	Role         Role
	LinkUp       bool
	HasIP        bool
	HasGateway   bool
	Address      string
	Gateway      string
	Samples      int
	LossPct      float64
	AvgLatency   time.Duration
	P95Latency   time.Duration
	LastSuccess  bool
	Connectivity bool
}

func (s Snapshot) CompletelyDown() bool {
	return !s.LinkUp || !s.HasIP || !s.HasGateway
}

func (s Snapshot) Unreachable(minSamples int) bool {
	if s.CompletelyDown() {
		return true
	}
	return s.Samples >= minSamples && s.LossPct >= 100
}

func (s Snapshot) Classify(minSamples int, lossThreshold float64, latencyThreshold time.Duration) State {
	if s.Unreachable(minSamples) {
		return StateDown
	}
	if s.Samples < minSamples {
		if s.Connectivity || s.LastSuccess {
			return StateUp
		}
		return StateUnknown
	}
	if s.LossPct > lossThreshold || (s.AvgLatency > 0 && s.AvgLatency > latencyThreshold) {
		return StateDegraded
	}
	return StateUp
}

func (s Snapshot) Healthy(minSamples int, lossThreshold float64, latencyThreshold time.Duration) bool {
	return s.Classify(minSamples, lossThreshold, latencyThreshold) == StateUp && s.Samples >= minSamples
}

func (s Snapshot) Unstable(minSamples int, lossThreshold float64, latencyThreshold time.Duration) bool {
	if s.CompletelyDown() {
		return false
	}
	if s.Samples < minSamples {
		return false
	}
	return s.LossPct > lossThreshold || (s.AvgLatency > 0 && s.AvgLatency > latencyThreshold)
}

// Settings are the failover policy knobs.
type Settings struct {
	PrimaryName      string
	BackupName       string
	MinSamples       int
	LossThreshold    float64
	LatencyThreshold time.Duration
	Cooldown         time.Duration
	RecoveryWindow   time.Duration
}

// Decision is the engine output for one evaluation tick.
type Decision struct {
	Switch bool
	From   string
	To     string
	Reason string
}

// Engine is a deterministic dual-WAN failover state machine.
type Engine struct {
	settings Settings
	mode     Mode
	active   string

	lastSwitch          time.Time
	cooldownUntil       time.Time
	primaryHealthySince time.Time
	started             bool
	hold                bool
	backupBlocked       bool
}

func New(settings Settings) *Engine {
	if settings.MinSamples < 1 {
		settings.MinSamples = 5
	}
	return &Engine{
		settings: settings,
		mode:     ModeAuto,
		active:   settings.PrimaryName,
	}
}

func (e *Engine) Mode() Mode     { return e.mode }
func (e *Engine) Active() string { return e.active }
func (e *Engine) LastSwitch() time.Time {
	return e.lastSwitch
}

func (e *Engine) Settings() Settings { return e.settings }

// UpdateSettings applies live failover policy changes without resetting mode.
func (e *Engine) UpdateSettings(s Settings) {
	if s.MinSamples < 1 {
		s.MinSamples = e.settings.MinSamples
	}
	if s.PrimaryName == "" {
		s.PrimaryName = e.settings.PrimaryName
	}
	if s.BackupName == "" {
		s.BackupName = e.settings.BackupName
	}
	e.settings = s
}

// SetHold freezes automatic switches, used by the failover self-test.
func (e *Engine) SetHold(hold bool) { e.hold = hold }

// Hold reports whether automatic switching is frozen.
func (e *Engine) Hold() bool { return e.hold }

// SetBackupBlocked prevents automatic failover onto the backup WAN.
func (e *Engine) SetBackupBlocked(blocked bool) { e.backupBlocked = blocked }

// BackupBlocked reports whether automatic failover to backup is paused.
func (e *Engine) BackupBlocked() bool { return e.backupBlocked }

// SetBackupName updates the live backup interface after USB re-enumeration.
func (e *Engine) SetBackupName(name string) {
	old := e.settings.BackupName
	if name == "" || name == old {
		return
	}
	e.settings.BackupName = name
	if e.active == old {
		e.active = name
	}
}

// SelectInitial chooses the starting interface from the first usable snapshots.
func (e *Engine) SelectInitial(now time.Time, primary, backup Snapshot) {
	e.started = true
	e.lastSwitch = now
	switch {
	case !primary.Unreachable(e.settings.MinSamples):
		e.active = e.settings.PrimaryName
	case backup.Connectivity || !backup.Unreachable(e.settings.MinSamples):
		e.active = e.settings.BackupName
	default:
		e.active = e.settings.PrimaryName
	}
}

func (e *Engine) Evaluate(now time.Time, primary, backup Snapshot) Decision {
	if !e.started {
		e.SelectInitial(now, primary, backup)
	}
	e.updatePrimaryHealth(now, primary)

	if e.mode == ModeManual || e.hold {
		return Decision{}
	}

	if e.active == e.settings.PrimaryName {
		return e.evaluateOnPrimary(now, primary, backup)
	}
	return e.evaluateOnBackup(now, primary, backup)
}

func (e *Engine) evaluateOnPrimary(now time.Time, primary, backup Snapshot) Decision {
	if primary.Unreachable(e.settings.MinSamples) {
		if e.backupBlocked {
			return Decision{}
		}
		if backup.Connectivity || !backup.Unreachable(e.settings.MinSamples) {
			return e.switchTo(now, e.settings.BackupName, downReason(primary))
		}
		return Decision{}
	}
	if primary.Unstable(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
		if e.backupBlocked {
			return Decision{}
		}
		if backup.Healthy(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
			return e.switchTo(now, e.settings.BackupName, unstableReason(primary, e.settings))
		}
	}
	return Decision{}
}

func (e *Engine) evaluateOnBackup(now time.Time, primary, backup Snapshot) Decision {
	if now.Before(e.cooldownUntil) {
		return Decision{}
	}
	if !primary.Healthy(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
		return Decision{}
	}
	if e.primaryHealthySince.IsZero() {
		return Decision{}
	}
	if now.Sub(e.primaryHealthySince) < e.settings.RecoveryWindow {
		return Decision{}
	}
	return e.switchTo(now, e.settings.PrimaryName, "primary recovered and remained healthy for recovery window")
}

func (e *Engine) updatePrimaryHealth(now time.Time, primary Snapshot) {
	if primary.Healthy(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
		if e.primaryHealthySince.IsZero() {
			e.primaryHealthySince = now
		}
		return
	}
	e.primaryHealthySince = time.Time{}
}

func (e *Engine) switchTo(now time.Time, to, reason string) Decision {
	from := e.active
	if from == to {
		return Decision{}
	}
	e.active = to
	e.lastSwitch = now
	e.cooldownUntil = now.Add(e.settings.Cooldown)
	if to == e.settings.BackupName {
		e.primaryHealthySince = time.Time{}
	}
	return Decision{Switch: true, From: from, To: to, Reason: reason}
}

// ForceManual switches to the named interface and enters manual override mode.
func (e *Engine) ForceManual(now time.Time, target string) (Decision, error) {
	if target != e.settings.PrimaryName && target != e.settings.BackupName {
		return Decision{}, fmt.Errorf("unknown interface %q", target)
	}
	e.mode = ModeManual
	if e.active == target {
		return Decision{From: e.active, To: target, Reason: "manual override already on requested interface"}, nil
	}
	dec := e.switchTo(now, target, "manual override")
	return dec, nil
}

// EnableAuto leaves manual override and returns to automatic failover.
func (e *Engine) EnableAuto() {
	e.mode = ModeAuto
}

func (e *Engine) ResolveTarget(target string) (string, error) {
	switch target {
	case "primary", e.settings.PrimaryName:
		return e.settings.PrimaryName, nil
	case "backup", e.settings.BackupName:
		return e.settings.BackupName, nil
	default:
		return "", fmt.Errorf("unknown target %q (use primary, backup, %s, or %s)", target, e.settings.PrimaryName, e.settings.BackupName)
	}
}

func downReason(s Snapshot) string {
	switch {
	case !s.LinkUp:
		return fmt.Sprintf("%s link down", s.Name)
	case !s.HasIP:
		return fmt.Sprintf("%s missing IPv4 address", s.Name)
	case !s.HasGateway:
		return fmt.Sprintf("%s missing default gateway", s.Name)
	default:
		return fmt.Sprintf("%s unreachable (100%% probe loss)", s.Name)
	}
}

func unstableReason(s Snapshot, settings Settings) string {
	if s.LossPct > settings.LossThreshold {
		return fmt.Sprintf("%s sustained packet loss %.1f%% > %.1f%%", s.Name, s.LossPct, settings.LossThreshold)
	}
	return fmt.Sprintf("%s sustained latency %s > %s", s.Name, s.AvgLatency, settings.LatencyThreshold)
}
