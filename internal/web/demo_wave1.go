package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/history"
	"github.com/MatanBoo/netshift/internal/usage"
)

func (d *DemoController) dataCapViewLocked() api.DataCapStatus {
	out := d.dataCap
	if len(out.Interfaces) == 0 {
		out.Interfaces = []string{"usb0"}
	}
	used := d.backupRX + d.backupTX
	for _, name := range out.Interfaces {
		if name == "eth0" {
			used = d.primaryRX + d.primaryTX
			if len(out.Interfaces) > 1 {
				used += d.backupRX + d.backupTX
			}
			break
		}
	}
	out.UsedBytes = used
	if out.LimitBytes > 0 {
		out.UsedPercent = float64(used) * 100 / float64(out.LimitBytes)
	}
	out.Reached = out.Enabled && out.LimitBytes > 0 && used >= out.LimitBytes
	return out
}

func (d *DemoController) ResetUsage() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.primaryRX, d.primaryTX, d.backupRX, d.backupTX = 0, 0, 0, 0
	d.usageReset = time.Now().UTC()
	d.dataCap.Reached = false
	d.dataCap.Override = false
	return nil
}

func (d *DemoController) Metrics(rangeName string) (api.MetricsResponse, error) {
	rangeName = strings.ToLower(strings.TrimSpace(rangeName))
	if rangeName == "" {
		rangeName = "24h"
	}
	now := time.Now().UTC()
	var step time.Duration
	var n int
	interval := "1m"
	switch rangeName {
	case "24h":
		step = time.Minute
		n = 24 * 60
	case "7d":
		step = 10 * time.Minute
		n = 7 * 24 * 6
		interval = "10m"
	default:
		return api.MetricsResponse{}, fmt.Errorf("range must be 24h or 7d")
	}
	primary := make([]api.MetricsPoint, 0, n)
	backup := make([]api.MetricsPoint, 0, n)
	for i := n - 1; i >= 0; i-- {
		t := now.Add(-time.Duration(i) * step)
		primary = append(primary, api.MetricsPoint{
			Time: t, AvgLatencyMs: 17 + 3*math.Sin(float64(n-i)/18), LossPct: 0.4, Samples: 30,
		})
		loss := 1.8 + 1.2*math.Sin(float64(n-i)/11)
		if i%47 == 0 {
			loss = 18
		}
		backup = append(backup, api.MetricsPoint{
			Time: t, AvgLatencyMs: 42 + 6*math.Sin(float64(n-i)/9), LossPct: loss, Samples: 12,
		})
	}
	return api.MetricsResponse{
		Range:    rangeName,
		Interval: interval,
		Interfaces: []api.MetricsSeries{
			{Name: "eth0", Role: "primary", Points: primary},
			{Name: "usb0", Role: "backup", Points: backup},
		},
	}, nil
}

func (d *DemoController) TestFailover(duration time.Duration) error {
	if duration <= 0 {
		duration = 15 * time.Second
	}
	if duration > 60*time.Second {
		return fmt.Errorf("duration_seconds must be <= 60")
	}
	d.mu.Lock()
	if d.testUntil.After(time.Now()) {
		d.mu.Unlock()
		return fmt.Errorf("a failover test is already running")
	}
	from := d.active
	d.active = "usb0"
	d.mode = "manual"
	d.testUntil = time.Now().Add(duration)
	d.history = append(d.history, history.Event{
		Time: time.Now().UTC(), From: from, To: "usb0", Reason: "failover test", Mode: "test",
		Primary: history.Metrics{State: "up", LinkUp: true, HasIP: true, HasGateway: true, AvgLatency: "18ms", P95Latency: "24ms"},
		Backup:  history.Metrics{State: "up", LinkUp: true, HasIP: true, HasGateway: true, AvgLatency: "46ms", P95Latency: "68ms"},
	})
	if d.testTimer != nil {
		d.testTimer.Stop()
	}
	d.testTimer = time.AfterFunc(duration, func() {
		d.mu.Lock()
		prev := d.active
		d.active = "eth0"
		d.mode = "auto"
		d.testUntil = time.Time{}
		d.history = append(d.history, history.Event{
			Time: time.Now().UTC(), From: prev, To: "eth0", Reason: "failover test complete; restored primary", Mode: "test",
			Primary: history.Metrics{State: "up", LinkUp: true, HasIP: true, HasGateway: true, AvgLatency: "18ms", P95Latency: "24ms"},
			Backup:  history.Metrics{State: "up", LinkUp: true, HasIP: true, HasGateway: true, AvgLatency: "46ms", P95Latency: "68ms"},
		})
		d.mu.Unlock()
	})
	d.mu.Unlock()
	return nil
}

func (d *DemoController) UpdateDataCap(req api.DataCapRequest) error {
	if !req.HasUpdate() {
		return errString("enabled, limit_value, limit_unit, interfaces, action, or override is required")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.Enabled != nil {
		d.dataCap.Enabled = *req.Enabled
	}
	if req.LimitValue != nil {
		d.dataCap.LimitValue = *req.LimitValue
	}
	if req.LimitUnit != nil {
		d.dataCap.LimitUnit = strings.ToUpper(strings.TrimSpace(*req.LimitUnit))
	}
	if req.Interfaces != nil {
		d.dataCap.Interfaces = append([]string(nil), (*req.Interfaces)...)
	}
	if req.Action != nil {
		d.dataCap.Action = strings.TrimSpace(*req.Action)
	}
	if req.Override != nil {
		d.dataCap.Override = *req.Override
	}
	if d.dataCap.LimitUnit == "" {
		d.dataCap.LimitUnit = "GB"
	}
	if d.dataCap.Action == "" {
		d.dataCap.Action = "alert_only"
	}
	if d.dataCap.Enabled {
		n, err := usage.ParseLimit(d.dataCap.LimitValue, d.dataCap.LimitUnit)
		if err != nil {
			return err
		}
		d.dataCap.LimitBytes = n
	}
	d.dataCap = d.dataCapViewLocked()
	return nil
}

func (d *DemoController) UpdateThresholds(req api.ThresholdsRequest) error {
	if !req.HasUpdate() {
		return errString("at least one threshold field is required")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.LatencyThresholdMs != nil {
		if *req.LatencyThresholdMs <= 0 {
			return errString("latency_threshold_ms must be > 0")
		}
		d.thresholds.LatencyThresholdMs = *req.LatencyThresholdMs
	}
	if req.PacketLossThreshold != nil {
		if *req.PacketLossThreshold <= 0 || *req.PacketLossThreshold > 100 {
			return errString("packet_loss_threshold must be in (0, 100]")
		}
		d.thresholds.PacketLossThreshold = *req.PacketLossThreshold
	}
	if req.ProbeInterval != nil {
		if _, err := time.ParseDuration(strings.TrimSpace(*req.ProbeInterval)); err != nil {
			return errString("probe_interval must be a duration such as 2s")
		}
		d.thresholds.ProbeInterval = strings.TrimSpace(*req.ProbeInterval)
	}
	if req.Cooldown != nil {
		if _, err := time.ParseDuration(strings.TrimSpace(*req.Cooldown)); err != nil {
			return errString("cooldown must be a duration such as 30s")
		}
		d.thresholds.Cooldown = strings.TrimSpace(*req.Cooldown)
	}
	if req.RecoveryWindow != nil {
		if _, err := time.ParseDuration(strings.TrimSpace(*req.RecoveryWindow)); err != nil {
			return errString("recovery_window must be a duration such as 60s")
		}
		d.thresholds.RecoveryWindow = strings.TrimSpace(*req.RecoveryWindow)
	}
	d.profile = detectDemoProfile(d.thresholds)
	d.thresholds.Profile = d.profile
	return nil
}

func detectDemoProfile(th api.ThresholdsStatus) string {
	switch {
	case th.LatencyThresholdMs == 150 && th.PacketLossThreshold == 20 && th.ProbeInterval == "2s" && th.Cooldown == "30s" && (th.RecoveryWindow == "60s" || th.RecoveryWindow == "1m0s"):
		return "balanced"
	case th.LatencyThresholdMs == 80 && th.PacketLossThreshold == 2 && th.ProbeInterval == "1s" && th.Cooldown == "8s" && th.RecoveryWindow == "45s":
		return "gaming"
	case th.LatencyThresholdMs == 150 && th.PacketLossThreshold == 5 && th.ProbeInterval == "2s" && th.Cooldown == "25s" && (th.RecoveryWindow == "60s" || th.RecoveryWindow == "1m0s"):
		return "server"
	default:
		return "custom"
	}
}

func demoPresets() []api.ProfilePreset {
	return []api.ProfilePreset{
		{Name: "balanced", LatencyThresholdMs: 150, PacketLossThreshold: 20, ProbeInterval: "2s", Cooldown: "30s", RecoveryWindow: "60s"},
		{Name: "gaming", LatencyThresholdMs: 80, PacketLossThreshold: 2, ProbeInterval: "1s", Cooldown: "8s", RecoveryWindow: "45s"},
		{Name: "server", LatencyThresholdMs: 150, PacketLossThreshold: 5, ProbeInterval: "2s", Cooldown: "25s", RecoveryWindow: "60s"},
	}
}

func (d *DemoController) profileStatusLocked() api.ProfileStatus {
	current := d.profile
	if current == "" {
		current = detectDemoProfile(d.thresholds)
	}
	return api.ProfileStatus{Current: current, Presets: demoPresets()}
}

func (d *DemoController) nmStatusLocked() api.NetworkManagerStatus {
	st := api.NetworkManagerStatus{
		Detected:         d.nmDetected,
		Mode:             d.nmMode,
		Active:           d.nmMode == "enabled" || (d.nmMode != "disabled" && d.nmDetected),
		Reconciliations:  d.nmReconcile,
		DetectedManagers: []string{"networkmanager"},
		Interfaces: []api.NetworkManagerInterface{
			{Name: "eth0", Manager: "networkmanager"},
			{Name: "wlan0", Manager: "networkmanager"},
			{Name: "usb0", Manager: "none"},
		},
	}
	if st.Mode == "" {
		st.Mode = "auto"
	}
	if !d.nmLast.IsZero() {
		t := d.nmLast.UTC()
		st.LastReconcileAt = &t
	}
	return st
}

func (d *DemoController) SetProfile(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	d.mu.Lock()
	defer d.mu.Unlock()
	switch name {
	case "balanced":
		d.thresholds = api.ThresholdsStatus{LatencyThresholdMs: 150, PacketLossThreshold: 20, ProbeInterval: "2s", Cooldown: "30s", RecoveryWindow: "60s"}
	case "gaming":
		d.thresholds = api.ThresholdsStatus{LatencyThresholdMs: 80, PacketLossThreshold: 2, ProbeInterval: "1s", Cooldown: "8s", RecoveryWindow: "45s"}
	case "server":
		d.thresholds = api.ThresholdsStatus{LatencyThresholdMs: 150, PacketLossThreshold: 5, ProbeInterval: "2s", Cooldown: "25s", RecoveryWindow: "60s"}
	default:
		return errString("profile must be balanced, gaming, or server")
	}
	d.profile = name
	d.thresholds.Profile = name
	return nil
}

func (d *DemoController) balanceViewLocked() api.LoadBalanceStatus {
	st := d.balance
	if st.Mode == "" {
		st.Mode = "off"
	}
	if st.Weights == nil {
		st.Weights = map[string]int{}
	}
	if st.Eligible == nil {
		st.Eligible = []api.LoadBalanceLink{}
	}
	if st.Excluded == nil {
		st.Excluded = []api.LoadBalanceExclusion{}
	}
	if st.Hops == nil {
		st.Hops = []api.LoadBalanceHop{}
	}
	st.Splitting = st.Mode == "on" && len(st.Eligible) >= 2
	if st.Splitting {
		st.Hops = make([]api.LoadBalanceHop, 0, len(st.Eligible))
		for _, link := range st.Eligible {
			st.Hops = append(st.Hops, api.LoadBalanceHop{Iface: link.Name, Weight: link.Weight})
		}
	} else {
		st.Hops = []api.LoadBalanceHop{}
	}
	return st
}

func (d *DemoController) UpdateLoadBalance(req api.LoadBalanceRequest) error {
	if !req.HasUpdate() {
		return errString("mode, allow_metered, overflow_mbps, overflow_latency_ms, cooldown_sec, or weights is required")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.Mode != nil {
		mode := strings.ToLower(strings.TrimSpace(*req.Mode))
		if mode != "off" && mode != "auto" && mode != "on" {
			return errString("mode must be off, auto, or on")
		}
		d.balance.Mode = mode
	}
	if req.AllowMetered != nil {
		d.balance.AllowMetered = *req.AllowMetered
		if *req.AllowMetered {
			d.balance.Eligible = []api.LoadBalanceLink{{Name: "eth0", Weight: 1}, {Name: "wlan0", Weight: 1}, {Name: "usb0", Weight: 1}}
			d.balance.Excluded = []api.LoadBalanceExclusion{}
		} else {
			d.balance.Eligible = []api.LoadBalanceLink{{Name: "eth0", Weight: 1}, {Name: "wlan0", Weight: 1}}
			d.balance.Excluded = []api.LoadBalanceExclusion{{Name: "usb0", Reason: "cellular_saver"}}
		}
	}
	if req.OverflowMbps != nil {
		d.balance.OverflowMbps = *req.OverflowMbps
	}
	if req.OverflowLatencyMs != nil {
		d.balance.OverflowLatencyMs = *req.OverflowLatencyMs
	}
	if req.CooldownSec != nil {
		d.balance.CooldownSec = *req.CooldownSec
	}
	if req.Weights != nil {
		d.balance.Weights = map[string]int{}
		for name, weight := range *req.Weights {
			d.balance.Weights[name] = weight
		}
		for i := range d.balance.Eligible {
			if w, ok := d.balance.Weights[d.balance.Eligible[i].Name]; ok {
				d.balance.Eligible[i].Weight = w
			}
		}
	}
	d.balance = d.balanceViewLocked()
	return nil
}

func (d *DemoController) WebLanguage() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.webLanguage
}

func (d *DemoController) TrustUSBTether() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.trustUSBTether
}

func (d *DemoController) SetTrustUSBTether(enabled bool) error {
	d.mu.Lock()
	d.trustUSBTether = enabled
	d.mu.Unlock()
	return nil
}

func (d *DemoController) SetWebLanguage(code string) error {
	raw := strings.TrimSpace(code)
	lang := config.NormalizeWebLanguage(raw)
	if raw != "" && lang == "" && !strings.EqualFold(raw, "auto") {
		return errString("web.language must be empty, auto, or one of en, he, ar, ru, es, pt, fr, de, zh")
	}
	if lang != "" && !config.ValidWebLanguage(lang) {
		return errString("web.language must be empty, auto, or one of en, he, ar, ru, es, pt, fr, de, zh")
	}
	d.mu.Lock()
	d.webLanguage = lang
	d.mu.Unlock()
	return nil
}

func (d *DemoController) vpnStatusLocked() api.VPNStatus {
	mode := d.vpnMode
	if mode == "" {
		mode = "auto"
	}
	return api.VPNStatus{
		Mode:       mode,
		Protection: "none",
		Interfaces: []api.VPNInterface{},
		Endpoints:  []api.VPNEndpoint{},
	}
}

func (d *DemoController) VPN() api.VPNStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.vpnStatusLocked()
}

func (d *DemoController) SetVPNMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "protect", "off":
	default:
		return errString("vpn.mode must be auto, protect, or off")
	}
	d.mu.Lock()
	d.vpnMode = mode
	d.mu.Unlock()
	return nil
}

func (d *DemoController) SetNetworkManagerMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "auto", "enabled", "disabled":
	default:
		return errString("network_manager must be auto, enabled, or disabled")
	}
	d.mu.Lock()
	d.nmMode = mode
	d.mu.Unlock()
	return nil
}

func (d *DemoController) RefreshNetworkManager() api.NetworkManagerStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.nmStatusLocked()
}

func (d *DemoController) AuthRequired() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.authEnabled && d.passwordHash != ""
}

func (d *DemoController) CheckPassword(password string) bool {
	d.mu.Lock()
	hash := d.passwordHash
	d.mu.Unlock()
	return hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (d *DemoController) CheckBearer(token string) bool {
	return d.CheckPassword(token) || d.ValidSession(token)
}

func (d *DemoController) CreateSession() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(buf[:])
	d.mu.Lock()
	d.sessions[id] = time.Now().Add(7 * 24 * time.Hour)
	d.mu.Unlock()
	return id, nil
}

func (d *DemoController) ValidSession(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	exp, ok := d.sessions[id]
	return ok && time.Now().Before(exp)
}

func (d *DemoController) DropSession(id string) {
	d.mu.Lock()
	delete(d.sessions, id)
	d.mu.Unlock()
}

func (d *DemoController) UpdateAuth(req api.AuthUpdateRequest) error {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "enable":
		if len(req.Password) < 8 {
			return errString("password must be at least 8 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 10)
		if err != nil {
			return err
		}
		d.mu.Lock()
		d.authEnabled = true
		d.passwordHash = string(hash)
		d.sessions = map[string]time.Time{}
		d.mu.Unlock()
	case "change":
		if !d.CheckPassword(req.CurrentPassword) {
			return errString("current password is incorrect")
		}
		if len(req.Password) < 8 {
			return errString("password must be at least 8 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 10)
		if err != nil {
			return err
		}
		d.mu.Lock()
		d.passwordHash = string(hash)
		d.sessions = map[string]time.Time{}
		d.mu.Unlock()
	case "disable":
		if d.AuthRequired() && !d.CheckPassword(req.CurrentPassword) && !d.CheckPassword(req.Password) {
			return errString("current password is incorrect")
		}
		d.mu.Lock()
		d.authEnabled = false
		d.passwordHash = ""
		d.sessions = map[string]time.Time{}
		d.mu.Unlock()
	default:
		return errString("action must be enable, change, or disable")
	}
	return nil
}
