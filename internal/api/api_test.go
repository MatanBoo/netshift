package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
