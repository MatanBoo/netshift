package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/notify"
)

type fakeCtrl struct {
	status     Status
	history    any
	switched   string
	autoed     bool
	autoDHCP   *bool
	ecoStandby *bool
	err        error
}

func (f *fakeCtrl) Status() Status { return f.status }
func (f *fakeCtrl) Switch(target string) error {
	if f.err != nil {
		return f.err
	}
	f.switched = target
	f.status.Mode = "manual"
	f.status.Active = target
	return nil
}
func (f *fakeCtrl) Auto() error {
	f.autoed = true
	f.status.Mode = "auto"
	return f.err
}
func (f *fakeCtrl) SetAutoDHCP(enabled bool) error {
	f.autoDHCP = &enabled
	f.status.AutoDHCP = enabled
	return f.err
}
func (f *fakeCtrl) UpdateEcoStandby(req EcoStandbyRequest) error {
	if req.Enabled != nil {
		f.ecoStandby = req.Enabled
		f.status.EcoStandby = *req.Enabled
		f.status.CellularSaver.Enabled = *req.Enabled
	}
	if req.Interfaces != nil {
		f.status.CellularSaver.Interfaces = append([]string(nil), (*req.Interfaces)...)
	}
	if req.IntervalSeconds != nil {
		f.status.CellularSaver.IntervalSeconds = *req.IntervalSeconds
	}
	if f.status.EcoStandby {
		f.status.BackupProbeInterval = "30s"
	} else {
		f.status.BackupProbeInterval = "2s"
	}
	return f.err
}
func (f *fakeCtrl) History(limit int) any { return f.history }
func (f *fakeCtrl) ResetUsage() error     { return f.err }
func (f *fakeCtrl) Metrics(rangeName string) (MetricsResponse, error) {
	if rangeName != "" && rangeName != "24h" && rangeName != "7d" {
		return MetricsResponse{}, errString("range must be 24h or 7d")
	}
	if rangeName == "" {
		rangeName = "24h"
	}
	return MetricsResponse{Range: rangeName, Interval: "1m", Interfaces: []MetricsSeries{}}, f.err
}
func (f *fakeCtrl) TestFailover(duration time.Duration) error { return f.err }
func (f *fakeCtrl) UpdateDataCap(req DataCapRequest) error    { return f.err }
func (f *fakeCtrl) UpdateThresholds(req ThresholdsRequest) error {
	return f.err
}
func (f *fakeCtrl) SetProfile(name string) error {
	f.status.Profile.Current = name
	return f.err
}
func (f *fakeCtrl) SetNetworkManagerMode(mode string) error {
	f.status.NetworkManager.Mode = mode
	return f.err
}
func (f *fakeCtrl) SetVPNMode(mode string) error {
	f.status.VPN.Mode = mode
	return f.err
}
func (f *fakeCtrl) Conntrack() ConntrackStatus { return f.status.Conntrack }
func (f *fakeCtrl) UpdateConntrack(req ConntrackRequest) error {
	if req.Mode != "" {
		f.status.Conntrack.Mode = req.Mode
	}
	if req.Action == "flush" {
		f.status.Conntrack.LastFlushIP = "203.0.113.10"
		f.status.Conntrack.LastFlushedCount = 2
	}
	return f.err
}
func (f *fakeCtrl) DNS() DNSStatus { return f.status.DNS }
func (f *fakeCtrl) UpdateDNS(req DNSRequest) error {
	if req.Mode != "" {
		f.status.DNS.Mode = req.Mode
	}
	if req.Action == "flush" {
		f.status.DNS.LastError = ""
	}
	return f.err
}
func (f *fakeCtrl) IPv6() IPv6Status { return f.status.IPv6 }
func (f *fakeCtrl) UpdateIPv6(req IPv6Request) error {
	if req.Mode != "" {
		f.status.IPv6.Mode = req.Mode
	}
	return f.err
}
func (f *fakeCtrl) RPFilter() RPFilterStatus { return f.status.RPFilter }
func (f *fakeCtrl) UpdateRPFilter(req RPFilterRequest) error {
	if req.Mode != "" {
		f.status.RPFilter.Mode = req.Mode
	}
	return f.err
}
func (f *fakeCtrl) Recovery() RecoveryStatus { return f.status.Recovery }
func (f *fakeCtrl) UpdateRecovery(req RecoveryRequest) error {
	if req.Enabled != nil {
		f.status.Recovery.Enabled = *req.Enabled
	}
	if req.After != nil {
		f.status.Recovery.After = *req.After
	}
	if req.Cooldown != nil {
		f.status.Recovery.Cooldown = *req.Cooldown
	}
	if req.Scope != nil {
		f.status.Recovery.Scope = *req.Scope
	}
	if req.MaxAttempts != nil {
		f.status.Recovery.MaxAttempts = *req.MaxAttempts
	}
	if req.HookCommand != nil {
		f.status.Recovery.HookCommand = *req.HookCommand
	}
	if req.Trigger != "" {
		f.status.Recovery.Events = append(f.status.Recovery.Events, RecoveryEvent{Iface: req.Trigger, Result: "ok", Manual: true})
	}
	return f.err
}
func (f *fakeCtrl) Doctor() DoctorReport {
	return DoctorReport{OK: true, Passed: 1, Checks: []DoctorCheck{{ID: "daemon", Name: "Daemon", Status: "PASS", Detail: "ok"}}}
}
func (f *fakeCtrl) UpdateLoadBalance(req LoadBalanceRequest) error {
	if req.Mode != nil {
		f.status.LoadBalance.Mode = *req.Mode
	}
	if req.AllowMetered != nil {
		f.status.LoadBalance.AllowMetered = *req.AllowMetered
	}
	if req.OverflowMbps != nil {
		f.status.LoadBalance.OverflowMbps = *req.OverflowMbps
	}
	if req.OverflowLatencyMs != nil {
		f.status.LoadBalance.OverflowLatencyMs = *req.OverflowLatencyMs
	}
	if req.CooldownSec != nil {
		f.status.LoadBalance.CooldownSec = *req.CooldownSec
	}
	if req.Weights != nil {
		f.status.LoadBalance.Weights = *req.Weights
	}
	return f.err
}

type errString string

func (e errString) Error() string { return string(e) }

func TestStatusSwitchAutoHistory(t *testing.T) {
	ctrl := &fakeCtrl{
		status:  Status{Mode: "auto", Active: "eth0", ActiveRole: "primary", Uptime: "1s"},
		history: []map[string]string{{"reason": "test"}},
	}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status code %d", resp.StatusCode)
	}
	var st Status
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.Active != "eth0" {
		t.Fatalf("active=%s", st.Active)
	}

	body, _ := json.Marshal(SwitchRequest{Target: "backup"})
	resp, err = http.Post(srv.URL+"/v1/switch", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ctrl.switched != "backup" {
		t.Fatalf("switch target=%s", ctrl.switched)
	}

	resp, err = http.Post(srv.URL+"/v1/auto", "application/json", bytes.NewReader([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !ctrl.autoed {
		t.Fatal("auto was not called")
	}

	resp, err = http.Post(srv.URL+"/v1/auto-dhcp", "application/json", bytes.NewReader([]byte(`{"enabled":false}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ctrl.autoDHCP == nil || *ctrl.autoDHCP {
		t.Fatal("auto-dhcp was not disabled")
	}

	resp, err = http.Post(srv.URL+"/v1/eco-standby", "application/json", bytes.NewReader([]byte(`{"enabled":false}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ctrl.ecoStandby == nil || *ctrl.ecoStandby {
		t.Fatal("eco-standby was not disabled")
	}

	resp, err = http.Post(srv.URL+"/v1/eco-standby", "application/json", bytes.NewReader([]byte(`{"enabled":true,"interfaces":["usb0"],"interval_seconds":60}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ctrl.ecoStandby == nil || !*ctrl.ecoStandby {
		t.Fatal("eco-standby full update was not applied")
	}
	if ctrl.status.CellularSaver.IntervalSeconds != 60 || len(ctrl.status.CellularSaver.Interfaces) != 1 {
		t.Fatalf("cellular saver=%+v", ctrl.status.CellularSaver)
	}

	resp, err = http.Get(srv.URL + "/v1/history?limit=5")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("history code %d", resp.StatusCode)
	}
}

func TestSwitchRequiresTarget(t *testing.T) {
	srv := httptest.NewServer(NewMux(&fakeCtrl{}))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/v1/switch", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("code=%d", resp.StatusCode)
	}
}

func TestDNSModeEndpoint(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{DNS: DNSStatus{Mode: "auto", Backend: "resolv.conf", Servers: []string{"1.1.1.1"}}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/dns")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET dns=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/dns", "application/json", bytes.NewReader([]byte(`{"mode":"off"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.DNS.Mode != "off" {
		t.Fatalf("POST dns code=%d mode=%s", resp.StatusCode, ctrl.status.DNS.Mode)
	}

	resp, err = http.Post(srv.URL+"/v1/dns", "application/json", bytes.NewReader([]byte(`{"mode":"on"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid dns mode code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/dns", "application/json", bytes.NewReader([]byte(`{"action":"flush"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("flush dns code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/dns", "application/json", bytes.NewReader([]byte(`{"action":"wipe"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid dns action code=%d", resp.StatusCode)
	}
}

func TestConntrackModeEndpoint(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{Conntrack: ConntrackStatus{Mode: "auto", DetectedBridges: []string{"docker0"}}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/conntrack")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET conntrack=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/conntrack", "application/json", bytes.NewReader([]byte(`{"mode":"off"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.Conntrack.Mode != "off" {
		t.Fatalf("POST conntrack code=%d mode=%s", resp.StatusCode, ctrl.status.Conntrack.Mode)
	}

	resp, err = http.Post(srv.URL+"/v1/conntrack", "application/json", bytes.NewReader([]byte(`{"mode":"protect"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid conntrack mode code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/conntrack", "application/json", bytes.NewReader([]byte(`{"action":"flush"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("flush conntrack code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/conntrack", "application/json", bytes.NewReader([]byte(`{"action":"wipe"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid conntrack action code=%d", resp.StatusCode)
	}
}

func TestRecoveryEndpoint(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{Recovery: RecoveryStatus{Enabled: true, After: "30s", Cooldown: "120s", Scope: "usb", MaxAttempts: 5}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/recovery")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET recovery=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/recovery", "application/json", bytes.NewReader([]byte(`{"enabled":false}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.Recovery.Enabled {
		t.Fatalf("POST recovery disable code=%d enabled=%v", resp.StatusCode, ctrl.status.Recovery.Enabled)
	}

	resp, err = http.Post(srv.URL+"/v1/recovery", "application/json", bytes.NewReader([]byte(`{"trigger":"usb0"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || len(ctrl.status.Recovery.Events) != 1 {
		t.Fatalf("trigger recovery code=%d events=%v", resp.StatusCode, ctrl.status.Recovery.Events)
	}

	resp, err = http.Post(srv.URL+"/v1/recovery", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty recovery update code=%d", resp.StatusCode)
	}
}

func TestRPFilterAndDoctorEndpoints(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{RPFilter: RPFilterStatus{Mode: "auto", All: 2, Healthy: true, Interfaces: []RPFilterInterface{{Name: "eth0", Value: 2, Effective: 2}}}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/rpfilter")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET rpfilter=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/rpfilter", "application/json", bytes.NewReader([]byte(`{"mode":"off"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.RPFilter.Mode != "off" {
		t.Fatalf("POST rpfilter code=%d mode=%s", resp.StatusCode, ctrl.status.RPFilter.Mode)
	}

	resp, err = http.Post(srv.URL+"/v1/rpfilter", "application/json", bytes.NewReader([]byte(`{"mode":"protect"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid rpfilter mode code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/rpfilter", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing rpfilter mode code=%d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/v1/doctor")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET doctor=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/doctor", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST doctor=%d", resp.StatusCode)
	}
}

func TestIPv6ModeEndpoint(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{IPv6: IPv6Status{Mode: "auto", Available: true, Interfaces: []IPv6InterfaceStatus{{Name: "eth0", Address: "2001:db8::10", Gateway: "fe80::1", DefaultActive: true}}}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/ipv6")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET ipv6=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/ipv6", "application/json", bytes.NewReader([]byte(`{"mode":"off"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.IPv6.Mode != "off" {
		t.Fatalf("POST ipv6 code=%d mode=%s", resp.StatusCode, ctrl.status.IPv6.Mode)
	}

	resp, err = http.Post(srv.URL+"/v1/ipv6", "application/json", bytes.NewReader([]byte(`{"mode":"protect"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid ipv6 mode code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/ipv6", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing ipv6 mode code=%d", resp.StatusCode)
	}
}

func TestVPNModeEndpoint(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{VPN: VPNStatus{Mode: "auto", Interfaces: []VPNInterface{}}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/vpn")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET vpn=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/vpn", "application/json", bytes.NewReader([]byte(`{"mode":"protect"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.VPN.Mode != "protect" {
		t.Fatalf("POST vpn code=%d mode=%s", resp.StatusCode, ctrl.status.VPN.Mode)
	}

	resp, err = http.Post(srv.URL+"/v1/vpn", "application/json", bytes.NewReader([]byte(`{"mode":"on"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid vpn mode code=%d", resp.StatusCode)
	}
}

func TestEcoStandbyRequiresAField(t *testing.T) {
	srv := httptest.NewServer(NewMux(&fakeCtrl{}))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/v1/eco-standby", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("code=%d", resp.StatusCode)
	}
}

func TestAutoDHCPRequiresEnabled(t *testing.T) {
	srv := httptest.NewServer(NewMux(&fakeCtrl{}))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/v1/auto-dhcp", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("code=%d", resp.StatusCode)
	}
}

type fakeAdminCtrl struct {
	fakeCtrl
	notifyOn bool
	authOn   bool
	password string
}

func (f *fakeAdminCtrl) Notifications() notify.View {
	return notify.View{Enabled: f.notifyOn}
}
func (f *fakeAdminCtrl) UpdateNotifications(upd notify.Update) (notify.View, error) {
	if upd.Enabled != nil {
		f.notifyOn = *upd.Enabled
	}
	return f.Notifications(), nil
}
func (f *fakeAdminCtrl) TestNotifications(context.Context, string) notify.TestResponse {
	return notify.TestResponse{Results: []notify.ChannelResult{{Channel: "discord", OK: true}}}
}
func (f *fakeAdminCtrl) AuthRequired() bool { return f.authOn }
func (f *fakeAdminCtrl) SetAuthPassword(password string) error {
	f.password = password
	f.authOn = true
	return nil
}
func (f *fakeAdminCtrl) DisableAuth() error {
	f.authOn = false
	f.password = ""
	return nil
}

func TestUnixNotificationsAndAuthRecovery(t *testing.T) {
	ctrl := &fakeAdminCtrl{}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/notifications")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("notifications GET=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/notifications", "application/json", bytes.NewReader([]byte(`{"enabled":true}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !ctrl.notifyOn {
		t.Fatal("notifications were not enabled")
	}

	resp, err = http.Post(srv.URL+"/v1/auth", "application/json", bytes.NewReader([]byte(`{"action":"set","password":"correct-horse"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !ctrl.authOn || ctrl.password != "correct-horse" {
		t.Fatal("password was not set")
	}

	resp, err = http.Post(srv.URL+"/v1/auth", "application/json", bytes.NewReader([]byte(`{"action":"disable"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ctrl.authOn {
		t.Fatal("password protection was not disabled")
	}
}

func TestProfileAndNetworkManagerEndpoints(t *testing.T) {
	ctrl := &fakeCtrl{status: Status{Profile: ProfileStatus{Current: "balanced"}, NetworkManager: NetworkManagerStatus{Mode: "auto"}}}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/profile")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("profile GET=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/profile", "application/json", bytes.NewReader([]byte(`{"profile":"gaming"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.Profile.Current != "gaming" {
		t.Fatalf("profile POST=%d current=%s", resp.StatusCode, ctrl.status.Profile.Current)
	}

	resp, err = http.Post(srv.URL+"/v1/balance", "application/json", bytes.NewReader([]byte(`{"mode":"auto","allow_metered":true,"overflow_mbps":55}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.LoadBalance.Mode != "auto" || !ctrl.status.LoadBalance.AllowMetered {
		t.Fatalf("balance POST=%d status=%+v", resp.StatusCode, ctrl.status.LoadBalance)
	}

	resp, err = http.Get(srv.URL + "/v1/balance")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("balance GET=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/network-manager", "application/json", bytes.NewReader([]byte(`{"mode":"enabled"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.NetworkManager.Mode != "enabled" {
		t.Fatalf("nm POST=%d mode=%s", resp.StatusCode, ctrl.status.NetworkManager.Mode)
	}

	resp, err = http.Get(srv.URL + "/v1/netmgr")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("netmgr GET=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/network-manager", "application/json", bytes.NewReader([]byte(`{"mode":"bogus"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid nm mode code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/network-manager", "application/json", bytes.NewReader([]byte(`{`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid nm JSON code=%d", resp.StatusCode)
	}

	resp, err = http.Post(srv.URL+"/v1/network-manager", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing nm mode code=%d", resp.StatusCode)
	}
}

func TestHistoryRejectsBadLimit(t *testing.T) {
	srv := httptest.NewServer(NewMux(&fakeCtrl{}))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/history?limit=nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("code=%d", resp.StatusCode)
	}
}
