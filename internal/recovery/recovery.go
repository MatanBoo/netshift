package recovery

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	DefaultAfter         = 30 * time.Second
	DefaultCooldown      = 120 * time.Second
	DefaultMaxAttempts   = 5
	DefaultBackoffCap    = 15 * time.Minute
	DefaultIntentWindow  = 60 * time.Second
	DefaultHookTimeout   = 15 * time.Second
	DefaultBouncePause   = 400 * time.Millisecond
	DefaultInternalGrace = 3 * time.Second
	MaxEvents            = 40

	ScopeUSB = "usb"
	ScopeAll = "all"

	StepBounce = "bounce"
	StepUSB    = "usb_reset"
	StepHook   = "hook"

	StateIdle       = "idle"
	StateWatching   = "watching"
	StateCooldown   = "cooldown"
	StatePaused     = "paused"
	StateManual     = "manually-disconnected"
	StateRecovering = "recovering"
	StateDisabled   = "disabled"
	StateSkipped    = "skipped"

	ReasonManualDisconnect = "skipped: appears manually disconnected"
	ReasonAdminDown        = "skipped: interface is administratively down"
	ReasonAbsent           = "skipped: interface is unplugged or absent"
	ReasonUSBDetached      = "skipped: USB device is detached"
	ReasonRFKill           = "skipped: rfkill soft-blocked"
	ReasonNMDisconnected   = "skipped: NetworkManager reports disconnected"
	ReasonNMUnmanaged      = "skipped: NetworkManager reports unmanaged"
	ReasonManualMode       = "skipped: manual mode is pinning a different interface"
	ReasonActiveHealthy    = "skipped: currently active healthy interface"
	ReasonOutOfScope       = "skipped: interface is outside recovery scope"
	ReasonNoCarrier        = "skipped: link has no carrier"
	ReasonDisabled         = "skipped: auto-recovery is disabled"
	ReasonHealthy          = "healthy"
	ReasonWaiting          = "waiting for stall threshold"
	ReasonCooldown         = "cooldown"
	ReasonMaxAttempts      = "max consecutive attempts reached"
)

// Settings is the live auto-recovery policy.
type Settings struct {
	Enabled      bool
	After        time.Duration
	Cooldown     time.Duration
	MaxAttempts  int
	Scope        string
	Interfaces   []string
	HookCommand  string
	HookTimeout  time.Duration
	BackoffCap   time.Duration
	IntentWindow time.Duration
}

// DefaultSettings returns the built-in policy used when YAML omits recovery.
func DefaultSettings() Settings {
	return Settings{
		Enabled:      true,
		After:        DefaultAfter,
		Cooldown:     DefaultCooldown,
		MaxAttempts:  DefaultMaxAttempts,
		Scope:        ScopeUSB,
		HookTimeout:  DefaultHookTimeout,
		BackoffCap:   DefaultBackoffCap,
		IntentWindow: DefaultIntentWindow,
	}
}

// Normalize fills omitted recovery defaults.
func (s Settings) Normalize() Settings {
	if s.After <= 0 {
		s.After = DefaultAfter
	}
	if s.Cooldown <= 0 {
		s.Cooldown = DefaultCooldown
	}
	if s.MaxAttempts <= 0 {
		s.MaxAttempts = DefaultMaxAttempts
	}
	scope := strings.ToLower(strings.TrimSpace(s.Scope))
	switch scope {
	case "", ScopeUSB:
		s.Scope = ScopeUSB
	case ScopeAll:
		s.Scope = ScopeAll
	default:
		s.Scope = scope
	}
	if s.HookTimeout <= 0 {
		s.HookTimeout = DefaultHookTimeout
	}
	if s.BackoffCap <= 0 {
		s.BackoffCap = DefaultBackoffCap
	}
	if s.IntentWindow <= 0 {
		s.IntentWindow = DefaultIntentWindow
	}
	cleaned := make([]string, 0, len(s.Interfaces))
	seen := map[string]bool{}
	for _, raw := range s.Interfaces {
		name := strings.TrimSpace(raw)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		cleaned = append(cleaned, name)
	}
	s.Interfaces = cleaned
	s.HookCommand = strings.TrimSpace(s.HookCommand)
	return s
}

// LinkInfo is the kernel / sysfs view used to distinguish a hang from a user disconnect.
type LinkInfo struct {
	Name        string
	Exists      bool
	AdminUp     bool
	Carrier     bool
	OperUp      bool
	USB         bool
	USBAttached bool
	USBSysPath  string
	USBDevPath  string
	SoftBlocked bool
	NMState     string
	Tethered    bool
}

// Observation is one WAN snapshot fed to the recovery engine.
type Observation struct {
	Name          string
	Healthy       bool
	LossPct       float64
	Active        bool
	ActiveHealthy bool
	ManualMode    bool
	Pinned        string
	Link          LinkInfo
}

// Event is one recovery attempt or skip recorded for the UI and CLI.
type Event struct {
	Time    time.Time `json:"time"`
	Iface   string    `json:"iface"`
	Step    string    `json:"step,omitempty"`
	Attempt int       `json:"attempt,omitempty"`
	Result  string    `json:"result"`
	Reason  string    `json:"reason,omitempty"`
	Manual  bool      `json:"manual,omitempty"`
}

// IfaceStatus is live recovery state for one interface.
type IfaceStatus struct {
	Name                string     `json:"name"`
	State               string     `json:"state"`
	Reason              string     `json:"reason,omitempty"`
	USB                 bool       `json:"usb,omitempty"`
	ConsecutiveAttempts int        `json:"consecutive_attempts"`
	LastAttemptAt       *time.Time `json:"last_attempt_at,omitempty"`
	LastStep            string     `json:"last_step,omitempty"`
	LastResult          string     `json:"last_result,omitempty"`
	NextEligibleAt      *time.Time `json:"next_eligible_at,omitempty"`
	StalledSince        *time.Time `json:"stalled_since,omitempty"`
	Paused              bool       `json:"paused"`
}

// Status is the live auto-recovery snapshot.
type Status struct {
	Enabled      bool          `json:"enabled"`
	After        string        `json:"after"`
	Cooldown     string        `json:"cooldown"`
	MaxAttempts  int           `json:"max_attempts"`
	Scope        string        `json:"scope"`
	Interfaces   []string      `json:"interfaces,omitempty"`
	HookCommand  string        `json:"hook_command,omitempty"`
	HookTimeout  string        `json:"hook_timeout,omitempty"`
	BackoffCap   string        `json:"backoff_cap,omitempty"`
	IntentWindow string        `json:"intent_window,omitempty"`
	Links        []IfaceStatus `json:"links"`
	Events       []Event       `json:"events"`
}

// Host performs inspect and recovery actions. Tests inject a fake.
type Host interface {
	Inspect(iface string) LinkInfo
	Bounce(iface string, pause time.Duration) error
	RenewDHCP(iface string) error
	ResetUSB(info LinkInfo) error
	RunHook(command, iface string, attempt int, reason string, timeout time.Duration) error
}

type ifaceState struct {
	name          string
	stalledSince  time.Time
	consecutive   int
	lastAttempt   time.Time
	lastStep      string
	lastResult    string
	nextEligible  time.Time
	paused        bool
	pauseReason   string
	internalUntil time.Time
	watchUntil    time.Time
	recovering    bool
	lastSkip      string
}

// Engine tracks stall timers, intent latches, and progressive recovery.
type Engine struct {
	mu       sync.Mutex
	settings Settings
	host     Host
	ifaces   map[string]*ifaceState
	events   []Event
	now      func() time.Time
	pause    time.Duration
}

// New returns an engine with default settings.
func New(host Host) *Engine {
	return &Engine{
		settings: DefaultSettings(),
		host:     host,
		ifaces:   map[string]*ifaceState{},
		now:      time.Now,
		pause:    DefaultBouncePause,
	}
}

// SetHost replaces the recovery host. Used by tests.
func (e *Engine) SetHost(host Host) {
	e.mu.Lock()
	e.host = host
	e.mu.Unlock()
}

// SetNow overrides the clock. Used by tests.
func (e *Engine) SetNow(now func() time.Time) {
	e.mu.Lock()
	if now == nil {
		e.now = time.Now
	} else {
		e.now = now
	}
	e.mu.Unlock()
}

// SetBouncePause overrides the down/up pause. Used by tests.
func (e *Engine) SetBouncePause(d time.Duration) {
	e.mu.Lock()
	e.pause = d
	e.mu.Unlock()
}

// SetSettings replaces the live policy.
func (e *Engine) SetSettings(s Settings) {
	e.mu.Lock()
	e.settings = s.Normalize()
	e.mu.Unlock()
}

// Settings returns the live policy.
func (e *Engine) Settings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.settings
}

// Inspect asks the recovery host for the current link view.
func (e *Engine) Inspect(iface string) LinkInfo {
	e.mu.Lock()
	host := e.host
	e.mu.Unlock()
	if host == nil {
		return LinkInfo{Name: iface}
	}
	return host.Inspect(iface)
}

func (e *Engine) clock() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func (e *Engine) stateLocked(name string) *ifaceState {
	if e.ifaces == nil {
		e.ifaces = map[string]*ifaceState{}
	}
	st, ok := e.ifaces[name]
	if !ok {
		st = &ifaceState{name: name}
		e.ifaces[name] = st
	}
	return st
}

// Tick evaluates every observation and returns interfaces that should recover now.
func (e *Engine) Tick(now time.Time, obs []Observation) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if now.IsZero() {
		now = e.clock()
	}
	settings := e.settings.Normalize()
	var due []string
	seen := map[string]bool{}
	for _, ob := range obs {
		name := strings.TrimSpace(ob.Name)
		if name == "" {
			continue
		}
		seen[name] = true
		st := e.stateLocked(name)
		e.refreshIntentLocked(now, st, ob)
		if ob.Healthy && ob.Link.AdminUp && ob.Link.Exists {
			e.resetHealthyLocked(st)
			continue
		}
		reason := e.skipReasonLocked(settings, ob, st, now, false)
		if reason != "" {
			st.lastSkip = reason
			if reason != ReasonWaiting && reason != ReasonCooldown && reason != ReasonMaxAttempts {
				st.stalledSince = time.Time{}
			}
			continue
		}
		if st.stalledSince.IsZero() {
			st.stalledSince = now
		}
		if now.Sub(st.stalledSince) < settings.After {
			st.lastSkip = ReasonWaiting
			continue
		}
		if st.recovering {
			continue
		}
		due = append(due, name)
	}
	for name, st := range e.ifaces {
		if !seen[name] {
			st.stalledSince = time.Time{}
		}
	}
	return due
}

func (e *Engine) refreshIntentLocked(now time.Time, st *ifaceState, ob Observation) {
	link := ob.Link
	internal := !st.internalUntil.IsZero() && now.Before(st.internalUntil)
	if st.recovering || internal {
		return
	}
	if !st.watchUntil.IsZero() && now.Before(st.watchUntil) {
		if !link.Exists || !link.AdminUp {
			st.paused = true
			st.pauseReason = ReasonManualDisconnect
			st.watchUntil = time.Time{}
			st.stalledSince = time.Time{}
			e.appendEventLocked(Event{
				Time:   now,
				Iface:  st.name,
				Result: "paused",
				Reason: ReasonManualDisconnect,
			})
		}
		return
	}
	if !st.watchUntil.IsZero() && !now.Before(st.watchUntil) {
		st.watchUntil = time.Time{}
	}
}

func (e *Engine) resetHealthyLocked(st *ifaceState) {
	st.stalledSince = time.Time{}
	st.consecutive = 0
	st.nextEligible = time.Time{}
	st.paused = false
	st.pauseReason = ""
	st.lastSkip = ReasonHealthy
	st.watchUntil = time.Time{}
}

func (e *Engine) skipReasonLocked(settings Settings, ob Observation, st *ifaceState, now time.Time, manual bool) string {
	if !manual && !settings.Enabled {
		return ReasonDisabled
	}
	if st.paused && !manual {
		if st.pauseReason != "" {
			return st.pauseReason
		}
		return ReasonManualDisconnect
	}
	link := ob.Link
	if !link.Exists {
		return ReasonAbsent
	}
	if !link.AdminUp {
		return ReasonAdminDown
	}
	if link.USB && !link.USBAttached {
		return ReasonUSBDetached
	}
	if link.SoftBlocked {
		return ReasonRFKill
	}
	switch strings.ToLower(strings.TrimSpace(link.NMState)) {
	case "disconnected":
		return ReasonNMDisconnected
	case "unmanaged":
		return ReasonNMUnmanaged
	}
	if !link.Carrier && !link.OperUp && !link.Tethered {
		return ReasonNoCarrier
	}
	if ob.ManualMode {
		pinned := strings.TrimSpace(ob.Pinned)
		if pinned != "" && !strings.EqualFold(pinned, ob.Name) {
			return ReasonManualMode
		}
	}
	if ob.Active && ob.ActiveHealthy {
		return ReasonActiveHealthy
	}
	if !manual && !inScope(settings, ob.Name, link) {
		return ReasonOutOfScope
	}
	if !manual && st.consecutive >= settings.MaxAttempts {
		return ReasonMaxAttempts
	}
	if !manual && !st.nextEligible.IsZero() && now.Before(st.nextEligible) {
		return ReasonCooldown
	}
	if ob.Healthy {
		return ReasonHealthy
	}
	return ""
}

func inScope(settings Settings, name string, link LinkInfo) bool {
	if len(settings.Interfaces) > 0 {
		for _, item := range settings.Interfaces {
			if strings.EqualFold(item, name) {
				return true
			}
		}
		return false
	}
	if settings.Scope == ScopeAll {
		return true
	}
	return link.USB || link.Tethered || MatchesUSBName(name)
}

// NextStep chooses the progressive recovery step for the upcoming attempt.
func NextStep(consecutive int, usb bool, hook string) string {
	attempt := consecutive + 1
	switch {
	case attempt <= 1:
		return StepBounce
	case attempt == 2 && usb:
		return StepUSB
	case strings.TrimSpace(hook) != "":
		return StepHook
	case usb:
		return StepUSB
	default:
		return StepBounce
	}
}

func backoff(settings Settings, consecutive int) time.Duration {
	d := settings.Cooldown
	if d <= 0 {
		d = DefaultCooldown
	}
	for i := 1; i < consecutive; i++ {
		if d >= settings.BackoffCap/2 {
			d = settings.BackoffCap
			break
		}
		d *= 2
	}
	if settings.BackoffCap > 0 && d > settings.BackoffCap {
		d = settings.BackoffCap
	}
	return d
}

// Recover runs one progressive recovery attempt. manual clears the intent latch.
func (e *Engine) Recover(now time.Time, ob Observation, manual bool) Event {
	e.mu.Lock()
	if now.IsZero() {
		now = e.clock()
	}
	settings := e.settings.Normalize()
	st := e.stateLocked(ob.Name)
	if manual {
		st.paused = false
		st.pauseReason = ""
		st.consecutive = 0
		st.nextEligible = time.Time{}
	}
	if reason := e.skipReasonLocked(settings, ob, st, now, manual); reason != "" && reason != ReasonWaiting && reason != ReasonCooldown {
		ev := Event{Time: now, Iface: ob.Name, Result: "skipped", Reason: reason, Manual: manual}
		st.lastResult = ev.Result
		st.lastSkip = reason
		e.appendEventLocked(ev)
		e.mu.Unlock()
		return ev
	}
	if st.recovering {
		ev := Event{Time: now, Iface: ob.Name, Result: "skipped", Reason: "recovery already in progress", Manual: manual}
		e.mu.Unlock()
		return ev
	}
	step := NextStep(st.consecutive, ob.Link.USB || ob.Link.Tethered, settings.HookCommand)
	st.recovering = true
	st.internalUntil = now.Add(DefaultInternalGrace + e.pause)
	st.consecutive++
	attempt := st.consecutive
	host := e.host
	pause := e.pause
	e.mu.Unlock()

	err := e.runStep(host, ob, step, attempt, settings, pause)

	e.mu.Lock()
	defer e.mu.Unlock()
	st = e.stateLocked(ob.Name)
	st.recovering = false
	finished := now
	if finished.IsZero() {
		finished = e.clock()
	}
	st.lastAttempt = finished
	st.lastStep = step
	st.internalUntil = finished.Add(DefaultInternalGrace)
	st.watchUntil = finished.Add(settings.IntentWindow)
	st.nextEligible = finished.Add(backoff(settings, st.consecutive))
	ev := Event{Time: finished, Iface: ob.Name, Step: step, Attempt: attempt, Manual: manual}
	if err != nil {
		ev.Result = "failed"
		ev.Reason = err.Error()
		st.lastResult = "failed"
	} else {
		ev.Result = "ok"
		ev.Reason = "recovery step completed"
		st.lastResult = "ok"
	}
	e.appendEventLocked(ev)
	return ev
}

func (e *Engine) runStep(host Host, ob Observation, step string, attempt int, settings Settings, pause time.Duration) error {
	if host == nil {
		return fmt.Errorf("recovery host is unavailable")
	}
	switch step {
	case StepUSB:
		if err := host.ResetUSB(ob.Link); err != nil {
			return err
		}
		_ = host.RenewDHCP(ob.Name)
		return nil
	case StepHook:
		return host.RunHook(settings.HookCommand, ob.Name, attempt, "stalled", settings.HookTimeout)
	default:
		if err := host.Bounce(ob.Name, pause); err != nil {
			return err
		}
		_ = host.RenewDHCP(ob.Name)
		return nil
	}
}

// MarkInternal records that netshift itself is bouncing iface so the anti-fight
// detector does not treat the brief admin-down as a user disconnect.
func (e *Engine) MarkInternal(iface string, until time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.stateLocked(iface)
	st.internalUntil = until
}

func (e *Engine) appendEventLocked(ev Event) {
	e.events = append(e.events, ev)
	if len(e.events) > MaxEvents {
		e.events = append([]Event(nil), e.events[len(e.events)-MaxEvents:]...)
	}
}

// Status snapshots live recovery state for the named interfaces.
func (e *Engine) Status(names []string, links map[string]LinkInfo) Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	settings := e.settings.Normalize()
	out := Status{
		Enabled:      settings.Enabled,
		After:        formatDuration(settings.After),
		Cooldown:     formatDuration(settings.Cooldown),
		MaxAttempts:  settings.MaxAttempts,
		Scope:        settings.Scope,
		Interfaces:   append([]string(nil), settings.Interfaces...),
		HookCommand:  settings.HookCommand,
		HookTimeout:  formatDuration(settings.HookTimeout),
		BackoffCap:   formatDuration(settings.BackoffCap),
		IntentWindow: formatDuration(settings.IntentWindow),
		Links:        []IfaceStatus{},
		Events:       append([]Event(nil), e.events...),
	}
	now := e.clock()
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out.Links = append(out.Links, e.ifaceStatusLocked(now, settings, name, links[name]))
	}
	for name := range e.ifaces {
		if seen[name] {
			continue
		}
		out.Links = append(out.Links, e.ifaceStatusLocked(now, settings, name, links[name]))
	}
	return out
}

func (e *Engine) ifaceStatusLocked(now time.Time, settings Settings, name string, link LinkInfo) IfaceStatus {
	st := e.stateLocked(name)
	view := IfaceStatus{
		Name:                name,
		USB:                 link.USB || link.Tethered || MatchesUSBName(name),
		ConsecutiveAttempts: st.consecutive,
		LastStep:            st.lastStep,
		LastResult:          st.lastResult,
		Paused:              st.paused,
	}
	if !st.lastAttempt.IsZero() {
		t := st.lastAttempt.UTC()
		view.LastAttemptAt = &t
	}
	if !st.nextEligible.IsZero() {
		t := st.nextEligible.UTC()
		view.NextEligibleAt = &t
	}
	if !st.stalledSince.IsZero() {
		t := st.stalledSince.UTC()
		view.StalledSince = &t
	}
	switch {
	case !settings.Enabled:
		view.State = StateDisabled
		view.Reason = ReasonDisabled
	case st.recovering:
		view.State = StateRecovering
	case st.paused:
		view.State = StateManual
		view.Reason = st.pauseReason
		if view.Reason == "" {
			view.Reason = ReasonManualDisconnect
		}
	case st.lastSkip == ReasonAdminDown || (!link.AdminUp && link.Exists):
		view.State = StateSkipped
		view.Reason = ReasonAdminDown
	case !st.nextEligible.IsZero() && now.Before(st.nextEligible):
		view.State = StateCooldown
		view.Reason = ReasonCooldown
	case !st.stalledSince.IsZero():
		view.State = StateWatching
		view.Reason = st.lastSkip
		if view.Reason == "" {
			view.Reason = ReasonWaiting
		}
	default:
		view.State = StateIdle
		view.Reason = st.lastSkip
	}
	return view
}

func formatDuration(d time.Duration) string {
	if d > 0 && d%time.Second == 0 {
		return fmt.Sprintf("%ds", int(d/time.Second))
	}
	return d.String()
}

// Events returns a copy of recent recovery events.
func (e *Engine) Events() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Event(nil), e.events...)
}
