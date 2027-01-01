package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/notify"
)

const (
	sseInterval    = 2 * time.Second
	sseHeartbeat   = 15 * time.Second
	maxRequestBody = 1 << 20 // 1 MiB
)

// Snapshot is the live payload pushed over SSE and used by the dashboard.
type Snapshot struct {
	Status  api.Status `json:"status"`
	History any        `json:"history"`
}

// NotificationController is implemented by the daemon and demo UI so the
// dashboard can read, update, and test outbound alerts.
type NotificationController interface {
	Notifications() notify.View
	UpdateNotifications(notify.Update) (notify.View, error)
	TestNotifications(context.Context, string) notify.TestResponse
}

// Handler serves the embedded PWA and the authenticated JSON/SSE API.
func Handler(ctrl api.Controller, cfg config.WebConfig) http.Handler {
	mux := http.NewServeMux()
	apiMux := http.NewServeMux()
	auth := resolveAuth(ctrl, cfg)
	bus := newLiveBus()
	registerAPI(apiMux, ctrl, auth, bus)

	mux.HandleFunc("/api/v1/login", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleLogin(w, r, auth)
	}))
	mux.HandleFunc("/api/v1/auth-status", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		handleAuthStatus(w, r, auth)
	}))
	mux.HandleFunc("/api/v1/health", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "netshift"})
	}))
	mux.HandleFunc("/api/v1/logout", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleLogout(w, r, auth)
	}))
	mux.HandleFunc("/api/v1/ui", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		st := api.LanguageStatus(ctrl)
		if st.Language == "" {
			st.Language = config.NormalizeWebLanguage(cfg.Language)
		}
		writeJSON(w, http.StatusOK, st)
	}))

	protected := notifyMutations(bus, AuthLive(auth, apiMux))
	mux.Handle("/api/", protected)
	mux.Handle("/v1/", protected)
	mux.Handle("/healthz", apiMux)
	mux.Handle("/metrics", AuthLive(auth, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		w2, ok := ctrl.(api.Wave2Controller)
		if !ok || !w2.PrometheusEnabled() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(w2.PrometheusText()))
	})))

	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(static))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		serveStatic(w, r, static, fileServer)
	})
	return securityHeaders(sameOriginOnly(limitRequestBody(mux)))
}

// limitRequestBody caps POST/PUT/PATCH bodies so unauthenticated login and
// other API writes cannot force the daemon to buffer unbounded payloads.
func limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if r.ContentLength > maxRequestBody {
				writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sameOriginOnly rejects state-changing requests sent by another web origin.
// Non-browser clients send no Origin header and are allowed.
func sameOriginOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			site := r.Header.Get("Sec-Fetch-Site")
			origin := r.Header.Get("Origin")
			if strings.EqualFold(site, "cross-site") {
				writeError(w, http.StatusForbidden, "cross-origin request blocked")
				return
			}
			if site != "same-origin" && site != "none" && origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					writeError(w, http.StatusForbidden, "cross-origin request blocked")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func registerAPI(mux *http.ServeMux, ctrl api.Controller, auth LiveAuth, bus *liveBus) {
	mux.HandleFunc("/api/v1/status", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, ctrl.Status())
	}))
	mux.HandleFunc("/v1/status", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, ctrl.Status())
	}))
	mux.HandleFunc("/api/v1/switch", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleSwitch(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/switch", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleSwitch(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/auto", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleAuto(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/auto", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleAuto(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/auto-dhcp", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleAutoDHCP(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/auto-dhcp", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleAutoDHCP(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/eco-standby", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleEcoStandby(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/eco-standby", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleEcoStandby(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/history", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		handleHistory(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/history", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		handleHistory(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/events", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		handleEvents(w, r, ctrl, bus)
	}))
	mux.HandleFunc("/api/v1/usage/reset", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		if err := ctrl.ResetUsage(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	}))
	mux.HandleFunc("/v1/usage/reset", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		if err := ctrl.ResetUsage(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	}))
	mux.HandleFunc("/api/v1/metrics", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		handleMetrics(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/metrics", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		handleMetrics(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/failover/test", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleFailoverTest(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/failover/test", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleFailoverTest(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/data-cap", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleDataCap(w, r, ctrl)
	}))
	mux.HandleFunc("/v1/data-cap", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		handleDataCap(w, r, ctrl)
	}))
	mux.HandleFunc("/api/v1/thresholds", func(w http.ResponseWriter, r *http.Request) {
		handleThresholds(w, r, ctrl)
	})
	mux.HandleFunc("/v1/thresholds", func(w http.ResponseWriter, r *http.Request) {
		handleThresholds(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/profile", func(w http.ResponseWriter, r *http.Request) {
		handleProfile(w, r, ctrl)
	})
	mux.HandleFunc("/v1/profile", func(w http.ResponseWriter, r *http.Request) {
		handleProfile(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/network-manager", func(w http.ResponseWriter, r *http.Request) {
		handleNetworkManager(w, r, ctrl)
	})
	mux.HandleFunc("/v1/network-manager", func(w http.ResponseWriter, r *http.Request) {
		handleNetworkManager(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/netmgr", func(w http.ResponseWriter, r *http.Request) {
		handleNetworkManager(w, r, ctrl)
	})
	mux.HandleFunc("/v1/netmgr", func(w http.ResponseWriter, r *http.Request) {
		handleNetworkManager(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/balance", func(w http.ResponseWriter, r *http.Request) {
		handleLoadBalance(w, r, ctrl)
	})
	mux.HandleFunc("/v1/balance", func(w http.ResponseWriter, r *http.Request) {
		handleLoadBalance(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/vpn", func(w http.ResponseWriter, r *http.Request) {
		handleVPNAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/vpn", func(w http.ResponseWriter, r *http.Request) {
		handleVPNAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/dns", func(w http.ResponseWriter, r *http.Request) {
		handleDNSAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/dns", func(w http.ResponseWriter, r *http.Request) {
		handleDNSAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/conntrack", func(w http.ResponseWriter, r *http.Request) {
		handleConntrackAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/conntrack", func(w http.ResponseWriter, r *http.Request) {
		handleConntrackAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/ipv6", func(w http.ResponseWriter, r *http.Request) {
		handleIPv6API(w, r, ctrl)
	})
	mux.HandleFunc("/v1/ipv6", func(w http.ResponseWriter, r *http.Request) {
		handleIPv6API(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/rpfilter", func(w http.ResponseWriter, r *http.Request) {
		handleRPFilterAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/rpfilter", func(w http.ResponseWriter, r *http.Request) {
		handleRPFilterAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/recovery", func(w http.ResponseWriter, r *http.Request) {
		handleRecoveryAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/recovery", func(w http.ResponseWriter, r *http.Request) {
		handleRecoveryAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/doctor", func(w http.ResponseWriter, r *http.Request) {
		handleDoctorAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/doctor", func(w http.ResponseWriter, r *http.Request) {
		handleDoctorAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/web-lang", func(w http.ResponseWriter, r *http.Request) {
		handleWebLanguageAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/web-lang", func(w http.ResponseWriter, r *http.Request) {
		handleWebLanguageAPI(w, r, ctrl)
	})
	mux.HandleFunc("/api/v1/trust-usb", func(w http.ResponseWriter, r *http.Request) {
		handleTrustUSBAPI(w, r, ctrl)
	})
	mux.HandleFunc("/v1/trust-usb", func(w http.ResponseWriter, r *http.Request) {
		handleTrustUSBAPI(w, r, ctrl)
	})
	if live, ok := ctrl.(LiveAuth); ok {
		mux.HandleFunc("/api/v1/auth", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			handleAuthUpdate(w, r, live)
		}))
	}
	if nctrl, ok := ctrl.(NotificationController); ok {
		mux.HandleFunc("/api/v1/notifications", func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet:
				writeJSON(w, http.StatusOK, nctrl.Notifications())
			case http.MethodPost:
				handleNotificationsUpdate(w, r, nctrl)
			default:
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			}
		})
		mux.HandleFunc("/api/v1/notifications/test", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
			handleNotificationsTest(w, r, nctrl)
		}))
	}
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "netshift"})
	})
	registerWave2API(mux, ctrl)
	api.RegisterReliabilityGuarded(mux, ctrl, func() error {
		if auth != nil && auth.AuthRequired() {
			return nil
		}
		return api.RawConfigPasswordRequired()
	}, "/api", "")
}

func registerWave2API(mux *http.ServeMux, ctrl api.Controller) {
	w2, ok := ctrl.(api.Wave2Controller)
	if !ok {
		return
	}
	handle := func(path string, fn http.HandlerFunc) {
		mux.HandleFunc("/api"+path, fn)
		mux.HandleFunc(path, fn)
	}
	handle("/v1/interfaces", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, w2.Interfaces())
	}))
	handle("/v1/interfaces/reorder", method(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var req api.ReorderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if err := w2.ReorderInterfaces(req.Interfaces); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, w2.Interfaces())
	}))
	handle("/v1/hooks", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, w2.Hooks())
		case http.MethodPost:
			var req api.HooksRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSONDecodeError(w, err)
				return
			}
			if strings.TrimSpace(req.Test) != "" {
				res, err := w2.TestHook(req.Test)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				writeJSON(w, http.StatusOK, res)
				return
			}
			if err := w2.UpdateHooks(req); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, w2.Hooks())
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
	handle("/v1/speedtest", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, w2.SpeedtestResults())
		case http.MethodPost:
			var req api.SpeedtestRequest
			if r.Body != nil {
				_ = json.NewDecoder(r.Body).Decode(&req)
			}
			res, err := w2.StartSpeedtest(req.Interface)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, res)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
	handle("/v1/integrations", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, w2.Integrations())
	}))
	handle("/v1/integrations/homeassistant", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, w2.HomeAssistant())
	}))
}

func handleSwitch(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	var req api.SwitchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.Target) == "" {
		writeError(w, http.StatusBadRequest, "target is required")
		return
	}
	if err := ctrl.Switch(req.Target); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Status())
}

func handleAuto(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	if err := ctrl.Auto(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Status())
}

func handleNotificationsUpdate(w http.ResponseWriter, r *http.Request, ctrl NotificationController) {
	var upd notify.Update
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeJSONDecodeError(w, err)
		return
	}
	view, err := ctrl.UpdateNotifications(upd)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func handleNotificationsTest(w http.ResponseWriter, r *http.Request, ctrl NotificationController) {
	var req struct {
		Channel string `json:"channel"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	writeJSON(w, http.StatusOK, ctrl.TestNotifications(r.Context(), req.Channel))
}

func handleEcoStandby(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	var req api.EcoStandbyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err)
		return
	}
	if !req.HasUpdate() {
		writeError(w, http.StatusBadRequest, "enabled, interfaces, or interval_seconds is required")
		return
	}
	if err := ctrl.UpdateEcoStandby(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Status())
}

func handleAutoDHCP(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	var req api.AutoDHCPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err)
		return
	}
	if req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	if err := ctrl.SetAutoDHCP(*req.Enabled); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Status())
}

func handleMetrics(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	got, err := ctrl.Metrics(r.URL.Query().Get("range"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func handleFailoverTest(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	var req api.FailoverTestRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	dur := time.Duration(req.DurationSeconds) * time.Second
	if err := ctrl.TestFailover(dur); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Status())
}

func handleDataCap(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	var req api.DataCapRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err)
		return
	}
	if !req.HasUpdate() {
		writeError(w, http.StatusBadRequest, "enabled, limit_value, limit_unit, interfaces, action, or override is required")
		return
	}
	if err := ctrl.UpdateDataCap(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Status())
}

func handleThresholds(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Status().Thresholds)
	case http.MethodPost:
		var req api.ThresholdsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if !req.HasUpdate() {
			writeError(w, http.StatusBadRequest, "at least one threshold field is required")
			return
		}
		if err := ctrl.UpdateThresholds(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleProfile(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Status().Profile)
	case http.MethodPost:
		var req api.ProfileRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if err := ctrl.SetProfile(req.Profile); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleTrustUSBAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	c, ok := ctrl.(api.TrustUSBController)
	if !ok {
		writeError(w, http.StatusNotFound, "USB trust is unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, api.TrustUSBState(ctrl))
	case http.MethodPost:
		var req api.TrustUSBRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if req.Enabled == nil {
			writeError(w, http.StatusBadRequest, "enabled is required")
			return
		}
		if err := c.SetTrustUSBTether(*req.Enabled); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, api.TrustUSBState(ctrl))
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleWebLanguageAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	c, ok := ctrl.(api.WebLanguageController)
	if !ok {
		writeError(w, http.StatusNotFound, "web language is unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, api.LanguageStatus(ctrl))
	case http.MethodPost:
		var req api.WebLanguageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if err := c.SetWebLanguage(req.Language); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, api.LanguageStatus(ctrl))
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleLoadBalance(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Status().LoadBalance)
	case http.MethodPost:
		var req api.LoadBalanceRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if !req.HasUpdate() {
			writeError(w, http.StatusBadRequest, "mode, allow_metered, overflow_mbps, overflow_latency_ms, cooldown_sec, or weights is required")
			return
		}
		if err := ctrl.UpdateLoadBalance(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleDNSAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.DNS())
	case http.MethodPost:
		var req api.DNSRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		action := strings.ToLower(strings.TrimSpace(req.Action))
		if mode == "" && action == "" {
			writeError(w, http.StatusBadRequest, "mode or action is required")
			return
		}
		if mode != "" {
			switch mode {
			case "auto", "off":
			default:
				writeError(w, http.StatusBadRequest, "dns.mode must be auto or off")
				return
			}
			req.Mode = mode
		}
		if action != "" && action != "flush" {
			writeError(w, http.StatusBadRequest, "dns.action must be flush")
			return
		}
		req.Action = action
		if err := ctrl.UpdateDNS(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.DNS())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleConntrackAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Conntrack())
	case http.MethodPost:
		var req api.ConntrackRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		action := strings.ToLower(strings.TrimSpace(req.Action))
		if mode == "" && action == "" {
			writeError(w, http.StatusBadRequest, "mode or action is required")
			return
		}
		if mode != "" {
			switch mode {
			case "auto", "off":
			default:
				writeError(w, http.StatusBadRequest, "conntrack.mode must be auto or off")
				return
			}
			req.Mode = mode
		}
		if action != "" && action != "flush" {
			writeError(w, http.StatusBadRequest, "conntrack.action must be flush")
			return
		}
		req.Action = action
		if err := ctrl.UpdateConntrack(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Conntrack())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleDoctorAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Doctor())
}

func handleRPFilterAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.RPFilter())
	case http.MethodPost:
		var req api.RPFilterRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode == "" {
			writeError(w, http.StatusBadRequest, "mode is required")
			return
		}
		switch mode {
		case "auto", "off":
		default:
			writeError(w, http.StatusBadRequest, "rp_filter.mode must be auto or off")
			return
		}
		req.Mode = mode
		if err := ctrl.UpdateRPFilter(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.RPFilter())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleRecoveryAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Recovery())
	case http.MethodPost:
		var req api.RecoveryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		if !req.HasUpdate() {
			writeError(w, http.StatusBadRequest, "enabled, after, cooldown, scope, max_attempts, hook_command, or trigger is required")
			return
		}
		if err := ctrl.UpdateRecovery(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Recovery())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleIPv6API(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.IPv6())
	case http.MethodPost:
		var req api.IPv6Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode == "" {
			writeError(w, http.StatusBadRequest, "mode is required")
			return
		}
		switch mode {
		case "auto", "off":
		default:
			writeError(w, http.StatusBadRequest, "ipv6.mode must be auto or off")
			return
		}
		req.Mode = mode
		if err := ctrl.UpdateIPv6(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.IPv6())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleVPNAPI(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		if getter, ok := ctrl.(interface{ VPN() api.VPNStatus }); ok {
			writeJSON(w, http.StatusOK, getter.VPN())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status().VPN)
	case http.MethodPost:
		var req api.VPNRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode == "" {
			writeError(w, http.StatusBadRequest, "mode is required")
			return
		}
		switch mode {
		case "auto", "protect", "off":
		default:
			writeError(w, http.StatusBadRequest, "vpn.mode must be auto, protect, or off")
			return
		}
		if err := ctrl.SetVPNMode(mode); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleNetworkManager(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	switch r.Method {
	case http.MethodGet:
		if refresher, ok := ctrl.(interface {
			RefreshNetworkManager() api.NetworkManagerStatus
		}); ok {
			writeJSON(w, http.StatusOK, refresher.RefreshNetworkManager())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status().NetworkManager)
	case http.MethodPost:
		var req api.NetworkManagerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode == "" {
			writeError(w, http.StatusBadRequest, "mode is required")
			return
		}
		switch mode {
		case "auto", "enabled", "disabled":
		default:
			writeError(w, http.StatusBadRequest, "network_manager must be auto, enabled, or disabled")
			return
		}
		if err := ctrl.SetNetworkManagerMode(mode); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleHistory(w http.ResponseWriter, r *http.Request, ctrl api.Controller) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = n
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": ctrl.History(limit)})
}

func handleEvents(w http.ResponseWriter, r *http.Request, ctrl api.Controller, bus *liveBus) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	send := func() bool {
		payload, err := json.Marshal(currentSnapshot(ctrl))
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", payload); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send() {
		return
	}

	tick := time.NewTicker(sseInterval)
	defer tick.Stop()
	beat := time.NewTicker(sseHeartbeat)
	defer beat.Stop()
	seen, _ := bus.snapshot()
	for {
		gen, wait := bus.snapshot()
		if gen != seen {
			seen = gen
			if !send() {
				return
			}
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-wait:
			seen, _ = bus.snapshot()
			if !send() {
				return
			}
		case <-tick.C:
			if !send() {
				return
			}
		case <-beat.C:
			if _, err := fmt.Fprintf(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func currentSnapshot(ctrl api.Controller) Snapshot {
	return Snapshot{Status: ctrl.Status(), History: ctrl.History(20)}
}

func serveStatic(w http.ResponseWriter, r *http.Request, static fs.FS, files http.Handler) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	upath := path.Clean("/" + r.URL.Path)
	if upath == "/" {
		upath = "/index.html"
	}
	name := strings.TrimPrefix(upath, "/")
	if name == "sw.js" {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Service-Worker-Allowed", "/")
	} else if strings.HasPrefix(name, "icons/") || strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".svg") {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if _, err := fs.Stat(static, name); err != nil {
		http.NotFound(w, r)
		return
	}
	files.ServeHTTP(w, r)
}

func ListenAndServe(ctx context.Context, ctrl api.Controller, cfg config.WebConfig, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen web %s: %w", cfg.Listen, err)
	}
	srv := &http.Server{
		Handler:           Handler(ctrl, cfg),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	log.Info("web UI listening", "addr", ln.Addr().String(), "auth", cfg.AuthRequired())
	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if err == http.ErrServerClosed {
			err = nil
		}
		errCh <- err
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		return err
	}
}

func method(want string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != want {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		next(w, r)
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, api.ErrorResponse{Error: msg})
}

func writeJSONDecodeError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid JSON body")
}
