package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
)

type fakeCtrl struct {
	status     api.Status
	history    any
	target     string
	autoed     bool
	autoDHCP   *bool
	ecoStandby *bool
}

func (f *fakeCtrl) Status() api.Status { return f.status }
func (f *fakeCtrl) Switch(target string) error {
	f.target = target
	f.status.Active = target
	f.status.Mode = "manual"
	return nil
}
func (f *fakeCtrl) Auto() error {
	f.autoed = true
	f.status.Mode = "auto"
	return nil
}
func (f *fakeCtrl) SetAutoDHCP(enabled bool) error {
	f.autoDHCP = &enabled
	f.status.AutoDHCP = enabled
	return nil
}
func (f *fakeCtrl) UpdateEcoStandby(req api.EcoStandbyRequest) error {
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
	return nil
}
func (f *fakeCtrl) History(limit int) any { return f.history }
func (f *fakeCtrl) ResetUsage() error     { return nil }
func (f *fakeCtrl) Metrics(rangeName string) (api.MetricsResponse, error) {
	if rangeName == "" {
		rangeName = "24h"
	}
	return api.MetricsResponse{Range: rangeName, Interval: "1m"}, nil
}
func (f *fakeCtrl) TestFailover(duration time.Duration) error { return nil }
func (f *fakeCtrl) UpdateDataCap(req api.DataCapRequest) error {
	return nil
}
func (f *fakeCtrl) UpdateThresholds(req api.ThresholdsRequest) error {
	return nil
}
func (f *fakeCtrl) SetProfile(name string) error {
	f.status.Profile.Current = name
	return nil
}
func (f *fakeCtrl) SetNetworkManagerMode(mode string) error {
	f.status.NetworkManager.Mode = mode
	return nil
}
func (f *fakeCtrl) SetVPNMode(mode string) error {
	f.status.VPN.Mode = mode
	return nil
}
func (f *fakeCtrl) Conntrack() api.ConntrackStatus { return f.status.Conntrack }
func (f *fakeCtrl) UpdateConntrack(req api.ConntrackRequest) error {
	if req.Mode != "" {
		f.status.Conntrack.Mode = req.Mode
	}
	return nil
}
func (f *fakeCtrl) DNS() api.DNSStatus { return f.status.DNS }
func (f *fakeCtrl) UpdateDNS(req api.DNSRequest) error {
	if req.Mode != "" {
		f.status.DNS.Mode = req.Mode
	}
	return nil
}
func (f *fakeCtrl) IPv6() api.IPv6Status { return f.status.IPv6 }
func (f *fakeCtrl) UpdateIPv6(req api.IPv6Request) error {
	if req.Mode != "" {
		f.status.IPv6.Mode = req.Mode
	}
	return nil
}
func (f *fakeCtrl) RPFilter() api.RPFilterStatus { return f.status.RPFilter }
func (f *fakeCtrl) UpdateRPFilter(req api.RPFilterRequest) error {
	if req.Mode != "" {
		f.status.RPFilter.Mode = req.Mode
	}
	return nil
}
func (f *fakeCtrl) Recovery() api.RecoveryStatus { return f.status.Recovery }
func (f *fakeCtrl) UpdateRecovery(req api.RecoveryRequest) error {
	if req.Enabled != nil {
		f.status.Recovery.Enabled = *req.Enabled
	}
	if req.Trigger != "" {
		f.status.Recovery.Events = append(f.status.Recovery.Events, api.RecoveryEvent{Iface: req.Trigger, Result: "ok", Manual: true})
	}
	return nil
}
func (f *fakeCtrl) Doctor() api.DoctorReport {
	return api.DoctorReport{OK: true, Passed: 1, Checks: []api.DoctorCheck{{ID: "daemon", Name: "Daemon", Status: "PASS", Detail: "ok"}}}
}
func (f *fakeCtrl) UpdateLoadBalance(req api.LoadBalanceRequest) error {
	if req.Mode != nil {
		f.status.LoadBalance.Mode = *req.Mode
	}
	if req.AllowMetered != nil {
		f.status.LoadBalance.AllowMetered = *req.AllowMetered
	}
	return nil
}

func testHandler(cfg config.WebConfig) (http.Handler, *fakeCtrl) {
	ctrl := &fakeCtrl{
		status: api.Status{
			Mode: "auto", Active: "eth0", ActiveRole: "primary", Uptime: "3s",
			Interfaces: []api.InterfaceStatus{{
				Name: "eth0", Role: "primary", State: "up",
				Samples: []api.ProbeSample{{Success: true, LatencyMs: 18}},
			}},
		},
		history: []map[string]string{{"reason": "eth0 link down"}},
	}
	return Handler(ctrl, cfg), ctrl
}

func TestServesEmbeddedUIAssets(t *testing.T) {
	h, _ := testHandler(config.WebConfig{})
	srv := httptest.NewServer(h)
	defer srv.Close()

	for _, path := range []string{"/", "/index.html", "/app.css", "/i18n.js", "/app.js", "/i18n/en.json", "/i18n/ar.json", "/i18n/zh.json", "/manifest.json", "/sw.js", "/icons/icon.svg", "/icons/icon-192.png", "/icons/apple-touch-icon.png"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s status %d", path, resp.StatusCode)
		}
		if len(body) == 0 {
			t.Fatalf("%s empty body", path)
		}
		if path == "/" || path == "/index.html" {
			if !bytes.Contains(body, []byte("Auto-DHCP")) {
				t.Fatal("dashboard should include the Auto-DHCP toggle")
			}
			if !bytes.Contains(body, []byte("Cellular Saver")) {
				t.Fatal("dashboard should include the Cellular Saver section")
			}
			if !bytes.Contains(body, []byte("Notifications")) {
				t.Fatal("dashboard should include the Notifications card")
			}
			if !bytes.Contains(body, []byte("Test Failover")) {
				t.Fatal("dashboard should include the Test Failover button")
			}
			if !bytes.Contains(body, []byte("Cellular Data Cap")) {
				t.Fatal("dashboard should include the Cellular Data Cap section")
			}
			if !bytes.Contains(body, []byte("Failover profile")) {
				t.Fatal("dashboard should include the failover profile selector")
			}
			if !bytes.Contains(body, []byte("NetworkManager harmony")) {
				t.Fatal("dashboard should include NetworkManager harmony controls")
			}
			if !bytes.Contains(body, []byte("Network Manager Compatibility")) {
				t.Fatal("dashboard should include Network Manager Compatibility controls")
			}
			if !bytes.Contains(body, []byte("Load balancing")) {
				t.Fatal("dashboard should include the Load Balancing control")
			}
			if !bytes.Contains(body, []byte("id=\"balance-warn\"")) {
				t.Fatal("dashboard should include the load balancing warning button")
			}
			if !bytes.Contains(body, []byte("Network &amp; Failover")) && !bytes.Contains(body, []byte("Network & Failover")) {
				t.Fatal("dashboard should include the Network & Failover category")
			}
			if !bytes.Contains(body, []byte("Slack")) || !bytes.Contains(body, []byte("Pushover")) || !bytes.Contains(body, []byte("Gotify")) {
				t.Fatal("dashboard should include the new notification channels")
			}
			if !bytes.Contains(body, []byte("עברית")) || !bytes.Contains(body, []byte("العربية")) || !bytes.Contains(body, []byte("Русский")) {
				t.Fatal("dashboard should include the native-name language dropdown")
			}
			if !bytes.Contains(body, []byte(`aria-haspopup="listbox"`)) {
				t.Fatal("language button should expose an accessible listbox")
			}
		}
	}

	resp, err := http.Get(srv.URL + "/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var man map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&man); err != nil {
		t.Fatal(err)
	}
	if man["name"] != "netshift" || man["display"] != "standalone" {
		t.Fatalf("manifest=%v", man)
	}

	resp, err = http.Get(srv.URL + "/sw.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sw, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(sw, []byte("/api/")) {
		t.Fatal("service worker should mention /api/ so live responses stay uncached")
	}
}

func TestAPIStatusSwitchHistoryAndAlias(t *testing.T) {
	h, ctrl := testHandler(config.WebConfig{})
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("api cache-control=%q", cc)
	}

	body, _ := json.Marshal(api.SwitchRequest{Target: "backup"})
	resp, err = http.Post(srv.URL+"/api/v1/switch", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ctrl.target != "backup" {
		t.Fatalf("switch target=%s", ctrl.target)
	}

	resp, err = http.Post(srv.URL+"/v1/auto", "application/json", bytes.NewReader([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !ctrl.autoed {
		t.Fatal("auto not called")
	}

	resp, err = http.Post(srv.URL+"/api/v1/auto-dhcp", "application/json", bytes.NewReader([]byte(`{"enabled":false}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("auto-dhcp status %d", resp.StatusCode)
	}
	if ctrl.autoDHCP == nil || *ctrl.autoDHCP {
		t.Fatal("auto-dhcp toggle was not applied")
	}
	var st api.Status
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.AutoDHCP {
		t.Fatal("status should report auto_dhcp=false")
	}

	resp, err = http.Post(srv.URL+"/api/v1/eco-standby", "application/json", bytes.NewReader([]byte(`{"enabled":true,"interfaces":["usb0"],"interval_seconds":60}`)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("eco-standby status %d", resp.StatusCode)
	}
	if ctrl.ecoStandby == nil || !*ctrl.ecoStandby {
		t.Fatal("eco-standby toggle was not applied")
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if !st.EcoStandby || st.CellularSaver.IntervalSeconds != 60 {
		t.Fatalf("status cellular saver=%+v", st.CellularSaver)
	}

	resp, err = http.Get(srv.URL + "/api/v1/history?limit=5")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("history %d", resp.StatusCode)
	}
}

func TestSSESnapshot(t *testing.T) {
	h, _ := testHandler(config.WebConfig{})
	srv := httptest.NewServer(h)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type=%s", ct)
	}

	done := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		var event, data string
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && event == "snapshot" && data != "" {
				done <- data
				return
			}
		}
	}()

	select {
	case data := <-done:
		var snap Snapshot
		if err := json.Unmarshal([]byte(data), &snap); err != nil {
			t.Fatal(err)
		}
		if snap.Status.Active != "eth0" {
			t.Fatalf("snapshot=%+v", snap)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSE snapshot")
	}
}

func TestSSEPushesAfterMutation(t *testing.T) {
	h, ctrl := testHandler(config.WebConfig{})
	srv := httptest.NewServer(h)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	snaps := make(chan Snapshot, 8)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		var event, data string
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && event == "snapshot" && data != "" {
				var snap Snapshot
				if err := json.Unmarshal([]byte(data), &snap); err == nil {
					snaps <- snap
				}
				event, data = "", ""
			}
		}
	}()

	select {
	case <-snaps:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial SSE snapshot")
	}

	switchReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/switch", strings.NewReader(`{"target":"usb0"}`))
	switchReq.Header.Set("Content-Type", "application/json")
	switchResp, err := http.DefaultClient.Do(switchReq)
	if err != nil {
		t.Fatal(err)
	}
	switchResp.Body.Close()
	if switchResp.StatusCode != 200 {
		t.Fatalf("switch status %d", switchResp.StatusCode)
	}
	if ctrl.target != "usb0" {
		t.Fatalf("controller target=%q", ctrl.target)
	}

	deadline := time.After(800 * time.Millisecond)
	for {
		select {
		case snap := <-snaps:
			if snap.Status.Active == "usb0" && snap.Status.Mode == "manual" {
				return
			}
		case <-deadline:
			t.Fatal("SSE did not push the mutated snapshot immediately")
		}
	}
}

func TestAuthMiddleware(t *testing.T) {
	cfg := config.WebConfig{Password: "secret", Token: "tok_abc"}
	h, _ := testHandler(cfg)
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("static UI should load without auth, got %d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d", resp.StatusCode)
	}

	reqVPN, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/vpn", nil)
	resp, err = http.DefaultClient.Do(reqVPN)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated vpn=%d", resp.StatusCode)
	}

	reqVPNPost, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/vpn", bytes.NewReader([]byte(`{"mode":"protect"}`)))
	reqVPNPost.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqVPNPost)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated vpn POST=%d", resp.StatusCode)
	}

	reqDNS, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/dns", nil)
	resp, err = http.DefaultClient.Do(reqDNS)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated dns=%d", resp.StatusCode)
	}

	reqDNSPost, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/dns", bytes.NewReader([]byte(`{"mode":"off"}`)))
	reqDNSPost.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqDNSPost)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated dns POST=%d", resp.StatusCode)
	}

	reqCT, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/conntrack", nil)
	resp, err = http.DefaultClient.Do(reqCT)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated conntrack=%d", resp.StatusCode)
	}

	reqCTPost, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/conntrack", bytes.NewReader([]byte(`{"mode":"off"}`)))
	reqCTPost.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqCTPost)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated conntrack POST=%d", resp.StatusCode)
	}

	reqV6, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/ipv6", nil)
	resp, err = http.DefaultClient.Do(reqV6)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated ipv6=%d", resp.StatusCode)
	}

	reqV6Post, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/ipv6", bytes.NewReader([]byte(`{"mode":"off"}`)))
	reqV6Post.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqV6Post)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated ipv6 POST=%d", resp.StatusCode)
	}

	reqRP, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/rpfilter", nil)
	resp, err = http.DefaultClient.Do(reqRP)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated rpfilter=%d", resp.StatusCode)
	}

	reqRPPost, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/rpfilter", bytes.NewReader([]byte(`{"mode":"off"}`)))
	reqRPPost.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqRPPost)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated rpfilter POST=%d", resp.StatusCode)
	}

	reqDoc, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/doctor", nil)
	resp, err = http.DefaultClient.Do(reqDoc)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated doctor=%d", resp.StatusCode)
	}

	reqNM, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/network-manager", nil)
	resp, err = http.DefaultClient.Do(reqNM)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated network-manager=%d", resp.StatusCode)
	}

	reqNMPost, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/netmgr", bytes.NewReader([]byte(`{"mode":"enabled"}`)))
	reqNMPost.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqNMPost)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated netmgr POST=%d", resp.StatusCode)
	}

	reqDHCP, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auto-dhcp", bytes.NewReader([]byte(`{"enabled":false}`)))
	reqDHCP.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqDHCP)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated auto-dhcp=%d", resp.StatusCode)
	}

	reqEco, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/eco-standby", bytes.NewReader([]byte(`{"enabled":false}`)))
	reqEco.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(reqEco)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated eco-standby=%d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/status", nil)
	req.SetBasicAuth("netshift", "secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("basic auth status=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/v1/status", nil)
	req.Header.Set("Authorization", "Bearer tok_abc")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("bearer status=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/v1/status", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad bearer status=%d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/api/v1/events?access_token=secret")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("query token sse status=%d", resp.StatusCode)
	}

	loginBody := bytes.NewReader([]byte(`{"password":"secret"}`))
	resp, err = http.Post(srv.URL+"/api/v1/login", "application/json", loginBody)
	if err != nil {
		t.Fatal(err)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "netshift_session" {
			session = c
		}
	}
	resp.Body.Close()
	if session == nil || session.Value == "" || session.Value == "secret" || session.Value == "tok_abc" {
		t.Fatalf("login must issue an opaque session cookie, got %+v", session)
	}
	if !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie flags=%+v", session)
	}
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/v1/status", nil)
	req.AddCookie(session)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("session cookie status=%d", resp.StatusCode)
	}
}

func TestEmbeddedUIEscapesDynamicStrings(t *testing.T) {
	js, err := assets.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	for _, needle := range []string{
		`value="${escapeHtml(name)}"`,
		`${escapeHtml(role)} ${ltr(s.name)}`,
		`sessionStorage.setItem("netshift.secret"`,
		`access_token=`,
		`if (openedByHover && !pop.hidden)`,
	} {
		has := strings.Contains(src, needle)
		if needle == `if (openedByHover && !pop.hidden)` {
			if !has {
				t.Fatalf("missing load-balancing popover click guard")
			}
			continue
		}
		if strings.Contains(needle, "escapeHtml") || strings.Contains(needle, "ltr(s.name)") {
			if !has {
				t.Fatalf("missing XSS guard %q", needle)
			}
			continue
		}
		if has {
			t.Fatalf("dashboard must not persist or transmit the password via %q", needle)
		}
	}
}

func TestMetricsRequiresAuthWhenPasswordSet(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{Password: "secret"}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated metrics=%d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/metrics", nil)
	req.SetBasicAuth("netshift", "secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("authenticated metrics=%d", resp.StatusCode)
	}
}

func TestNotificationsAPIMaskingUpdateAndAuth(t *testing.T) {
	ctrl := NewDemoController()
	h := Handler(ctrl, config.WebConfig{Password: "secret"})
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/notifications")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET notifications=%d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/notifications", bytes.NewReader([]byte(`{"enabled":true}`)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST notifications=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/notifications/test", bytes.NewReader([]byte(`{"channel":"discord"}`)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST test=%d", resp.StatusCode)
	}

	auth := func(method, path, body string) *http.Response {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.SetBasicAuth("netshift", "secret")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp = auth(http.MethodPost, "/api/v1/notifications", `{"discord":{"webhook_url":"https://discord.example/hook-secret","enabled":true},"enabled":true}`)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("update status=%d body=%s", resp.StatusCode, body)
	}
	if bytes.Contains(body, []byte("hook-secret")) {
		t.Fatalf("secret leaked in update response: %s", body)
	}
	if !bytes.Contains(body, []byte(`"webhook_url_set":true`)) {
		t.Fatalf("expected webhook_url_set: %s", body)
	}
	if !bytes.Contains(body, []byte(`"failover":true`)) {
		t.Fatalf("events should use lowercase JSON keys: %s", body)
	}

	resp = auth(http.MethodGet, "/api/v1/notifications", "")
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if bytes.Contains(body, []byte("hook-secret")) {
		t.Fatalf("secret leaked in GET: %s", body)
	}

	resp = auth(http.MethodPost, "/api/v1/notifications", `{"enabled":false,"discord":{"webhook_url":"********"}}`)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("mute status=%d body=%s", resp.StatusCode, body)
	}
	view := ctrl.Notifications()
	if view.Enabled {
		t.Fatal("master switch should mute")
	}
	if !view.Discord.Enabled || !view.Discord.WebhookURLSet {
		t.Fatalf("mute dropped channel settings: %+v", view.Discord)
	}

	resp = auth(http.MethodPost, "/api/v1/notifications/test", `{"channel":"ntfy"}`)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("test status=%d body=%s", resp.StatusCode, body)
	}
}

func TestDemoControllerHasDualWANAndHistory(t *testing.T) {
	d := NewDemoController()
	st := d.Status()
	if len(st.Interfaces) != 3 {
		t.Fatalf("ifaces=%d", len(st.Interfaces))
	}
	if len(st.Interfaces[0].Samples) < 10 || len(st.Interfaces[1].Samples) < 10 || len(st.Interfaces[2].Samples) < 10 {
		t.Fatal("expected sparkline samples")
	}
	events, ok := d.History(20).([]interface{})
	_ = events
	_ = ok
	raw := d.History(20)
	b, _ := json.Marshal(raw)
	if !bytes.Contains(b, []byte("eth0 link down")) {
		t.Fatalf("history=%s", b)
	}
}

func TestPublicUILanguageAndWebLangAPI(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{Password: "secret", Language: "ar"}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/ui")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("ui status %d", resp.StatusCode)
	}
	var ui api.WebLanguageStatus
	if err := json.NewDecoder(resp.Body).Decode(&ui); err != nil {
		t.Fatal(err)
	}
	if ui.Language != "ar" {
		t.Fatalf("ui language=%q", ui.Language)
	}
	if len(ui.Languages) != 9 {
		t.Fatalf("languages=%d", len(ui.Languages))
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/web-lang", strings.NewReader(`{"language":"zh"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated web-lang=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/web-lang", strings.NewReader(`{"language":"zh"}`))
	req.SetBasicAuth("netshift", "secret")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("web-lang status %d", resp.StatusCode)
	}
	if ctrl.WebLanguage() != "zh" {
		t.Fatalf("demo language=%q", ctrl.WebLanguage())
	}
}

func TestWave2DemoAPIAndMetrics(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Contains(body, []byte("netshift_up")) {
		t.Fatalf("metrics status=%d body=%s", resp.StatusCode, body)
	}

	resp, err = http.Get(srv.URL + "/api/v1/interfaces")
	if err != nil {
		t.Fatal(err)
	}
	var ifaces api.InterfacesResponse
	if err := json.NewDecoder(resp.Body).Decode(&ifaces); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(ifaces.Interfaces) != 3 {
		t.Fatalf("interfaces=%d", len(ifaces.Interfaces))
	}

	resp, err = http.Post(srv.URL+"/api/v1/interfaces/reorder", "application/json", bytes.NewReader([]byte(`{"interfaces":["wlan0","eth0","usb0"]}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("reorder status=%d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/api/v1/integrations/homeassistant")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("homeassistant status=%d", resp.StatusCode)
	}
}

func TestRPFilterAndDoctorRequireAuthAndValidate(t *testing.T) {
	cfg := config.WebConfig{Password: "secret", Token: "tok_abc"}
	h, ctrl := testHandler(cfg)
	ctrl.status.RPFilter = api.RPFilterStatus{Mode: "auto", All: 2, Healthy: true}
	srv := httptest.NewServer(h)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/rpfilter", nil)
	req.Header.Set("Authorization", "Bearer tok_abc")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("bearer rpfilter=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/rpfilter", bytes.NewReader([]byte(`{"mode":"off"}`)))
	req.Header.Set("Authorization", "Bearer tok_abc")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || ctrl.status.RPFilter.Mode != "off" {
		t.Fatalf("POST rpfilter code=%d mode=%s", resp.StatusCode, ctrl.status.RPFilter.Mode)
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/rpfilter", bytes.NewReader([]byte(`{"mode":"protect"}`)))
	req.SetBasicAuth("netshift", "secret")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid rpfilter mode=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/v1/doctor", nil)
	req.SetBasicAuth("netshift", "secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("basic doctor=%d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/v1/doctor", nil)
	req.Header.Set("Authorization", "Bearer tok_abc")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("alias doctor=%d", resp.StatusCode)
	}
}
