package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/tether"
)

const (
	basicRealm    = `Basic realm="netshift"`
	tokenQueryKey = "access_token"
	sessionCookie = "netshift_session"
	maxSessions   = 32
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
	TrustUSBTether() bool
}

// AuthOwner is implemented by controllers that fully own authentication,
// including runtime enable/disable. When present, the startup config password
// must not be used as a fallback after auth is turned off.
type AuthOwner interface {
	OwnsAuth() bool
}

type staticAuth struct {
	password       string
	token          string
	trustUSBTether bool
	store          *sessionStore
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[string]time.Time
}

func newStaticAuth(password, token string, trustUSB bool) staticAuth {
	return staticAuth{
		password:       password,
		token:          token,
		trustUSBTether: trustUSB,
		store:          &sessionStore{sessions: map[string]time.Time{}},
	}
}

func (s staticAuth) AuthRequired() bool { return s.password != "" || s.token != "" }
func (s staticAuth) CheckPassword(password string) bool {
	return tokenMatch(password, s.password)
}
func (s staticAuth) CheckBearer(token string) bool {
	return tokenMatch(token, s.token) || tokenMatch(token, s.password)
}
func (s staticAuth) CreateSession() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(buf[:])
	if s.store == nil {
		return "", errString("session store is unavailable")
	}
	s.store.mu.Lock()
	if s.store.sessions == nil {
		s.store.sessions = map[string]time.Time{}
	}
	now := time.Now()
	for sid, exp := range s.store.sessions {
		if now.After(exp) {
			delete(s.store.sessions, sid)
		}
	}
	for len(s.store.sessions) >= maxSessions {
		var oldest string
		var oldestExp time.Time
		for sid, exp := range s.store.sessions {
			if oldest == "" || exp.Before(oldestExp) {
				oldest, oldestExp = sid, exp
			}
		}
		delete(s.store.sessions, oldest)
	}
	s.store.sessions[id] = now.Add(7 * 24 * time.Hour)
	s.store.mu.Unlock()
	return id, nil
}
func (s staticAuth) ValidSession(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || s.store == nil {
		return false
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	exp, ok := s.store.sessions[id]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(s.store.sessions, id)
		return false
	}
	return true
}
func (s staticAuth) DropSession(id string) {
	if s.store == nil {
		return
	}
	s.store.mu.Lock()
	delete(s.store.sessions, strings.TrimSpace(id))
	s.store.mu.Unlock()
}
func (s staticAuth) UpdateAuth(api.AuthUpdateRequest) error {
	return errString("password changes require the live daemon")
}
func (s staticAuth) TrustUSBTether() bool { return s.trustUSBTether }

type combinedAuth struct {
	live LiveAuth
	cfg  staticAuth
}

// useLive reports whether the live controller owns authentication. When it
// does, the startup config password must not be accepted as a fallback.
func (c combinedAuth) useLive() bool {
	return c.live != nil && c.live.AuthRequired()
}
func (c combinedAuth) AuthRequired() bool {
	return c.useLive() || c.cfg.AuthRequired()
}
func (c combinedAuth) CheckPassword(password string) bool {
	if c.useLive() {
		return c.live.CheckPassword(password)
	}
	return c.cfg.CheckPassword(password)
}
func (c combinedAuth) CheckBearer(token string) bool {
	if c.useLive() {
		return c.live.CheckBearer(token)
	}
	return c.cfg.CheckBearer(token)
}
func (c combinedAuth) CreateSession() (string, error) {
	if c.useLive() {
		return c.live.CreateSession()
	}
	return c.cfg.CreateSession()
}
func (c combinedAuth) ValidSession(id string) bool {
	if c.useLive() {
		return c.live.ValidSession(id)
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
func (c combinedAuth) TrustUSBTether() bool {
	if c.live != nil {
		return c.live.TrustUSBTether()
	}
	return c.cfg.TrustUSBTether()
}

func resolveAuth(ctrl api.Controller, cfg config.WebConfig) LiveAuth {
	base := newStaticAuth(strings.TrimSpace(cfg.Password), strings.TrimSpace(cfg.Token), cfg.TrustUSBTether)
	if live, ok := ctrl.(LiveAuth); ok {
		if owner, ok := ctrl.(AuthOwner); ok && owner.OwnsAuth() {
			return live
		}
		return combinedAuth{live: live, cfg: base}
	}
	return base
}

func usbRequestTrusted(r *http.Request, auth LiveAuth) bool {
	if auth == nil || !auth.TrustUSBTether() {
		return false
	}
	return tether.RequestFromUSB(r, tether.CurrentUSBNets())
}

// AuthLive protects API routes using the current password / session state.
func AuthLive(auth LiveAuth, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth == nil || !auth.AuthRequired() {
			next.ServeHTTP(w, r)
			return
		}
		if authorizedLive(r, auth) || usbRequestTrusted(r, auth) {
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
	if _, pass, ok := r.BasicAuth(); ok {
		ip := loginClientIP(r)
		if blocked, _ := loginBlocked(ip); blocked {
			return false
		}
		if auth.CheckPassword(pass) {
			noteLoginSuccess(ip)
			return true
		}
		noteLoginFailure(ip)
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
		SameSite: http.SameSiteStrictMode,
		MaxAge:   7 * 24 * 3600,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}

func handleAuthStatus(w http.ResponseWriter, r *http.Request, auth LiveAuth) {
	required := auth != nil && auth.AuthRequired()
	usbTrusted := usbRequestTrusted(r, auth)
	authenticated := !required || authorizedLive(r, auth) || usbTrusted
	trustUSB := auth != nil && auth.TrustUSBTether()
	writeJSON(w, http.StatusOK, map[string]any{
		"required":         required,
		"authenticated":    authenticated,
		"usb_trusted":      usbTrusted,
		"trust_usb_tether": trustUSB,
	})
}

const (
	loginFailLimit  = 5
	loginFailWindow = time.Minute
)

type loginAttempt struct {
	count int
	reset time.Time
}

var loginLimiter = struct {
	mu sync.Mutex
	by map[string]loginAttempt
}{by: map[string]loginAttempt{}}

func loginClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

func loginBlocked(ip string) (bool, time.Duration) {
	loginLimiter.mu.Lock()
	defer loginLimiter.mu.Unlock()
	now := time.Now()
	got, ok := loginLimiter.by[ip]
	if !ok || now.After(got.reset) {
		return false, 0
	}
	if got.count >= loginFailLimit {
		return true, got.reset.Sub(now)
	}
	return false, 0
}

func noteLoginFailure(ip string) {
	loginLimiter.mu.Lock()
	defer loginLimiter.mu.Unlock()
	now := time.Now()
	got := loginLimiter.by[ip]
	if got.reset.IsZero() || now.After(got.reset) {
		got = loginAttempt{reset: now.Add(loginFailWindow)}
	}
	got.count++
	loginLimiter.by[ip] = got
}

func noteLoginSuccess(ip string) {
	loginLimiter.mu.Lock()
	delete(loginLimiter.by, ip)
	loginLimiter.mu.Unlock()
}

func handleLogin(w http.ResponseWriter, r *http.Request, auth LiveAuth) {
	ip := loginClientIP(r)
	if blocked, retry := loginBlocked(ip); blocked {
		secs := int(retry.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var req api.LoginRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSONDecodeError(w, err)
			return
		}
	}
	password := strings.TrimSpace(req.Password)
	if password == "" {
		if _, pass, ok := r.BasicAuth(); ok {
			password = pass
		}
	}
	if auth != nil && auth.AuthRequired() && !auth.CheckPassword(password) && !auth.CheckBearer(password) {
		noteLoginFailure(ip)
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	noteLoginSuccess(ip)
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
		writeJSONDecodeError(w, err)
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
