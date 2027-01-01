package web

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
)

func TestLoginRateLimitReturns429(t *testing.T) {
	handler := Handler(&fakeCtrl{}, config.WebConfig{Password: "secret"})
	for i := 0; i < loginFailLimit; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/login", bytes.NewReader([]byte(`{"password":"wrong"}`)))
		req.RemoteAddr = "203.0.113.10:4444"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status=%d", i+1, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/login", bytes.NewReader([]byte(`{"password":"wrong"}`)))
	req.RemoteAddr = "203.0.113.10:4444"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated failures, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("429 login response must include Retry-After")
	}
}

func TestSSEShutdownDoesNotWaitForTimeout(t *testing.T) {
	demo := NewDemoController()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ListenAndServe(ctx, demo, config.WebConfig{Enabled: true, Listen: addr}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()

	var resp *http.Response
	for i := 0; i < 40; i++ {
		resp, err = http.Get("http://" + addr + "/api/v1/events")
		if err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer resp.Body.Close()

	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ListenAndServe did not return after cancel")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("SSE shutdown took %v, want under 1s", elapsed)
	}
}
