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
	RoleStandby Role = "standby"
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
	Chain            []string
	MinSamples       int
	LossThreshold    float64
	LatencyThreshold time.Duration
	Cooldown         time.Duration
	RecoveryWindow   time.Duration
}

func (s Settings) chain() []string {
	if len(s.Chain) > 0 {
		return s.Chain
	}
	out := make([]string, 0, 2)
	if s.PrimaryName != "" {
		out = append(out, s.PrimaryName)
	}
	if s.BackupName != "" && s.BackupName != s.PrimaryName {
		out = append(out, s.BackupName)
	}
	return out
}

// Decision is the engine output for one evaluation tick.
type Decision struct {
	Switch bool
	From   string
	To     string
	Reason string
}

// Engine is a deterministic multi-WAN failover state machine.
type Engine struct {
	settings Settings
	mode     Mode
	active   string

	lastSwitch    time.Time
	cooldownUntil time.Time
	healthySince  map[string]time.Time
	started       bool
	hold          bool
	backupBlocked bool
	blockedIfaces map[string]bool
}

func New(settings Settings) *Engine {
	if settings.MinSamples < 1 {
		settings.MinSamples = 5
	}
	if len(settings.Chain) == 0 {
		settings.Chain = settings.chain()
	}
	active := settings.PrimaryName
	if active == "" && len(settings.Chain) > 0 {
		active = settings.Chain[0]
	}
	return &Engine{
		settings:      settings,
		mode:          ModeAuto,
		active:        active,
		healthySince:  map[string]time.Time{},
		blockedIfaces: map[string]bool{},
	}
}

func (e *Engine) Mode() Mode     { return e.mode }
func (e *Engine) Active() string { return e.active }
func (e *Engine) LastSwitch() time.Time {
	return e.lastSwitch
}

func (e *Engine) Settings() Settings { return e.settings }

func (e *Engine) Chain() []string {
	return append([]string(nil), e.settings.chain()...)
}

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
	if len(s.Chain) == 0 {
		s.Chain = e.settings.Chain
	}
	if len(s.Chain) == 0 {
		s.Chain = s.chain()
	}
	e.settings = s
}

// SetChain replaces the ordered priority list. The active interface is kept
// when it is still present; otherwise the engine falls back to the first WAN.
func (e *Engine) SetChain(chain []string) {
	if len(chain) == 0 {
		return
	}
	e.settings.Chain = append([]string(nil), chain...)
	e.settings.PrimaryName = chain[0]
	e.settings.BackupName = chain[len(chain)-1]
	if e.indexOf(e.active) < 0 {
		e.active = chain[0]
	}
}

// SetHold freezes automatic switches, used by the failover self-test.
func (e *Engine) SetHold(hold bool) { e.hold = hold }

// Hold reports whether automatic switching is frozen.
func (e *Engine) Hold() bool { return e.hold }

// SetBackupBlocked prevents automatic failover onto the backup WAN.
func (e *Engine) SetBackupBlocked(blocked bool) { e.backupBlocked = blocked }

// BackupBlocked reports whether automatic failover to backup is paused.
func (e *Engine) BackupBlocked() bool { return e.backupBlocked }

// SetBlockedInterfaces prevents automatic failover onto the named WANs.
func (e *Engine) SetBlockedInterfaces(names []string) {
	e.blockedIfaces = map[string]bool{}
	for _, name := range names {
		if name != "" {
			e.blockedIfaces[name] = true
		}
	}
}

// SetBackupName updates the live backup interface after USB re-enumeration.
func (e *Engine) SetBackupName(name string) {
	old := e.settings.BackupName
	if name == "" || name == old {
		return
	}
	e.settings.BackupName = name
	chain := e.settings.chain()
	if len(chain) > 0 {
		chain[len(chain)-1] = name
		e.settings.Chain = chain
	}
	if e.active == old {
		e.active = name
	}
}

// SelectInitial chooses the starting interface from the first usable snapshots.
func (e *Engine) SelectInitial(now time.Time, primary, backup Snapshot) {
	e.SelectInitialAll(now, []Snapshot{primary, backup})
}

// SelectInitialAll chooses the highest-priority usable WAN.
func (e *Engine) SelectInitialAll(now time.Time, snaps []Snapshot) {
	e.started = true
	e.lastSwitch = now
	byName := indexSnapshots(snaps)
	for _, name := range e.settings.chain() {
		s, ok := byName[name]
		if !ok {
			continue
		}
		if s.CompletelyDown() {
			continue
		}
		if !s.Unreachable(e.settings.MinSamples) || s.Connectivity {
			e.active = name
			return
		}
	}
	if len(e.settings.chain()) > 0 {
		e.active = e.settings.chain()[0]
	}
}

func (e *Engine) Evaluate(now time.Time, primary, backup Snapshot) Decision {
	return e.EvaluateAll(now, []Snapshot{primary, backup})
}

func (e *Engine) EvaluateAll(now time.Time, snaps []Snapshot) Decision {
	if !e.started {
		e.SelectInitialAll(now, snaps)
	}
	e.updateHealth(now, snaps)

	if e.mode == ModeManual || e.hold {
		return Decision{}
	}

	byName := indexSnapshots(snaps)
	active, ok := byName[e.active]
	if !ok {
		active = Snapshot{Name: e.active}
	}

	if active.Unreachable(e.settings.MinSamples) {
		if next, found := e.nextCandidate(byName, true); found {
			return e.switchTo(now, next, downReason(active))
		}
		return Decision{}
	}
	if active.Unstable(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
		if next, found := e.nextHealthyCandidate(byName); found {
			return e.switchTo(now, next, unstableReason(active, e.settings))
		}
	}

	if now.Before(e.cooldownUntil) {
		return Decision{}
	}
	if better, found := e.recoveredHigher(now, byName); found {
		return e.switchTo(now, better, fmt.Sprintf("%s recovered and remained healthy for recovery window", better))
	}
	return Decision{}
}

func (e *Engine) nextCandidate(byName map[string]Snapshot, allowConnectivity bool) (string, bool) {
	activeIdx := e.indexOf(e.active)
	chain := e.settings.chain()
	// Prefer the next lower-priority WAN, then any remaining healthy/usable WAN.
	order := make([]string, 0, len(chain))
	for i := activeIdx + 1; i < len(chain); i++ {
		order = append(order, chain[i])
	}
	for i := 0; i < len(chain); i++ {
		if i == activeIdx {
			continue
		}
		name := chain[i]
		already := false
		for _, n := range order {
			if n == name {
				already = true
				break
			}
		}
		if !already {
			order = append(order, name)
		}
	}
	for _, name := range order {
		if e.isBlocked(name) {
			continue
		}
		s := byName[name]
		if allowConnectivity {
			if s.Connectivity || !s.Unreachable(e.settings.MinSamples) {
				return name, true
			}
			continue
		}
		if s.Healthy(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
			return name, true
		}
	}
	return "", false
}

func (e *Engine) nextHealthyCandidate(byName map[string]Snapshot) (string, bool) {
	return e.nextCandidate(byName, false)
}

func (e *Engine) recoveredHigher(now time.Time, byName map[string]Snapshot) (string, bool) {
	activeIdx := e.indexOf(e.active)
	if activeIdx <= 0 {
		return "", false
	}
	chain := e.settings.chain()
	for i := 0; i < activeIdx; i++ {
		name := chain[i]
		if e.isBlocked(name) {
			continue
		}
		s := byName[name]
		if !s.Healthy(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
			continue
		}
		since := e.healthySince[name]
		if since.IsZero() || now.Sub(since) < e.settings.RecoveryWindow {
			continue
		}
		return name, true
	}
	return "", false
}

func (e *Engine) updateHealth(now time.Time, snaps []Snapshot) {
	if e.healthySince == nil {
		e.healthySince = map[string]time.Time{}
	}
	seen := map[string]bool{}
	for _, s := range snaps {
		seen[s.Name] = true
		if s.Healthy(e.settings.MinSamples, e.settings.LossThreshold, e.settings.LatencyThreshold) {
			if e.healthySince[s.Name].IsZero() {
				e.healthySince[s.Name] = now
			}
			continue
		}
		e.healthySince[s.Name] = time.Time{}
	}
	for name := range e.healthySince {
		if !seen[name] {
			delete(e.healthySince, name)
		}
	}
}

func (e *Engine) switchTo(now time.Time, to, reason string) Decision {
	from := e.active
	if from == to {
		return Decision{}
	}
	e.active = to
	e.lastSwitch = now
	e.cooldownUntil = now.Add(e.settings.Cooldown)
	return Decision{Switch: true, From: from, To: to, Reason: reason}
}

// ForceManual switches to the named interface and enters manual override mode.
func (e *Engine) ForceManual(now time.Time, target string) (Decision, error) {
	if e.indexOf(target) < 0 {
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
	case "primary":
		if e.settings.PrimaryName != "" {
			return e.settings.PrimaryName, nil
		}
		if chain := e.settings.chain(); len(chain) > 0 {
			return chain[0], nil
		}
	case "backup":
		if e.settings.BackupName != "" {
			return e.settings.BackupName, nil
		}
		if chain := e.settings.chain(); len(chain) > 0 {
			return chain[len(chain)-1], nil
		}
	}
	if e.indexOf(target) >= 0 {
		return target, nil
	}
	chain := e.settings.chain()
	return "", fmt.Errorf("unknown target %q (use primary, backup, or one of %v)", target, chain)
}

func (e *Engine) indexOf(name string) int {
	for i, n := range e.settings.chain() {
		if n == name {
			return i
		}
	}
	return -1
}

func (e *Engine) isBlocked(name string) bool {
	if e.blockedIfaces[name] {
		return true
	}
	return e.backupBlocked && name == e.settings.BackupName
}

func (e *Engine) Priority(name string) int {
	idx := e.indexOf(name)
	if idx < 0 {
		return 0
	}
	return idx + 1
}

func indexSnapshots(snaps []Snapshot) map[string]Snapshot {
	out := make(map[string]Snapshot, len(snaps))
	for _, s := range snaps {
		out[s.Name] = s
	}
	return out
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

// RoleForPriority maps a 1-based priority onto a display role.
func RoleForPriority(priority, total int) Role {
	if priority <= 1 {
		return RolePrimary
	}
	if total > 0 && priority == total {
		return RoleBackup
	}
	return RoleStandby
}
