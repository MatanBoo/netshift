package daemon

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/failover"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/metrics"
	"github.com/MatanBoo/netshift/internal/notify"
	"github.com/MatanBoo/netshift/internal/usage"
)

const (
	defaultTestDuration = 15 * time.Second
	maxTestDuration     = 60 * time.Second
	minTestDuration     = time.Second
	sessionTTL          = 7 * 24 * time.Hour
	usagePersistEvery   = 5 * time.Minute
	metricsPersistEvery = time.Minute
	bcryptCost          = 10
)

type dataCapRuntime struct {
	enabled    bool
	limitValue float64
	limitUnit  string
	limitBytes uint64
	interfaces []string
	action     string
	reached    bool
	override   bool
	notified   bool
}

type failoverTestRuntime struct {
	running  bool
	until    time.Time
	prevMode failover.Mode
	timer    *time.Timer
}

func metricsPathFor(stateFile string) string {
	stateFile = strings.TrimSpace(stateFile)
	if stateFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(stateFile), "metrics.json")
}

func (d *Daemon) initRuntime() {
	d.usage = usage.NewTracker(d.usageReader)
	d.metrics = metrics.New(metricsPathFor(d.cfg.StateFile))
	d.dataCap = dataCapRuntime{
		limitUnit: "GB",
		action:    "alert_only",
	}
	d.sessions = map[string]time.Time{}
}

// SetUsageReader overrides sysfs counter reads. Used by tests.
func (d *Daemon) SetUsageReader(r usage.Reader) {
	d.mu.Lock()
	d.usageReader = r
	if d.usage != nil {
		d.usage = usage.NewTracker(r)
	}
	d.mu.Unlock()
}

func (d *Daemon) applyLoadedState(st config.RuntimeState) {
	if st.Usage != nil && d.usage != nil {
		snap := usage.Snapshot{ResetAt: st.Usage.ResetAt, Interfaces: map[string]usage.Counts{}}
		for name, c := range st.Usage.Interfaces {
			snap.Interfaces[name] = usage.Counts{RXBytes: c.RXBytes, TXBytes: c.TXBytes}
		}
		d.usage.Load(snap)
	}
	if st.DataCap != nil {
		d.dataCap = dataCapFromState(*st.DataCap)
	}
	if st.Auth != nil {
		d.authEnabled = st.Auth.Enabled && strings.TrimSpace(st.Auth.PasswordHash) != ""
		d.passwordHash = st.Auth.PasswordHash
	}
	d.syncEngineSettingsLocked()
	if raw, err := json.Marshal(d.runtimeStateLocked()); err == nil {
		d.lastStateJSON = raw
		d.lastStateFingerprint = d.runtimeFingerprintLocked()
	}
}

func dataCapFromState(st config.DataCapState) dataCapRuntime {
	unit := strings.ToUpper(strings.TrimSpace(st.LimitUnit))
	if unit == "" {
		unit = "GB"
	}
	action := strings.TrimSpace(st.Action)
	if action != "pause_failover" {
		action = "alert_only"
	}
	limitBytes := uint64(0)
	if st.LimitValue > 0 {
		if n, err := usage.ParseLimit(st.LimitValue, unit); err == nil {
			limitBytes = n
		}
	}
	return dataCapRuntime{
		enabled:    st.Enabled,
		limitValue: st.LimitValue,
		limitUnit:  unit,
		limitBytes: limitBytes,
		interfaces: uniqueIfaceNames(st.Interfaces),
		action:     action,
		reached:    st.Reached,
		override:   st.Override,
		notified:   st.Notified,
	}
}

func (d *Daemon) runtimeFingerprintLocked() string {
	h := fnv.New64a()
	write := func(parts ...string) {
		for _, part := range parts {
			_, _ = h.Write([]byte(part))
			_, _ = h.Write([]byte{0})
		}
	}
	st := d.runtimeStateLocked()
	write(strconv.FormatBool(d.autoDHCP), strconv.FormatBool(d.ecoStandby), d.passwordHash, strconv.FormatBool(d.authEnabled))
	if st.AutoDHCP != nil {
		write("auto", strconv.FormatBool(*st.AutoDHCP))
	}
	if st.EcoStandby != nil {
		write("eco", strconv.FormatBool(*st.EcoStandby))
	}
	if st.Profile != nil {
		write("profile", *st.Profile)
	}
	if st.NetworkManager != nil {
		write("nm", *st.NetworkManager)
	}
	if st.WebLanguage != nil {
		write("lang", *st.WebLanguage)
	}
	if st.TrustUSBTether != nil {
		write("usb", strconv.FormatBool(*st.TrustUSBTether))
	}
	if st.Usage != nil {
		write("reset", st.Usage.ResetAt.UTC().Format(time.RFC3339Nano))
		for name, c := range st.Usage.Interfaces {
			write(name, strconv.FormatUint(c.RXBytes, 10), strconv.FormatUint(c.TXBytes, 10))
		}
	}
	if st.DataCap != nil {
		write("cap", strconv.FormatBool(st.DataCap.Enabled), strconv.FormatFloat(st.DataCap.LimitValue, 'f', -1, 64), st.DataCap.LimitUnit, st.DataCap.Action, strconv.FormatBool(st.DataCap.Reached), strconv.FormatBool(st.DataCap.Override), strconv.FormatBool(st.DataCap.Notified))
		write(st.DataCap.Interfaces...)
	}
	if st.Auth != nil {
		write("auth", strconv.FormatBool(st.Auth.Enabled), st.Auth.PasswordHash)
	}
	for _, iface := range st.Interfaces {
		write(iface.Name, iface.Gateway)
		write(iface.DNS...)
	}
	if st.Thresholds != nil {
		raw, err := json.Marshal(st.Thresholds)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	if st.Notifications != nil {
		raw, err := json.Marshal(st.Notifications)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	if st.Hooks != nil {
		raw, err := json.Marshal(st.Hooks)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	if st.DNS != nil {
		raw, err := json.Marshal(st.DNS)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	if st.VPN != nil {
		write("vpn", st.VPN.Mode)
	}
	if st.IPv6 != nil {
		write("ipv6", st.IPv6.Mode)
	}
	if st.RPFilter != nil {
		write("rp", st.RPFilter.Mode)
	}
	if st.Conntrack != nil {
		write("ct", st.Conntrack.Mode)
	}
	if st.LoadBalance != nil {
		raw, err := json.Marshal(st.LoadBalance)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	if st.Recovery != nil {
		raw, err := json.Marshal(st.Recovery)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	if st.CellularSaver != nil {
		raw, err := json.Marshal(st.CellularSaver)
		if err == nil {
			_, _ = h.Write(raw)
		}
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

func (d *Daemon) runtimeStateLocked() config.RuntimeState {
	st := config.RuntimeStateFromConfig(d.cfg)
	if len(st.Interfaces) > 0 {
		if strings.EqualFold(d.configuredPrimary, "auto") {
			st.Interfaces[0].Name = "auto"
		}
		if strings.EqualFold(d.configuredBackup, "auto") {
			st.Interfaces[len(st.Interfaces)-1].Name = "auto"
		}
	}
	if d.usage != nil {
		exp := d.usage.Export()
		usageState := config.UsageState{ResetAt: exp.ResetAt, Interfaces: map[string]config.UsageCounts{}}
		for name, c := range exp.Interfaces {
			usageState.Interfaces[name] = config.UsageCounts{RXBytes: c.RXBytes, TXBytes: c.TXBytes}
		}
		st.Usage = &usageState
	}
	st.DataCap = &config.DataCapState{
		Enabled:    d.dataCap.enabled,
		LimitValue: d.dataCap.limitValue,
		LimitUnit:  d.dataCap.limitUnit,
		Interfaces: append([]string(nil), d.dataCap.interfaces...),
		Action:     d.dataCap.action,
		Reached:    d.dataCap.reached,
		Override:   d.dataCap.override,
		Notified:   d.dataCap.notified,
	}
	th := config.ThresholdsFromConfig(d.cfg)
	st.Thresholds = &th
	st.Auth = &config.AuthState{Enabled: d.authEnabled, PasswordHash: d.passwordHash}
	return st
}

func (d *Daemon) persistRuntimeState() error {
	d.mu.Lock()
	path := strings.TrimSpace(d.cfg.StateFile)
	fp := d.runtimeFingerprintLocked()
	if fp != "" && fp == d.lastStateFingerprint && len(d.lastStateJSON) > 0 {
		d.mu.Unlock()
		return nil
	}
	st := d.runtimeStateLocked()
	raw, err := json.Marshal(st)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	if bytes.Equal(raw, d.lastStateJSON) {
		d.lastStateFingerprint = fp
		d.mu.Unlock()
		return nil
	}
	d.mu.Unlock()
	if path == "" {
		return nil
	}
	if err := config.SaveState(path, st); err != nil {
		d.log.Warn("could not persist runtime state", "path", path, "err", err)
		return err
	}
	d.mu.Lock()
	d.lastStateJSON = raw
	d.lastStateFingerprint = fp
	d.mu.Unlock()
	return nil
}

func (d *Daemon) sampleUsageAndCap() {
	d.mu.Lock()
	if d.usage == nil {
		d.mu.Unlock()
		return
	}
	ifaces := d.ifaceNamesLocked()
	usage := d.usage
	d.mu.Unlock()

	usage.Sample(ifaces)

	d.mu.Lock()
	reachedNow := d.evaluateDataCapLocked()
	d.engine.SetBackupBlocked(d.backupBlockedLocked())
	persist := time.Since(d.lastUsagePersist) >= usagePersistEvery
	if persist {
		d.lastUsagePersist = time.Now()
	}
	d.mu.Unlock()
	if reachedNow {
		d.notifyDataCap()
	}
	if persist {
		_ = d.persistRuntimeState()
	}
}

func (d *Daemon) evaluateDataCapLocked() bool {
	if !d.dataCap.enabled || d.dataCap.limitBytes == 0 || d.usage == nil {
		d.dataCap.reached = false
		return false
	}
	used := d.usage.Total(d.capInterfacesLocked())
	if used < d.dataCap.limitBytes {
		d.dataCap.reached = false
		// Keep the notification latch until usage drops clearly below the cap
		// so sysfs jitter around the threshold cannot spam alerts.
		if d.dataCap.limitBytes == 0 || used*100 < d.dataCap.limitBytes*95 {
			d.dataCap.notified = false
		}
		return false
	}
	d.dataCap.reached = true
	if d.dataCap.notified {
		return false
	}
	d.dataCap.notified = true
	return true
}

func (d *Daemon) capInterfacesLocked() []string {
	if len(d.dataCap.interfaces) > 0 {
		return append([]string(nil), d.dataCap.interfaces...)
	}
	if backup := d.backup.cfg.Name; backup != "" && !strings.EqualFold(backup, "auto") {
		return []string{backup}
	}
	return nil
}

func (d *Daemon) backupBlockedLocked() bool {
	if !d.dataCap.enabled || !d.dataCap.reached || d.dataCap.override {
		return false
	}
	if d.dataCap.action != "pause_failover" {
		return false
	}
	backup := d.backup.cfg.Name
	for _, name := range d.capInterfacesLocked() {
		if name == backup {
			return true
		}
	}
	return false
}

func (d *Daemon) notifyDataCap() {
	if d.notify == nil {
		return
	}
	d.mu.Lock()
	used := uint64(0)
	if d.usage != nil {
		used = d.usage.Total(d.capInterfacesLocked())
	}
	action := d.dataCap.action
	limit := d.dataCap.limitBytes
	ifaces := strings.Join(d.capInterfacesLocked(), ",")
	d.mu.Unlock()
	reason := fmt.Sprintf("cellular data cap reached on %s (%s / %s)", ifaces, usage.FormatBytes(used), usage.FormatBytes(limit))
	if action == "pause_failover" {
		reason += "; automatic failover to the capped interface is paused"
	}
	d.notify.Notify(notify.Event{
		Kind:    notify.KindDataCap,
		Iface:   ifaces,
		Reason:  reason,
		Summary: reason,
	})
}

func (d *Daemon) ResetUsage() error {
	d.mu.Lock()
	if d.usage != nil {
		d.usage.Reset()
	}
	d.dataCap.reached = false
	d.dataCap.override = false
	d.dataCap.notified = false
	d.engine.SetBackupBlocked(false)
	d.mu.Unlock()
	d.sampleUsageAndCap()
	return d.persistRuntimeState()
}

func (d *Daemon) UpdateDataCap(req api.DataCapRequest) error {
	if !req.HasUpdate() {
		return fmt.Errorf("enabled, limit_value, limit_unit, interfaces, action, or override is required")
	}
	d.mu.Lock()
	next := d.dataCap
	if req.Enabled != nil {
		next.enabled = *req.Enabled
	}
	if req.LimitValue != nil {
		next.limitValue = *req.LimitValue
	}
	if req.LimitUnit != nil {
		next.limitUnit = strings.ToUpper(strings.TrimSpace(*req.LimitUnit))
	}
	if req.Interfaces != nil {
		next.interfaces = uniqueIfaceNames(*req.Interfaces)
	}
	if req.Action != nil {
		next.action = strings.TrimSpace(*req.Action)
	}
	if req.Override != nil {
		next.override = *req.Override
	}
	if next.limitUnit == "" {
		next.limitUnit = "GB"
	}
	if next.action == "" {
		next.action = "alert_only"
	}
	if next.action != "alert_only" && next.action != "pause_failover" {
		d.mu.Unlock()
		return fmt.Errorf("action must be alert_only or pause_failover")
	}
	if next.limitUnit != "MB" && next.limitUnit != "GB" {
		d.mu.Unlock()
		return fmt.Errorf("limit_unit must be MB or GB")
	}
	if next.enabled {
		n, err := usage.ParseLimit(next.limitValue, next.limitUnit)
		if err != nil {
			d.mu.Unlock()
			return err
		}
		next.limitBytes = n
	} else if next.limitValue > 0 {
		if n, err := usage.ParseLimit(next.limitValue, next.limitUnit); err == nil {
			next.limitBytes = n
		}
	}
	d.dataCap = next
	reachedNow := d.evaluateDataCapLocked()
	d.engine.SetBackupBlocked(d.backupBlockedLocked())
	d.mu.Unlock()
	if reachedNow {
		d.notifyDataCap()
	}
	return d.persistRuntimeState()
}

func (d *Daemon) Metrics(rangeName string) (api.MetricsResponse, error) {
	d.mu.Lock()
	store := d.metrics
	roles := map[string]string{}
	for i, iface := range d.ifaces {
		roles[iface.cfg.Name] = string(failover.RoleForPriority(i+1, len(d.ifaces)))
	}
	d.mu.Unlock()
	if store == nil {
		return api.MetricsResponse{Range: rangeName, Interfaces: []api.MetricsSeries{}}, nil
	}
	got, err := store.Query(rangeName, roles)
	if err != nil {
		return api.MetricsResponse{}, err
	}
	return convertMetrics(got), nil
}

func convertMetrics(in metrics.Response) api.MetricsResponse {
	out := api.MetricsResponse{Range: in.Range, Interval: in.Interval, Interfaces: make([]api.MetricsSeries, 0, len(in.Interfaces))}
	for _, s := range in.Interfaces {
		series := api.MetricsSeries{Name: s.Name, Role: s.Role, Points: make([]api.MetricsPoint, 0, len(s.Points))}
		for _, p := range s.Points {
			series.Points = append(series.Points, api.MetricsPoint{
				Time: p.Time, AvgLatencyMs: p.AvgLatencyMs, LossPct: p.LossPct, Samples: p.Samples,
			})
		}
		out.Interfaces = append(out.Interfaces, series)
	}
	return out
}

func (d *Daemon) recordMetric(iface string, success bool, latency time.Duration, now time.Time) {
	if d.metrics == nil || iface == "" {
		return
	}
	d.metrics.Record(metrics.Sample{Time: now, Interface: iface, Success: success, Latency: latency})
}

func (d *Daemon) persistMetrics() {
	if d.metrics == nil {
		return
	}
	if err := d.metrics.Flush(); err != nil {
		d.log.Warn("could not persist metrics", "err", err)
	}
}

func (d *Daemon) UpdateThresholds(req api.ThresholdsRequest) error {
	if !req.HasUpdate() {
		return fmt.Errorf("at least one threshold field is required")
	}
	d.mu.Lock()
	next := d.cfg
	if req.PacketLossThreshold != nil {
		next.Failover.PacketLossThreshold = *req.PacketLossThreshold
	}
	if req.LatencyThresholdMs != nil {
		if *req.LatencyThresholdMs <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("latency_threshold_ms must be > 0")
		}
		next.Failover.LatencyThreshold = config.Duration(time.Duration(*req.LatencyThresholdMs * float64(time.Millisecond)))
	}
	if req.ProbeInterval != nil {
		parsed, err := time.ParseDuration(strings.TrimSpace(*req.ProbeInterval))
		if err != nil || parsed <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("probe_interval must be a duration such as 2s")
		}
		next.Probes.Interval = config.Duration(parsed)
	}
	if req.Cooldown != nil {
		parsed, err := time.ParseDuration(strings.TrimSpace(*req.Cooldown))
		if err != nil || parsed < 0 {
			d.mu.Unlock()
			return fmt.Errorf("cooldown must be a duration such as 30s")
		}
		next.Failover.Cooldown = config.Duration(parsed)
	}
	if req.RecoveryWindow != nil {
		parsed, err := time.ParseDuration(strings.TrimSpace(*req.RecoveryWindow))
		if err != nil || parsed <= 0 {
			d.mu.Unlock()
			return fmt.Errorf("recovery_window must be a duration such as 60s")
		}
		next.Failover.RecoveryWindow = config.Duration(parsed)
	}
	if next.Failover.PacketLossThreshold <= 0 || next.Failover.PacketLossThreshold > 100 {
		d.mu.Unlock()
		return fmt.Errorf("packet_loss_threshold must be in (0, 100]")
	}
	if next.Probes.Timeout.Duration() > next.Probes.Interval.Duration() {
		d.mu.Unlock()
		return fmt.Errorf("probe_interval must be >= probes.timeout")
	}
	if next.Probes.Window.Duration() < next.Probes.Interval.Duration() {
		d.mu.Unlock()
		return fmt.Errorf("probe_interval must be <= probes.window")
	}
	if next.Probes.StandbyProbeInterval.Duration() > 0 && next.Probes.StandbyProbeInterval.Duration() < next.Probes.Interval.Duration() {
		d.mu.Unlock()
		return fmt.Errorf("probe_interval must be <= cellular saver interval")
	}
	d.cfg = next
	d.cfg.RefreshProfile()
	d.syncEngineSettingsLocked()
	d.mu.Unlock()
	d.wakeProbe(d.primaryWake)
	d.wakeProbe(d.backupWake)
	return d.persistRuntimeState()
}

func (d *Daemon) syncEngineSettingsLocked() {
	if d.engine == nil {
		return
	}
	primary, backup := d.cfg.InterfaceNames()
	if d.backup != nil && d.backup.cfg.Name != "" {
		backup = d.backup.cfg.Name
	}
	chain := d.cfg.ChainNames()
	if d.backup != nil && len(chain) > 0 {
		chain[len(chain)-1] = d.backup.cfg.Name
	}
	d.engine.UpdateSettings(failover.Settings{
		PrimaryName:      primary,
		BackupName:       backup,
		Chain:            chain,
		MinSamples:       d.cfg.Failover.MinSamples,
		LossThreshold:    d.cfg.Failover.PacketLossThreshold,
		LatencyThreshold: d.cfg.Failover.LatencyThreshold.Duration(),
		Cooldown:         d.cfg.Failover.Cooldown.Duration(),
		RecoveryWindow:   d.cfg.Failover.RecoveryWindow.Duration(),
	})
}

func (d *Daemon) TestFailover(duration time.Duration) error {
	if duration <= 0 {
		duration = defaultTestDuration
	}
	if duration < minTestDuration {
		duration = minTestDuration
	}
	if duration > maxTestDuration {
		return fmt.Errorf("duration_seconds must be <= 60")
	}

	d.mu.Lock()
	if d.test.running {
		d.mu.Unlock()
		return fmt.Errorf("a failover test is already running")
	}
	now := time.Now()
	backup := d.snapshotLocked(d.backup, now)
	if backup.Unreachable(d.cfg.Failover.MinSamples) || !backup.Connectivity {
		d.mu.Unlock()
		return fmt.Errorf("backup is down; failover test refused")
	}
	if d.backupBlockedLocked() {
		d.mu.Unlock()
		return fmt.Errorf("cellular data cap is blocking failover to backup")
	}
	primary := d.snapshotLocked(d.primary, now)
	d.rememberWANIPsLocked([]failover.Snapshot{primary, backup})
	from := d.engine.Active()
	d.test.running = true
	d.test.until = now.Add(duration)
	d.test.prevMode = d.engine.Mode()
	d.engine.SetHold(true)
	decision := failover.Decision{From: from, To: backup.Name, Reason: "failover test", Switch: from != backup.Name}
	_, _ = d.engine.ForceManual(now, backup.Name)
	active := d.engine.Active()
	d.mu.Unlock()

	d.recordTestEvent(now, decision, primary, backup)
	if decision.Switch {
		d.flushConntrackOnSwitch(decision.From, []failover.Snapshot{primary, backup})
	}
	if err := d.applyRoutes(active, primary, backup); err != nil {
		d.log.Warn("route reconcile failed during failover test", "err", err)
	}
	d.escalateSlowProbes()

	d.mu.Lock()
	if d.test.timer != nil {
		d.test.timer.Stop()
	}
	d.test.timer = time.AfterFunc(duration, d.finishFailoverTest)
	d.mu.Unlock()
	return nil
}

func (d *Daemon) finishFailoverTest() {
	d.mu.Lock()
	if !d.test.running {
		d.mu.Unlock()
		return
	}
	now := time.Now()
	primary := d.snapshotLocked(d.primary, now)
	backup := d.snapshotLocked(d.backup, now)
	from := d.engine.Active()
	_, _ = d.engine.ForceManual(now, primary.Name)
	if d.test.prevMode == failover.ModeAuto {
		d.engine.EnableAuto()
	}
	d.engine.SetHold(false)
	d.test.running = false
	d.test.until = time.Time{}
	d.test.timer = nil
	active := d.engine.Active()
	mode := d.engine.Mode()
	d.mu.Unlock()

	d.recordTestEvent(now, failover.Decision{From: from, To: primary.Name, Reason: "failover test complete; restored primary", Switch: from != primary.Name}, primary, backup)
	if from != primary.Name {
		d.flushConntrackOnSwitch(from, []failover.Snapshot{primary, backup})
	}
	if mode == failover.ModeAuto {
		d.evaluate(now)
		return
	}
	if err := d.applyRoutes(active, primary, backup); err != nil {
		d.log.Warn("route reconcile failed after failover test", "err", err)
	}
	d.escalateSlowProbes()
}

func (d *Daemon) recordTestEvent(now time.Time, decision failover.Decision, primary, backup failover.Snapshot) {
	ev := history.Event{
		Time:    now.UTC(),
		From:    decision.From,
		To:      decision.To,
		Reason:  decision.Reason,
		Mode:    "test",
		Primary: metricsFrom(primary, d.cfg),
		Backup:  metricsFrom(backup, d.cfg),
	}
	if err := d.hist.Append(ev); err != nil {
		d.log.Warn("failed to persist history", "err", err)
	}
}

func (d *Daemon) AuthRequired() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.authRequiredLocked()
}

// OwnsAuth reports that the daemon is the live source of Web UI authentication,
// including runtime enable and disable. The web layer uses this so a startup
// config.yaml password is not kept as a fallback after auth is turned off.
func (d *Daemon) OwnsAuth() bool { return true }

func (d *Daemon) authRequiredLocked() bool {
	if d.cfg.Web.AuthRequired() {
		return true
	}
	return d.authEnabled && strings.TrimSpace(d.passwordHash) != ""
}

func (d *Daemon) CheckPassword(password string) bool {
	d.mu.Lock()
	hash := d.passwordHash
	cfgPass := strings.TrimSpace(d.cfg.Web.Password)
	enabled := d.authEnabled
	d.mu.Unlock()
	password = strings.TrimSpace(password)
	if password == "" {
		return false
	}
	if enabled && hash != "" {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	}
	return secretEqual(password, cfgPass)
}

func secretEqual(got, want string) bool {
	if got == "" || want == "" {
		return false
	}
	if len(got) != len(want) {
		subtle.ConstantTimeCompare([]byte(got), []byte(got))
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (d *Daemon) CheckBearer(token string) bool {
	d.mu.Lock()
	cfgToken := strings.TrimSpace(d.cfg.Web.Token)
	d.mu.Unlock()
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	if secretEqual(token, cfgToken) {
		return true
	}
	return d.CheckPassword(token)
}

func (d *Daemon) CreateSession() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(buf[:])
	d.mu.Lock()
	if d.sessions == nil {
		d.sessions = map[string]time.Time{}
	}
	now := time.Now()
	for sid, exp := range d.sessions {
		if now.After(exp) {
			delete(d.sessions, sid)
		}
	}
	for len(d.sessions) >= 32 {
		var oldest string
		var oldestExp time.Time
		for sid, exp := range d.sessions {
			if oldest == "" || exp.Before(oldestExp) {
				oldest, oldestExp = sid, exp
			}
		}
		delete(d.sessions, oldest)
	}
	d.sessions[id] = now.Add(sessionTTL)
	d.mu.Unlock()
	return id, nil
}

func (d *Daemon) ValidSession(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	exp, ok := d.sessions[id]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(d.sessions, id)
		return false
	}
	return true
}

func (d *Daemon) DropSession(id string) {
	d.mu.Lock()
	delete(d.sessions, strings.TrimSpace(id))
	d.mu.Unlock()
}

// SetAuthPassword enables or replaces the Web UI password without the current
// secret. The Unix-socket CLI uses this for local SSH administration.
func (d *Daemon) SetAuthPassword(password string) error {
	password = strings.TrimSpace(password)
	if password == "" {
		return fmt.Errorf("password is required")
	}
	if len(password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.authEnabled = true
	d.passwordHash = string(hash)
	d.sessions = map[string]time.Time{}
	d.mu.Unlock()
	return d.persistRuntimeState()
}

// DisableAuth turns off Web UI password protection without the current secret.
func (d *Daemon) DisableAuth() error {
	d.mu.Lock()
	d.authEnabled = false
	d.passwordHash = ""
	d.sessions = map[string]time.Time{}
	d.cfg.Web.Password = ""
	d.mu.Unlock()
	return d.persistRuntimeState()
}

func (d *Daemon) UpdateAuth(req api.AuthUpdateRequest) error {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	password := strings.TrimSpace(req.Password)
	current := strings.TrimSpace(req.CurrentPassword)
	switch action {
	case "enable":
		if password == "" {
			return fmt.Errorf("password is required")
		}
		if len(password) < 8 {
			return fmt.Errorf("password must be at least 8 characters")
		}
		if d.AuthRequired() && !d.CheckPassword(current) {
			return fmt.Errorf("current password is incorrect")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
		if err != nil {
			return err
		}
		d.mu.Lock()
		d.authEnabled = true
		d.passwordHash = string(hash)
		d.sessions = map[string]time.Time{}
		d.mu.Unlock()
	case "change":
		if !d.AuthRequired() {
			return fmt.Errorf("password protection is off")
		}
		if !d.CheckPassword(current) {
			return fmt.Errorf("current password is incorrect")
		}
		if len(password) < 8 {
			return fmt.Errorf("password must be at least 8 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
		if err != nil {
			return err
		}
		d.mu.Lock()
		d.authEnabled = true
		d.passwordHash = string(hash)
		d.sessions = map[string]time.Time{}
		d.mu.Unlock()
	case "disable":
		if d.AuthRequired() && !d.CheckPassword(current) && !d.CheckPassword(password) {
			return fmt.Errorf("current password is incorrect")
		}
		d.mu.Lock()
		d.authEnabled = false
		d.passwordHash = ""
		d.sessions = map[string]time.Time{}
		d.cfg.Web.Password = ""
		d.mu.Unlock()
	default:
		return fmt.Errorf("action must be enable, change, or disable")
	}
	return d.persistRuntimeState()
}

func (d *Daemon) fillStatusLocked(st *api.Status) {
	if d.usage != nil {
		st.Usage = api.UsageStatus{ResetAt: d.usage.ResetAt()}
		for i := range st.Interfaces {
			c := d.usage.Counts(st.Interfaces[i].Name)
			st.Interfaces[i].RXBytes = c.RXBytes
			st.Interfaces[i].TXBytes = c.TXBytes
			st.Interfaces[i].TotalBytes = c.Total()
			st.Interfaces[i].Cellular = d.isCellularLocked(st.Interfaces[i].Name, st.Interfaces[i].Role)
		}
	}
	used := uint64(0)
	if d.usage != nil {
		used = d.usage.Total(d.capInterfacesLocked())
	}
	pct := 0.0
	if d.dataCap.limitBytes > 0 {
		pct = float64(used) * 100 / float64(d.dataCap.limitBytes)
	}
	st.DataCap = api.DataCapStatus{
		Enabled:     d.dataCap.enabled,
		LimitValue:  d.dataCap.limitValue,
		LimitUnit:   d.dataCap.limitUnit,
		LimitBytes:  d.dataCap.limitBytes,
		Interfaces:  d.capInterfacesLocked(),
		Action:      d.dataCap.action,
		Reached:     d.dataCap.reached,
		Override:    d.dataCap.override,
		UsedBytes:   used,
		UsedPercent: pct,
	}
	th := config.ThresholdsFromConfig(d.cfg)
	st.Thresholds = api.ThresholdsStatus{
		LatencyThresholdMs:  th.LatencyThresholdMs,
		PacketLossThreshold: th.PacketLossThreshold,
		ProbeInterval:       th.ProbeInterval,
		Cooldown:            th.Cooldown,
		RecoveryWindow:      th.RecoveryWindow,
	}
	st.Hooks = d.hooksStatusLocked()
	st.DNS = d.dnsStatusLocked()
	st.Speedtest = d.speedtestStatusLocked()
	st.Integrations = d.integrationsStatusLocked()
	st.FailoverTest = api.FailoverTestStatus{Running: d.test.running}
	if d.test.running {
		remain := time.Until(d.test.until).Seconds()
		if remain < 0 {
			remain = 0
		}
		st.FailoverTest.RemainingSeconds = remain
		st.FailoverTest.Until = d.test.until.UTC()
		st.Mode = "test"
	}
	st.Auth = api.AuthStatus{Enabled: d.authRequiredLocked()}
	st.WebAuth = d.authRequiredLocked()
	st.Profile = d.profileStatusLocked()
	st.NetworkManager = d.nmStatusLocked()
	st.LoadBalance = d.loadBalanceStatusLocked()
	st.VPN = d.vpnStatusLocked()
	st.Conntrack = d.conntrackStatusLocked()
	st.IPv6 = d.ipv6StatusLocked()
	applyIPv6ToInterfaces(st.Interfaces, st.IPv6)
	st.RPFilter = d.rpfilterStatusLocked()
	st.Recovery = d.recoveryStatusLocked()
	st.WebLanguage = config.NormalizeWebLanguage(d.cfg.Web.Language)
	st.TrustUSBTether = d.cfg.Web.TrustUSBTether
	st.Thresholds.Profile = st.Profile.Current
	st.Thresholds.Presets = st.Profile.Presets
	st.ConfigApply = d.configApplyStatusLocked()
}

func (d *Daemon) isCellularLocked(name, role string) bool {
	if role == "backup" {
		return true
	}
	for _, capName := range d.capInterfacesLocked() {
		if capName == name {
			return true
		}
	}
	return d.saverAppliesToLocked(name)
}
