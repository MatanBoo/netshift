package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/notify"
)

type socketCtrl struct {
	status     api.Status
	saverOn    bool
	notifyOn   bool
	notifyView notify.View
	notifyUpd  notify.Update
	notifyTest string
	webLang    string
	trustUSB   bool
	authOn     bool
	password   string
	cap        api.DataCapRequest
	reset      bool
}

func (s *socketCtrl) Status() api.Status {
	st := s.status
	st.CellularSaver.Enabled = s.saverOn
	st.EcoStandby = s.saverOn
	st.Auth.Enabled = s.authOn
	return st
}
func (s *socketCtrl) Switch(string) error { return nil }
func (s *socketCtrl) Auto() error         { return nil }
func (s *socketCtrl) SetAutoDHCP(bool) error {
	return nil
}
func (s *socketCtrl) UpdateEcoStandby(req api.EcoStandbyRequest) error {
	if req.Enabled != nil {
		s.saverOn = *req.Enabled
		s.status.CellularSaver.Enabled = *req.Enabled
	}
	if req.IntervalSeconds != nil {
		s.status.CellularSaver.IntervalSeconds = *req.IntervalSeconds
	}
	if req.Interfaces != nil {
		s.status.CellularSaver.Interfaces = append([]string(nil), (*req.Interfaces)...)
	}
	return nil
}
func (s *socketCtrl) History(int) any { return []any{} }
func (s *socketCtrl) ResetUsage() error {
	s.reset = true
	s.status.Usage.ResetAt = time.Now().UTC()
	return nil
}
func (s *socketCtrl) Metrics(rangeName string) (api.MetricsResponse, error) {
	if rangeName == "" {
		rangeName = "24h"
	}
	return api.MetricsResponse{Range: rangeName, Interval: "1m"}, nil
}
func (s *socketCtrl) TestFailover(time.Duration) error { return nil }
func (s *socketCtrl) UpdateDataCap(req api.DataCapRequest) error {
	s.cap = req
	if req.Enabled != nil {
		s.status.DataCap.Enabled = *req.Enabled
	}
	if req.LimitValue != nil {
		s.status.DataCap.LimitValue = *req.LimitValue
	}
	if req.LimitUnit != nil {
		s.status.DataCap.LimitUnit = *req.LimitUnit
	}
	if req.Action != nil {
		s.status.DataCap.Action = *req.Action
	}
	return nil
}
func (s *socketCtrl) UpdateThresholds(req api.ThresholdsRequest) error {
	if req.LatencyThresholdMs != nil {
		s.status.Thresholds.LatencyThresholdMs = *req.LatencyThresholdMs
	}
	if req.PacketLossThreshold != nil {
		s.status.Thresholds.PacketLossThreshold = *req.PacketLossThreshold
	}
	s.status.Profile.Current = "custom"
	return nil
}
func (s *socketCtrl) SetProfile(name string) error {
	s.status.Profile.Current = name
	switch name {
	case "gaming":
		s.status.Thresholds = api.ThresholdsStatus{LatencyThresholdMs: 80, PacketLossThreshold: 2, ProbeInterval: "1s", Cooldown: "8s", RecoveryWindow: "45s", Profile: "gaming"}
	case "server":
		s.status.Thresholds = api.ThresholdsStatus{LatencyThresholdMs: 150, PacketLossThreshold: 5, ProbeInterval: "2s", Cooldown: "25s", RecoveryWindow: "1m0s", Profile: "server"}
	default:
		s.status.Thresholds = api.ThresholdsStatus{LatencyThresholdMs: 150, PacketLossThreshold: 20, ProbeInterval: "2s", Cooldown: "30s", RecoveryWindow: "1m0s", Profile: "balanced"}
	}
	s.status.Profile.Current = name
	return nil
}
func (s *socketCtrl) SetNetworkManagerMode(mode string) error {
	s.status.NetworkManager.Mode = mode
	s.status.NetworkManager.Detected = true
	s.status.NetworkManager.Active = mode != "disabled"
	return nil
}
func (s *socketCtrl) SetVPNMode(mode string) error {
	s.status.VPN.Mode = mode
	return nil
}
func (s *socketCtrl) Conntrack() api.ConntrackStatus { return s.status.Conntrack }
func (s *socketCtrl) UpdateConntrack(req api.ConntrackRequest) error {
	if req.Mode != "" {
		s.status.Conntrack.Mode = req.Mode
	}
	if req.Action == "flush" {
		s.status.Conntrack.LastFlushIP = "203.0.113.10"
	}
	return nil
}
func (s *socketCtrl) DNS() api.DNSStatus { return s.status.DNS }
func (s *socketCtrl) UpdateDNS(req api.DNSRequest) error {
	if req.Mode != "" {
		s.status.DNS.Mode = req.Mode
	}
	if req.Action == "flush" {
		s.status.DNS.Healthy = true
	}
	return nil
}
func (s *socketCtrl) IPv6() api.IPv6Status { return s.status.IPv6 }
func (s *socketCtrl) UpdateIPv6(req api.IPv6Request) error {
	if req.Mode != "" {
		s.status.IPv6.Mode = req.Mode
	}
	return nil
}
func (s *socketCtrl) RPFilter() api.RPFilterStatus { return s.status.RPFilter }
func (s *socketCtrl) UpdateRPFilter(req api.RPFilterRequest) error {
	if req.Mode != "" {
		s.status.RPFilter.Mode = req.Mode
	}
	return nil
}
func (s *socketCtrl) Recovery() api.RecoveryStatus { return s.status.Recovery }
func (s *socketCtrl) UpdateRecovery(req api.RecoveryRequest) error {
	if req.Enabled != nil {
		s.status.Recovery.Enabled = *req.Enabled
	}
	if req.After != nil {
		s.status.Recovery.After = *req.After
	}
	if req.Cooldown != nil {
		s.status.Recovery.Cooldown = *req.Cooldown
	}
	if req.Scope != nil {
		s.status.Recovery.Scope = *req.Scope
	}
	if req.MaxAttempts != nil {
		s.status.Recovery.MaxAttempts = *req.MaxAttempts
	}
	if req.HookCommand != nil {
		s.status.Recovery.HookCommand = *req.HookCommand
	}
	if req.Trigger != "" {
		s.status.Recovery.Events = append(s.status.Recovery.Events, api.RecoveryEvent{Iface: req.Trigger, Result: "ok", Manual: true, Step: "bounce"})
	}
	return nil
}
func (s *socketCtrl) Doctor() api.DoctorReport {
	return api.DoctorReport{
		OK: true, Passed: 2, Warned: 1,
		Checks: []api.DoctorCheck{
			{ID: "daemon", Name: "Daemon", Status: "PASS", Detail: "ok"},
			{ID: "rp_filter", Name: "rp_filter", Status: "PASS", Detail: "loose"},
			{ID: "firewall", Name: "Firewall", Status: "WARN", Detail: "ufw", Hint: "allow 8085"},
		},
	}
}
func (s *socketCtrl) UpdateLoadBalance(req api.LoadBalanceRequest) error {
	if req.Mode != nil {
		s.status.LoadBalance.Mode = *req.Mode
	}
	if req.AllowMetered != nil {
		s.status.LoadBalance.AllowMetered = *req.AllowMetered
	}
	if req.OverflowMbps != nil {
		s.status.LoadBalance.OverflowMbps = *req.OverflowMbps
	}
	if req.OverflowLatencyMs != nil {
		s.status.LoadBalance.OverflowLatencyMs = *req.OverflowLatencyMs
	}
	if req.CooldownSec != nil {
		s.status.LoadBalance.CooldownSec = *req.CooldownSec
	}
	if req.Weights != nil {
		s.status.LoadBalance.Weights = *req.Weights
	}
	return nil
}
func (s *socketCtrl) Notifications() notify.View {
	view := s.notifyView
	view.Enabled = s.notifyOn
	return view
}
func (s *socketCtrl) UpdateNotifications(upd notify.Update) (notify.View, error) {
	s.notifyUpd = upd
	if upd.Enabled != nil {
		s.notifyOn = *upd.Enabled
	}
	if upd.Slack != nil {
		if upd.Slack.Enabled != nil {
			s.notifyView.Slack.Enabled = *upd.Slack.Enabled
		}
		if upd.Slack.WebhookURL != nil && *upd.Slack.WebhookURL != "" && *upd.Slack.WebhookURL != "********" {
			s.notifyView.Slack.WebhookURLSet = true
			s.notifyView.Slack.WebhookURL = "********"
		}
	}
	if upd.Events != nil {
		if upd.Events.Failover != nil {
			s.notifyView.Events.Failover = *upd.Events.Failover
		}
		if upd.Events.Failback != nil {
			s.notifyView.Events.Failback = *upd.Events.Failback
		}
		if upd.Events.Manual != nil {
			s.notifyView.Events.Manual = *upd.Events.Manual
		}
		if upd.Events.LinkDown != nil {
			s.notifyView.Events.LinkDown = *upd.Events.LinkDown
		}
		if upd.Events.LinkUp != nil {
			s.notifyView.Events.LinkUp = *upd.Events.LinkUp
		}
	}
	if upd.Email != nil {
		if upd.Email.Enabled != nil {
			s.notifyView.Email.Enabled = *upd.Email.Enabled
		}
		if upd.Email.Host != nil {
			s.notifyView.Email.Host = *upd.Email.Host
		}
		if upd.Email.Password != nil && *upd.Email.Password != "" && *upd.Email.Password != "********" {
			s.notifyView.Email.PasswordSet = true
			s.notifyView.Email.Password = "********"
		}
	}
	return s.Notifications(), nil
}
func (s *socketCtrl) TestNotifications(_ context.Context, channel string) notify.TestResponse {
	s.notifyTest = channel
	if channel == "" {
		channel = "discord"
	}
	return notify.TestResponse{Results: []notify.ChannelResult{{Channel: channel, OK: true}}}
}
func (s *socketCtrl) AuthRequired() bool { return s.authOn }
func (s *socketCtrl) SetAuthPassword(password string) error {
	s.password = password
	s.authOn = true
	return nil
}
func (s *socketCtrl) DisableAuth() error {
	s.authOn = false
	s.password = ""
	return nil
}
func (s *socketCtrl) WebLanguage() string { return s.webLang }
func (s *socketCtrl) SetWebLanguage(code string) error {
	s.webLang = code
	if code == "auto" {
		s.webLang = ""
	}
	s.status.WebLanguage = s.webLang
	return nil
}
func (s *socketCtrl) TrustUSBTether() bool { return s.trustUSB }
func (s *socketCtrl) SetTrustUSBTether(enabled bool) error {
	s.trustUSB = enabled
	s.status.TrustUSBTether = enabled
	return nil
}

func TestCLICommandsOverUnixSocket(t *testing.T) {
	ctrl := &socketCtrl{
		status: api.Status{
			Mode: "auto", Active: "eth0", ActiveRole: "primary",
			CellularSaver: api.CellularSaverStatus{IntervalSeconds: 30, Interfaces: []string{"usb0"}},
			Interfaces: []api.InterfaceStatus{
				{Name: "eth0", Role: "primary", RXBytes: 2048, TXBytes: 1024, TotalBytes: 3072},
			},
			Thresholds: api.ThresholdsStatus{LatencyThresholdMs: 150, PacketLossThreshold: 20, ProbeInterval: "2s", Cooldown: "30s", RecoveryWindow: "1m0s"},
		},
	}
	sock := filepath.Join(t.TempDir(), "netshift.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- api.ListenAndServe(ctx, ctrl, sock, "") }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("unix socket did not appear")
		}
		time.Sleep(20 * time.Millisecond)
	}

	if code := Run([]string{"cellular-saver", "on", "--interval", "45s", "--interfaces", "usb0,usb1", "--socket", sock}); code != 0 {
		t.Fatalf("cellular-saver exit %d", code)
	}
	if !ctrl.saverOn || ctrl.status.CellularSaver.IntervalSeconds != 45 || len(ctrl.status.CellularSaver.Interfaces) != 2 {
		t.Fatalf("saver not updated: %+v", ctrl.status.CellularSaver)
	}

	if code := Run([]string{"usage", "--socket", sock}); code != 0 {
		t.Fatalf("usage exit %d", code)
	}
	if code := Run([]string{"usage", "reset", "--socket", sock}); code != 0 || !ctrl.reset {
		t.Fatalf("usage reset exit %d reset=%v", code, ctrl.reset)
	}

	if code := Run([]string{"data-cap", "on", "--limit", "5GB", "--action", "pause", "--interfaces", "usb0", "--socket", sock}); code != 0 {
		t.Fatalf("data-cap exit %d", code)
	}
	if ctrl.cap.Enabled == nil || !*ctrl.cap.Enabled || ctrl.cap.LimitValue == nil || *ctrl.cap.LimitValue != 5 || ctrl.cap.Action == nil || *ctrl.cap.Action != "pause_failover" {
		t.Fatalf("data cap request=%+v", ctrl.cap)
	}

	if code := Run([]string{"thresholds", "--latency", "90ms", "--loss", "12", "--socket", sock}); code != 0 {
		t.Fatalf("thresholds exit %d", code)
	}
	if ctrl.status.Thresholds.LatencyThresholdMs != 90 || ctrl.status.Thresholds.PacketLossThreshold != 12 {
		t.Fatalf("thresholds=%+v", ctrl.status.Thresholds)
	}

	if code := Run([]string{"profile", "set", "gaming", "--socket", sock}); code != 0 {
		t.Fatalf("profile set exit %d", code)
	}
	if ctrl.status.Profile.Current != "gaming" || ctrl.status.Thresholds.PacketLossThreshold != 2 {
		t.Fatalf("profile=%+v thresholds=%+v", ctrl.status.Profile, ctrl.status.Thresholds)
	}
	if code := Run([]string{"balance", "set", "auto", "--allow-metered", "on", "--overflow-mbps", "55", "--overflow-latency-ms", "90", "--cooldown", "12", "--weight", "eth0=2", "--socket", sock}); code != 0 {
		t.Fatalf("balance exit %d", code)
	}
	if ctrl.status.LoadBalance.Mode != "auto" || !ctrl.status.LoadBalance.AllowMetered || ctrl.status.LoadBalance.OverflowMbps != 55 || ctrl.status.LoadBalance.CooldownSec != 12 {
		t.Fatalf("balance=%+v", ctrl.status.LoadBalance)
	}
	if ctrl.status.LoadBalance.Weights["eth0"] != 2 {
		t.Fatalf("weights=%v", ctrl.status.LoadBalance.Weights)
	}
	if code := Run([]string{"balance", "on", "--socket", sock}); code != 0 {
		t.Fatalf("balance on exit %d", code)
	}
	if ctrl.status.LoadBalance.Mode != "on" {
		t.Fatalf("balance mode=%s", ctrl.status.LoadBalance.Mode)
	}

	if code := Run([]string{"vpn", "mode", "protect", "--socket", sock}); code != 0 {
		t.Fatalf("vpn mode exit %d", code)
	}
	if ctrl.status.VPN.Mode != "protect" {
		t.Fatalf("vpn=%+v", ctrl.status.VPN)
	}
	if code := Run([]string{"vpn", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("vpn status --json exit %d", code)
	}
	if code := Run([]string{"vpn", "mode", "bogus", "--socket", sock}); code != 2 {
		t.Fatalf("invalid vpn mode exit %d", code)
	}

	if code := Run([]string{"dns", "mode", "off", "--socket", sock}); code != 0 {
		t.Fatalf("dns mode exit %d", code)
	}
	if ctrl.status.DNS.Mode != "off" {
		t.Fatalf("dns=%+v", ctrl.status.DNS)
	}
	if code := Run([]string{"dns", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("dns status --json exit %d", code)
	}
	if code := Run([]string{"dns", "flush", "--socket", sock}); code != 0 {
		t.Fatalf("dns flush exit %d", code)
	}
	if code := Run([]string{"dns", "mode", "bogus", "--socket", sock}); code != 2 {
		t.Fatalf("invalid dns mode exit %d", code)
	}

	if code := Run([]string{"conntrack", "mode", "off", "--socket", sock}); code != 0 {
		t.Fatalf("conntrack mode exit %d", code)
	}
	if ctrl.status.Conntrack.Mode != "off" {
		t.Fatalf("conntrack=%+v", ctrl.status.Conntrack)
	}
	if code := Run([]string{"conntrack", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("conntrack status --json exit %d", code)
	}
	if code := Run([]string{"conntrack", "flush", "--socket", sock}); code != 0 {
		t.Fatalf("conntrack flush exit %d", code)
	}
	if code := Run([]string{"conntrack", "mode", "bogus", "--socket", sock}); code != 2 {
		t.Fatalf("invalid conntrack mode exit %d", code)
	}

	if code := Run([]string{"ipv6", "mode", "off", "--socket", sock}); code != 0 {
		t.Fatalf("ipv6 mode exit %d", code)
	}
	if ctrl.status.IPv6.Mode != "off" {
		t.Fatalf("ipv6=%+v", ctrl.status.IPv6)
	}
	if code := Run([]string{"ipv6", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("ipv6 status --json exit %d", code)
	}
	if code := Run([]string{"ipv6", "--socket", sock}); code != 0 {
		t.Fatalf("ipv6 exit %d", code)
	}
	if code := Run([]string{"ipv6", "mode", "bogus", "--socket", sock}); code != 2 {
		t.Fatalf("invalid ipv6 mode exit %d", code)
	}

	if code := Run([]string{"rpfilter", "mode", "off", "--socket", sock}); code != 0 {
		t.Fatalf("rpfilter mode exit %d", code)
	}
	if ctrl.status.RPFilter.Mode != "off" {
		t.Fatalf("rpfilter=%+v", ctrl.status.RPFilter)
	}
	if code := Run([]string{"rpfilter", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("rpfilter status --json exit %d", code)
	}
	if code := Run([]string{"rpfilter", "--socket", sock}); code != 0 {
		t.Fatalf("rpfilter exit %d", code)
	}
	if code := Run([]string{"rpfilter", "mode", "bogus", "--socket", sock}); code != 2 {
		t.Fatalf("invalid rpfilter mode exit %d", code)
	}

	if code := Run([]string{"recovery", "disable", "--socket", sock}); code != 0 {
		t.Fatalf("recovery disable exit %d", code)
	}
	if ctrl.status.Recovery.Enabled {
		t.Fatal("recovery should be disabled")
	}
	if code := Run([]string{"recovery", "enable", "--socket", sock}); code != 0 {
		t.Fatalf("recovery enable exit %d", code)
	}
	if !ctrl.status.Recovery.Enabled {
		t.Fatal("recovery should be enabled")
	}
	if code := Run([]string{"recovery", "set", "--after", "45s", "--cooldown", "90s", "--scope", "all", "--max-attempts", "3", "--hook", "logger recover", "--socket", sock}); code != 0 {
		t.Fatalf("recovery set exit %d", code)
	}
	if ctrl.status.Recovery.After != "45s" || ctrl.status.Recovery.Cooldown != "90s" || ctrl.status.Recovery.Scope != "all" || ctrl.status.Recovery.MaxAttempts != 3 || ctrl.status.Recovery.HookCommand != "logger recover" {
		t.Fatalf("recovery=%+v", ctrl.status.Recovery)
	}
	if code := Run([]string{"recovery", "trigger", "usb0", "--socket", sock}); code != 0 {
		t.Fatalf("recovery trigger exit %d", code)
	}
	if len(ctrl.status.Recovery.Events) != 1 || ctrl.status.Recovery.Events[0].Iface != "usb0" {
		t.Fatalf("recovery events=%v", ctrl.status.Recovery.Events)
	}
	if code := Run([]string{"recovery", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("recovery status --json exit %d", code)
	}
	if code := Run([]string{"doctor", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("doctor --json exit %d", code)
	}
	if code := Run([]string{"doctor", "--socket", sock}); code != 0 {
		t.Fatalf("doctor exit %d", code)
	}

	if code := Run([]string{"nm", "mode", "enabled", "--socket", sock}); code != 0 {
		t.Fatalf("nm mode exit %d", code)
	}
	if ctrl.status.NetworkManager.Mode != "enabled" {
		t.Fatalf("nm=%+v", ctrl.status.NetworkManager)
	}
	if code := Run([]string{"netmgr", "status", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("netmgr status --json exit %d", code)
	}
	if code := Run([]string{"netmgr", "mode", "auto", "--socket", sock}); code != 0 {
		t.Fatalf("netmgr mode auto exit %d", code)
	}
	if ctrl.status.NetworkManager.Mode != "auto" {
		t.Fatalf("netmgr=%+v", ctrl.status.NetworkManager)
	}
	if code := Run([]string{"netmgr", "mode", "bogus", "--socket", sock}); code != 2 {
		t.Fatalf("invalid netmgr mode exit %d", code)
	}

	if code := Run([]string{"notify", "on", "--socket", sock}); code != 0 || !ctrl.notifyOn {
		t.Fatalf("notify on exit %d enabled=%v", code, ctrl.notifyOn)
	}
	if code := Run([]string{"notify", "test", "--socket", sock}); code != 0 {
		t.Fatalf("notify test exit %d", code)
	}
	if code := Run([]string{"notify", "list", "--socket", sock}); code != 0 {
		t.Fatalf("notify list exit %d", code)
	}
	if code := Run([]string{"notify", "slack", "set", "--webhook-url", "https://hooks.slack.example/secret", "--socket", sock}); code != 0 {
		t.Fatalf("notify slack set exit %d", code)
	}
	if s := ctrl.notifyUpd.Slack; s == nil || s.WebhookURL == nil || *s.WebhookURL != "https://hooks.slack.example/secret" {
		t.Fatalf("slack set payload=%+v", ctrl.notifyUpd.Slack)
	}
	if code := Run([]string{"notify", "slack", "on", "--socket", sock}); code != 0 || !ctrl.notifyView.Slack.Enabled {
		t.Fatalf("notify slack on exit %d enabled=%v", code, ctrl.notifyView.Slack.Enabled)
	}
	if code := Run([]string{"notify", "email", "set", "--host", "smtp.example.com", "--password", "smtp-secret", "--from", "a@example.com", "--to", "b@example.com", "--socket", sock}); code != 0 {
		t.Fatalf("notify email set exit %d", code)
	}
	if ctrl.notifyUpd.Email == nil || ctrl.notifyUpd.Email.Host == nil || *ctrl.notifyUpd.Email.Host != "smtp.example.com" {
		t.Fatalf("email set payload=%+v", ctrl.notifyUpd.Email)
	}
	if code := Run([]string{"notify", "test", "gotify", "--socket", sock}); code != 0 || ctrl.notifyTest != "gotify" {
		t.Fatalf("notify test gotify exit %d channel=%q", code, ctrl.notifyTest)
	}
	if code := Run([]string{"notify", "events", "--failover", "off", "--link-up", "off", "--socket", sock}); code != 0 {
		t.Fatalf("notify events exit %d", code)
	}
	if ctrl.notifyUpd.Events == nil || ctrl.notifyUpd.Events.Failover == nil || *ctrl.notifyUpd.Events.Failover {
		t.Fatalf("notify events payload=%+v", ctrl.notifyUpd.Events)
	}
	if ctrl.notifyView.Events.Failover || ctrl.notifyView.Events.LinkUp {
		t.Fatalf("notify events view=%+v", ctrl.notifyView.Events)
	}
	if code := Run([]string{"switch", "usb0", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("switch --json exit %d", code)
	}

	if code := Run([]string{"notify", "teams", "test", "--socket", sock}); code != 0 || ctrl.notifyTest != "teams" {
		t.Fatalf("notify teams test exit %d channel=%q", code, ctrl.notifyTest)
	}

	if code := Run([]string{"web-auth", "status", "--socket", sock}); code != 0 {
		t.Fatalf("web-auth status exit %d", code)
	}
	if code := Run([]string{"web", "lang", "--socket", sock}); code != 0 {
		t.Fatalf("web lang status exit %d", code)
	}
	if code := Run([]string{"web", "lang", "list", "--socket", sock}); code != 0 {
		t.Fatalf("web lang list exit %d", code)
	}
	if code := Run([]string{"web", "lang", "he", "--socket", sock}); code != 0 || ctrl.webLang != "he" {
		t.Fatalf("web lang he exit %d lang=%q", code, ctrl.webLang)
	}
	if code := Run([]string{"web-lang", "auto", "--socket", sock}); code != 0 || ctrl.webLang != "" {
		t.Fatalf("web-lang auto exit %d lang=%q", code, ctrl.webLang)
	}
	if code := Run([]string{"web", "lang", "de", "--socket", sock}); code != 0 || ctrl.webLang != "de" {
		t.Fatalf("web lang de exit %d lang=%q", code, ctrl.webLang)
	}
	if code := Run([]string{"web", "trust-usb", "status", "--socket", sock}); code != 0 {
		t.Fatalf("web trust-usb status exit %d", code)
	}
	if code := Run([]string{"web", "trust-usb", "on", "--socket", sock}); code != 0 || !ctrl.trustUSB {
		t.Fatalf("web trust-usb on exit %d enabled=%v", code, ctrl.trustUSB)
	}
	if code := Run([]string{"web", "trust-usb", "off", "--socket", sock}); code != 0 || ctrl.trustUSB {
		t.Fatalf("web trust-usb off exit %d enabled=%v", code, ctrl.trustUSB)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "correct-horse\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	oldStdin := os.Stdin
	os.Stdin = r
	code := Run([]string{"web-auth", "set", "--password-stdin", "--socket", sock})
	os.Stdin = oldStdin
	_ = r.Close()
	if code != 0 || !ctrl.authOn || ctrl.password != "correct-horse" {
		t.Fatalf("web-auth set exit %d auth=%v", code, ctrl.authOn)
	}
	if code := Run([]string{"web-auth", "disable", "--socket", sock}); code != 0 || ctrl.authOn {
		t.Fatalf("web-auth disable exit %d auth=%v", code, ctrl.authOn)
	}

	if code := Run([]string{"metrics", "--range", "7d", "--json", "--socket", sock}); code != 0 {
		t.Fatalf("metrics exit %d", code)
	}
	if code := Run([]string{"test-failover", "--duration", "1s", "--socket", sock}); code != 0 {
		t.Fatalf("test-failover exit %d", code)
	}

	cancel()
	select {
	case <-errCh:
	case <-time.After(2 * time.Second):
		t.Fatal("api server did not stop")
	}
}
