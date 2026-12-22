package web

import (
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

const (
	basicRealm    = `Basic realm="netshift"`
	tokenQueryKey = "access_token"
	sessionCookie = "netshift_session"
)

// Auth wraps an API handler with optional password / bearer-token checks.
// Static UI assets stay public so the login form can load; live data does not.
func Auth(cfg config.WebConfig, next http.Handler) http.Handler {
	if !cfg.AuthRequired() {
		return next
	}
	password := strings.TrimSpace(cfg.Password)
	token := strings.TrimSpace(cfg.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authorized(r, password, token) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", basicRealm)
		writeAuthError(w)
	})
}

func authorized(r *http.Request, password, token string) bool {
	if secret := bearerToken(r); secret != "" {
		if tokenMatch(secret, token) || tokenMatch(secret, password) {
			return true
		}
	}
	if password != "" {
		if _, pass, ok := r.BasicAuth(); ok && tokenMatch(pass, password) {
			return true
		}
		if c, err := r.Cookie(sessionCookie); err == nil && tokenMatch(c.Value, password) {
			return true
		}
	}
	if token != "" {
		if c, err := r.Cookie(sessionCookie); err == nil && tokenMatch(c.Value, token) {
			return true
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get(tokenQueryKey)); q != "" {
		if tokenMatch(q, token) || tokenMatch(q, password) {
			return true
		}
	}
	return false
}

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if h == "" {
		return ""
	}
	const prefix = "Bearer "
	if len(h) > len(prefix) && strings.EqualFold(h[:len(prefix)], prefix) {
		return strings.TrimSpace(h[len(prefix):])
	}
	// Allow "Authorization: <token>" as a simple LAN convenience.
	if !strings.Contains(h, " ") {
		if _, err := base64.StdEncoding.DecodeString(h); err != nil {
			return h
		}
	}
	return ""
}

func tokenMatch(got, want string) bool {
	if want == "" || got == "" {
		return false
	}
	if len(got) != len(want) {
		// Compare against a dummy of equal length to keep timing flatter,
		// then fail because lengths already differ.
		subtle.ConstantTimeCompare([]byte(got), []byte(got))
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func writeAuthError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"authentication required"}` + "\n"))
}
