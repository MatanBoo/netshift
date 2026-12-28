package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MatanBoo/netshift/internal/config"
)

func TestRawConfigRequiresWebPassword(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/config")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthenticated raw config status=%d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "password") {
		t.Fatalf("expected password error, got %s", body)
	}

	resp, err = http.Post(srv.URL+"/api/v1/config/apply", "application/json", strings.NewReader(`{"yaml":"interfaces:\n  primary:\n    name: eth0\n  backup:\n    name: usb0\n"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("raw config apply without password status=%d", resp.StatusCode)
	}
}

func TestRawConfigAllowedAfterPasswordLogin(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{Password: "secret-pass"}))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/config", nil)
	req.SetBasicAuth("netshift", "secret-pass")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("authenticated raw config status=%d body=%s", resp.StatusCode, body)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc["yaml"] == "" {
		t.Fatal("expected config yaml")
	}
}
