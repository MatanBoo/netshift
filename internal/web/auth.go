package web

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
)

const (
	basicRealm    = `Basic realm="netshift"`
	tokenQueryKey = "access_token"
	sessionCookie = "netshift_session"
)

// LiveAuth is implemented by controllers that can change password protection
// at runtime and issue HttpOnly session cookies.
type LiveAuth interface {
	AuthRequired() bool
	CheckPassword(password string) bool
	CheckBearer(token string) bool
	CreateSession() (string, error)
	ValidSession(id string) bool
	DropSession(id string)
	UpdateAuth(api.AuthUpdateRequest) error
}

type staticAuth struct {
	password string
	token    string
}

func (s staticAuth) AuthRequired() bool { return s.password != "" || s.token != "" }
func (s staticAuth) CheckPassword(password string) bool {
	return tokenMatch(password, s.password)
}
func (s staticAuth) CheckBearer(token string) bool {
	return tokenMatch(token, s.token) || tokenMatch(token, s.password)
}
func (s staticAuth) CreateSession() (string, error) {
	if s.password != "" {
		return s.password, nil
	}
	return s.token, nil
}
func (s staticAuth) ValidSession(id string) bool {
	return tokenMatch(id, s.password) || tokenMatch(id, s.token)
}
func (s staticAuth) DropSession(string) {}
func (s staticAuth) UpdateAuth(api.AuthUpdateRequest) error {
	return errString("password changes require the live daemon")
}

type combinedAuth struct {
	live LiveAuth
	cfg  staticAuth
}

func (c combinedAuth) AuthRequired() bool {
	if c.cfg.AuthRequired() {
		return true
	}
	return c.live != nil && c.live.AuthRequired()
}
func (c combinedAuth) CheckPassword(password string) bool {
	if c.live != nil && c.live.CheckPassword(password) {
		return true
	}
	return c.cfg.CheckPassword(password)
}
func (c combinedAuth) CheckBearer(token string) bool {
	if c.live != nil && c.live.CheckBearer(token) {
		return true
	}
	return c.cfg.CheckBearer(token)
}
func (c combinedAuth) CreateSession() (string, error) {
	if c.live != nil && c.live.AuthRequired() {
		return c.live.CreateSession()
	}
	return c.cfg.CreateSession()
}
func (c combinedAuth) ValidSession(id string) bool {
	if c.live != nil && c.live.ValidSession(id) {
		return true
	}
	return c.cfg.ValidSession(id)
}
func (c combinedAuth) DropSession(id string) {
	if c.live != nil {
		c.live.DropSession(id)
	}
	c.cfg.DropSession(id)
}
func (c combinedAuth) UpdateAuth(req api.AuthUpdateRequest) error {
	if c.live != nil {
		return c.live.UpdateAuth(req)
	}
	return c.cfg.UpdateAuth(req)
}

func resolveAuth(ctrl api.Controller, cfg config.WebConfig) LiveAuth {
	base := staticAuth{password: strings.TrimSpace(cfg.Password), token: strings.TrimSpace(cfg.Token)}
	if live, ok := ctrl.(LiveAuth); ok {
		return combinedAuth{live: live, cfg: base}
	}
	return base
}

// Auth wraps an API handler with optional password / bearer-token checks.
// Static UI assets stay public so the login form can load; live data does not.
func Auth(cfg config.WebConfig, next http.Handler) http.Handler {
	return AuthLive(staticAuth{password: strings.TrimSpace(cfg.Password), token: strings.TrimSpace(cfg.Token)}, next)
}

// AuthLive protects API routes using the current password / session state.
func AuthLive(auth LiveAuth, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth == nil || !auth.AuthRequired() {
			next.ServeHTTP(w, r)
			return
		}
		if authorizedLive(r, auth) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", basicRealm)
		writeAuthError(w)
	})
}

func authorizedLive(r *http.Request, auth LiveAuth) bool {
	if secret := bearerToken(r); secret != "" && auth.CheckBearer(secret) {
		return true
	}
	if _, pass, ok := r.BasicAuth(); ok && auth.CheckPassword(pass) {
		return true
	}
	if c, err := r.Cookie(sessionCookie); err == nil && (auth.ValidSession(c.Value) || auth.CheckBearer(c.Value) || auth.CheckPassword(c.Value)) {
		return true
	}
	if q := strings.TrimSpace(r.URL.Query().Get(tokenQueryKey)); q != "" && auth.CheckBearer(q) {
		return true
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

func setSessionCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 24 * 3600,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func handleAuthStatus(w http.ResponseWriter, r *http.Request, auth LiveAuth) {
	required := auth != nil && auth.AuthRequired()
	authenticated := !required || authorizedLive(r, auth)
	writeJSON(w, http.StatusOK, map[string]any{
		"required":      required,
		"authenticated": authenticated,
	})
}

func handleLogin(w http.ResponseWriter, r *http.Request, auth LiveAuth) {
	var req api.LoginRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	password := strings.TrimSpace(req.Password)
	if password == "" {
		if _, pass, ok := r.BasicAuth(); ok {
			password = pass
		}
	}
	if auth != nil && auth.AuthRequired() && !auth.CheckPassword(password) && !auth.CheckBearer(password) {
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	if auth != nil && auth.AuthRequired() {
		session, err := auth.CreateSession()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not create session")
			return
		}
		setSessionCookie(w, session)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleLogout(w http.ResponseWriter, r *http.Request, auth LiveAuth) {
	if c, err := r.Cookie(sessionCookie); err == nil && auth != nil {
		auth.DropSession(c.Value)
	}
	clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleAuthUpdate(w http.ResponseWriter, r *http.Request, auth LiveAuth) {
	var req api.AuthUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if auth == nil {
		writeError(w, http.StatusBadRequest, "password protection is unavailable")
		return
	}
	if err := auth.UpdateAuth(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.EqualFold(req.Action, "enable") || strings.EqualFold(req.Action, "change") {
		if session, err := auth.CreateSession(); err == nil {
			setSessionCookie(w, session)
		}
	}
	if strings.EqualFold(req.Action, "disable") {
		clearSessionCookie(w)
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": auth.AuthRequired()})
}
