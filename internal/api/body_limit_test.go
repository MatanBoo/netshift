package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIRejectsOversizedBody(t *testing.T) {
	mux := NewMux(&fakeCtrl{})
	body := append(bytes.Repeat([]byte(" "), 2<<20), []byte(`{"target":"eth0"}`)...)
	req := httptest.NewRequest(http.MethodPost, "/v1/switch", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
