package daemon

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/web"
)

func TestDisableAuthAtRuntimeIgnoresStartupConfigPassword(t *testing.T) {
	d, _, _, _ := wave1Daemon(t)
	d.mu.Lock()
	d.cfg.Web.Password = "startup-secret"
	cfg := d.cfg.Web
	d.mu.Unlock()

	srv := httptest.NewServer(web.Handler(d, cfg))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("startup password should protect status, got %d", resp.StatusCode)
	}

	if err := d.DisableAuth(); err != nil {
		t.Fatal(err)
	}
	if d.AuthRequired() {
		t.Fatal("DisableAuth should turn password protection off")
	}

	resp, err = http.Get(srv.URL + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("after runtime disable, status=%d body=%s", resp.StatusCode, body)
	}
}

func TestUpdateAuthDisableAtRuntimeIgnoresStartupConfigPassword(t *testing.T) {
	d, _, _, _ := wave1Daemon(t)
	d.mu.Lock()
	d.cfg.Web.Password = "startup-secret"
	cfg := d.cfg.Web
	d.mu.Unlock()

	srv := httptest.NewServer(web.Handler(d, cfg))
	defer srv.Close()

	if err := d.UpdateAuth(api.AuthUpdateRequest{Action: "disable", CurrentPassword: "startup-secret"}); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Get(srv.URL + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("after UpdateAuth disable, status=%d body=%s", resp.StatusCode, body)
	}
}

func TestUpdateAuthTrimsPasswordWhitespace(t *testing.T) {
	d, _, _, _ := wave1Daemon(t)
	if err := d.UpdateAuth(api.AuthUpdateRequest{Action: "enable", Password: "  correct-horse  "}); err != nil {
		t.Fatal(err)
	}
	if !d.CheckPassword("correct-horse") {
		t.Fatal("trimmed password should authenticate")
	}
	if !d.CheckPassword("  correct-horse  ") {
		t.Fatal("login still trims, so padded input should also match the trimmed hash")
	}

	if err := d.UpdateAuth(api.AuthUpdateRequest{
		Action:          "change",
		CurrentPassword: "  correct-horse  ",
		Password:        "  next-secret  ",
	}); err != nil {
		t.Fatal(err)
	}
	if !d.CheckPassword("next-secret") {
		t.Fatal("changed password should be stored trimmed")
	}
	if d.CheckPassword("correct-horse") {
		t.Fatal("previous password should no longer work")
	}
}
