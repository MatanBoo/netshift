package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/tether"
)

func TestTrustUSBTetherDefaultRequiresPassword(t *testing.T) {
	ctrl := NewDemoController()
	if err := ctrl.UpdateAuth(api.AuthUpdateRequest{Action: "enable", Password: "secret-pass"}); err != nil {
		t.Fatal(err)
	}
	handler := Handler(ctrl, config.WebConfig{Password: "secret-pass"})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.RemoteAddr = "192.168.42.129:4444"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("default trust off status=%d", rr.Code)
	}
}

func TestTrustUSBTetherAllowsUSBPeerAndRejectsLANAndProxy(t *testing.T) {
	tether.SetUSBNetsForTest(func() []tether.USBNet {
		return []tether.USBNet{tether.MustParseUSBNet("usb0", "192.168.42.173/24")}
	})
	t.Cleanup(func() { tether.SetUSBNetsForTest(nil) })

	ctrl := NewDemoController()
	if err := ctrl.UpdateAuth(api.AuthUpdateRequest{Action: "enable", Password: "secret-pass"}); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.SetTrustUSBTether(true); err != nil {
		t.Fatal(err)
	}
	handler := Handler(ctrl, config.WebConfig{Password: "secret-pass", TrustUSBTether: true})

	usb := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	usb.RemoteAddr = "192.168.42.129:5555"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, usb)
	if rr.Code != 200 {
		t.Fatalf("USB peer status=%d body=%s", rr.Code, rr.Body.String())
	}

	lan := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	lan.RemoteAddr = "192.168.1.20:5555"
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, lan)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("LAN peer status=%d", rr.Code)
	}

	spoof := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	spoof.RemoteAddr = "10.0.0.8:5555"
	spoof.Header.Set("X-Forwarded-For", "192.168.42.129")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, spoof)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("spoofed X-Forwarded-For status=%d", rr.Code)
	}

	usbProxy := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	usbProxy.RemoteAddr = "192.168.42.129:5555"
	usbProxy.Header.Set("X-Forwarded-For", "203.0.113.9")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, usbProxy)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("USB peer with proxy header status=%d", rr.Code)
	}

	authReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth-status", nil)
	authReq.RemoteAddr = "192.168.42.129:5555"
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, authReq)
	if rr.Code != 200 {
		t.Fatalf("auth-status=%d", rr.Code)
	}
	var auth map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &auth); err != nil {
		t.Fatal(err)
	}
	if auth["usb_trusted"] != true || auth["authenticated"] != true || auth["trust_usb_tether"] != true {
		t.Fatalf("auth-status=%v", auth)
	}

	health := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, health)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"service":"netshift"`) {
		t.Fatalf("health=%d %s", rr.Code, rr.Body.String())
	}
}

func TestTrustUSBToggleBroadcastsOverSSE(t *testing.T) {
	ctrl := NewDemoController()
	srv := httptest.NewServer(Handler(ctrl, config.WebConfig{}))
	defer srv.Close()

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("sse status=%d", resp.StatusCode)
	}

	done := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		var data string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && strings.Contains(data, `"trust_usb_tether":true`) {
				done <- data
				return
			}
		}
	}()

	time.Sleep(50 * time.Millisecond)
	post, err := http.Post(srv.URL+"/api/v1/trust-usb", "application/json", bytes.NewReader([]byte(`{"enabled":true}`)))
	if err != nil {
		t.Fatal(err)
	}
	post.Body.Close()
	if post.StatusCode != 200 {
		t.Fatalf("trust-usb post=%d", post.StatusCode)
	}
	if !ctrl.TrustUSBTether() {
		t.Fatal("demo controller did not enable USB trust")
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("SSE snapshot did not include trust_usb_tether=true")
	}
}
