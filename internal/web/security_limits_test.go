package web

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MatanBoo/netshift/internal/config"
)

func TestOversizedLoginAndAPIBodiesRejected(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{}))
	defer srv.Close()

	huge := bytes.Repeat([]byte("a"), maxRequestBody+1)
	loginBody := append([]byte(`{"password":"`), huge...)
	loginBody = append(loginBody, []byte(`"}`)...)

	resp, err := http.Post(srv.URL+"/api/v1/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized login status=%d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "too large") {
		t.Fatalf("expected clean oversized error, got %s", body)
	}

	switchBody := append([]byte(`{"target":"`), huge...)
	switchBody = append(switchBody, []byte(`"}`)...)
	resp, err = http.Post(srv.URL+"/api/v1/switch", "application/json", bytes.NewReader(switchBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized switch status=%d body=%s", resp.StatusCode, body)
	}
}

func TestCrossSiteFetchRejectedWithoutOrigin(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{}))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auto", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site POST without Origin status=%d body=%s", resp.StatusCode, body)
	}

	req, err = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auto", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same daemon POST without Origin should still work, status=%d", resp.StatusCode)
	}
}
