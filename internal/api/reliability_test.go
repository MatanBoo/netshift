package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type reliabilityFake struct {
	fakeCtrl
	yaml string
}

func (f *reliabilityFake) ConfigDocument() (ConfigDocument, error) {
	return ConfigDocument{Path: "/etc/netshift/config.yaml", YAML: f.yaml}, nil
}
func (f *reliabilityFake) ValidateConfigYAML(string) error { return nil }
func (f *reliabilityFake) ApplyConfig(ConfigApplyRequest) (ConfigApplyStatus, error) {
	return ConfigApplyStatus{}, nil
}
func (f *reliabilityFake) ConfirmConfig() (ConfigApplyStatus, error) {
	return ConfigApplyStatus{}, nil
}
func (f *reliabilityFake) RollbackConfig() (ConfigApplyStatus, error) {
	return ConfigApplyStatus{}, nil
}
func (f *reliabilityFake) ConfigApplyStatus() ConfigApplyStatus { return ConfigApplyStatus{} }
func (f *reliabilityFake) SupportBundle() (string, []byte, error) {
	return "bundle.tar.gz", []byte("gz"), nil
}

func TestUnixRawConfigDoesNotRequireWebPassword(t *testing.T) {
	ctrl := &reliabilityFake{yaml: "web:\n  password: secret\n"}
	srv := httptest.NewServer(NewMux(ctrl))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unix config status=%d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "secret") {
		t.Fatalf("unix CLI config view should remain unrestricted: %s", body)
	}
}

func TestGuardedRawConfigRequiresPassword(t *testing.T) {
	ctrl := &reliabilityFake{yaml: "interfaces: {}\n"}
	mux := http.NewServeMux()
	RegisterReliabilityGuarded(mux, ctrl, func() error {
		return RawConfigPasswordRequired()
	}, "")
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v1/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}
