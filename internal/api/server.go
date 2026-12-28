package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
	"github.com/MatanBoo/netshift/internal/notify"
)

// NotificationController is implemented by the daemon so the Unix-socket API
// can read, mute, and test outbound alerts without the Web UI.
type NotificationController interface {
	Notifications() notify.View
	UpdateNotifications(notify.Update) (notify.View, error)
	TestNotifications(context.Context, string) notify.TestResponse
}

// LocalAuthController lets the privileged Unix-socket CLI set or recover the
// Web UI password without the current secret.
type LocalAuthController interface {
	AuthRequired() bool
	SetAuthPassword(password string) error
	DisableAuth() error
}

type Server struct {
	ctrl       Controller
	httpServer *http.Server
	tcpServer  *http.Server
	unixLn     net.Listener
	tcpLn      net.Listener
}

func NewMux(ctrl Controller) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	})
	mux.HandleFunc("/v1/switch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req SwitchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/auto", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if err := ctrl.Auto(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	})
	mux.HandleFunc("/v1/auto-dhcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req AutoDHCPRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/eco-standby", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req EcoStandbyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/usage/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if err := ctrl.ResetUsage(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	})
	mux.HandleFunc("/v1/metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		got, err := ctrl.Metrics(r.URL.Query().Get("range"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, got)
	})
	mux.HandleFunc("/v1/failover/test", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req FailoverTestRequest
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		if err := ctrl.TestFailover(time.Duration(req.DurationSeconds) * time.Second); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status())
	})
	mux.HandleFunc("/v1/data-cap", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req DataCapRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/thresholds", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, ctrl.Status().Thresholds)
		case http.MethodPost:
			var req ThresholdsRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/profile", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, ctrl.Status().Profile)
		case http.MethodPost:
			var req ProfileRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/balance", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, ctrl.Status().LoadBalance)
		case http.MethodPost:
			var req LoadBalanceRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	})
	mux.HandleFunc("/v1/network-manager", func(w http.ResponseWriter, r *http.Request) {
		handleNetworkManager(w, r, ctrl)
	})
	mux.HandleFunc("/v1/netmgr", func(w http.ResponseWriter, r *http.Request) {
		handleNetworkManager(w, r, ctrl)
	})
	mux.HandleFunc("/v1/vpn", func(w http.ResponseWriter, r *http.Request) {
		handleVPN(w, r, ctrl)
	})
	mux.HandleFunc("/v1/dns", func(w http.ResponseWriter, r *http.Request) {
		handleDNS(w, r, ctrl)
	})
	mux.HandleFunc("/v1/conntrack", func(w http.ResponseWriter, r *http.Request) {
		handleConntrack(w, r, ctrl)
	})
	mux.HandleFunc("/v1/ipv6", func(w http.ResponseWriter, r *http.Request) {
		handleIPv6(w, r, ctrl)
	})
	mux.HandleFunc("/v1/rpfilter", func(w http.ResponseWriter, r *http.Request) {
		handleRPFilter(w, r, ctrl)
	})
	mux.HandleFunc("/v1/recovery", func(w http.ResponseWriter, r *http.Request) {
		handleRecovery(w, r, ctrl)
	})
	mux.HandleFunc("/v1/doctor", func(w http.ResponseWriter, r *http.Request) {
		handleDoctor(w, r, ctrl)
	})
	mux.HandleFunc("/v1/web-lang", func(w http.ResponseWriter, r *http.Request) {
		handleWebLanguage(w, r, ctrl)
	})
	mux.HandleFunc("/v1/trust-usb", func(w http.ResponseWriter, r *http.Request) {
		handleTrustUSB(w, r, ctrl)
	})
	mux.HandleFunc("/v1/notifications", func(w http.ResponseWriter, r *http.Request) {
		nctrl, ok := ctrl.(NotificationController)
		if !ok {
			writeError(w, http.StatusNotFound, "notifications are unavailable")
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, nctrl.Notifications())
		case http.MethodPost:
			var upd notify.Update
			if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			view, err := nctrl.UpdateNotifications(upd)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, view)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
	mux.HandleFunc("/v1/notifications/test", func(w http.ResponseWriter, r *http.Request) {
		nctrl, ok := ctrl.(NotificationController)
		if !ok {
			writeError(w, http.StatusNotFound, "notifications are unavailable")
			return
		}
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Channel string `json:"channel"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		writeJSON(w, http.StatusOK, nctrl.TestNotifications(r.Context(), req.Channel))
	})
	mux.HandleFunc("/v1/auth", func(w http.ResponseWriter, r *http.Request) {
		actrl, ok := ctrl.(LocalAuthController)
		if !ok {
			writeError(w, http.StatusNotFound, "password protection is unavailable")
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, AuthStatus{Enabled: actrl.AuthRequired()})
		case http.MethodPost:
			var req AuthUpdateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			switch strings.ToLower(strings.TrimSpace(req.Action)) {
			case "set", "enable", "change":
				if err := actrl.SetAuthPassword(req.Password); err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
			case "disable":
				if err := actrl.DisableAuth(); err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
			default:
				writeError(w, http.StatusBadRequest, "action must be set or disable")
				return
			}
			writeJSON(w, http.StatusOK, AuthStatus{Enabled: actrl.AuthRequired()})
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
	mux.HandleFunc("/v1/history", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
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
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	registerWave2(mux, ctrl, "/v1")
	RegisterReliability(mux, ctrl, "")
	return mux
}

func registerWave2(mux *http.ServeMux, ctrl Controller, prefix string) {
	w2, ok := ctrl.(Wave2Controller)
	if !ok {
		return
	}
	mux.HandleFunc(prefix+"/interfaces", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, w2.Interfaces())
	})
	mux.HandleFunc(prefix+"/interfaces/reorder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req ReorderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		if err := w2.ReorderInterfaces(req.Interfaces); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, w2.Interfaces())
	})
	mux.HandleFunc(prefix+"/hooks", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, w2.Hooks())
		case http.MethodPost:
			var req HooksRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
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
	mux.HandleFunc(prefix+"/speedtest", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, w2.SpeedtestResults())
		case http.MethodPost:
			var req SpeedtestRequest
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
	mux.HandleFunc(prefix+"/integrations", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, w2.Integrations())
	})
	mux.HandleFunc(prefix+"/integrations/homeassistant", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, w2.HomeAssistant())
	})
	mux.HandleFunc(prefix+"/prometheus", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !w2.PrometheusEnabled() {
			writeError(w, http.StatusNotFound, "prometheus metrics are disabled")
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(w2.PrometheusText()))
	})
}

func ListenAndServe(ctx context.Context, ctrl Controller, socket, tcpListen string) error {
	srv := &Server{ctrl: ctrl}
	handler := NewMux(ctrl)
	srv.httpServer = &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	if socket != "" {
		if err := os.MkdirAll(filepath.Dir(socket), 0o755); err != nil {
			return fmt.Errorf("create socket dir: %w", err)
		}
		_ = os.Remove(socket)
		ln, err := net.Listen("unix", socket)
		if err != nil {
			return fmt.Errorf("listen unix %s: %w", socket, err)
		}
		if err := os.Chmod(socket, 0o660); err != nil {
			_ = ln.Close()
			return err
		}
		srv.unixLn = ln
		go func() { _ = srv.httpServer.Serve(ln) }()
	}

	if tcpListen != "" {
		ln, err := net.Listen("tcp", tcpListen)
		if err != nil {
			srv.Close()
			return fmt.Errorf("listen tcp %s: %w", tcpListen, err)
		}
		srv.tcpLn = ln
		srv.tcpServer = &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		go func() { _ = srv.tcpServer.Serve(ln) }()
	}

	<-ctx.Done()
	return srv.Close()
}

func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var err error
	if s.httpServer != nil {
		err = s.httpServer.Shutdown(ctx)
	}
	if s.tcpServer != nil {
		if tcpErr := s.tcpServer.Shutdown(ctx); err == nil {
			err = tcpErr
		}
	}
	if s.unixLn != nil {
		_ = s.unixLn.Close()
	}
	if s.tcpLn != nil {
		_ = s.tcpLn.Close()
	}
	return err
}

// WebLanguageController is implemented by the daemon and demo UI so the
// dashboard default language can be read and changed live.
type WebLanguageController interface {
	WebLanguage() string
	SetWebLanguage(code string) error
}

func languageOptions() []WebLanguageOption {
	src := config.WebLanguages()
	out := make([]WebLanguageOption, 0, len(src))
	for _, item := range src {
		out = append(out, WebLanguageOption{Code: item.Code, Name: item.Name, Dir: item.Dir})
	}
	return out
}

// LanguageStatus returns the configured default language and supported list.
func LanguageStatus(ctrl Controller) WebLanguageStatus {
	lang := ""
	if c, ok := ctrl.(WebLanguageController); ok {
		lang = c.WebLanguage()
	} else if ctrl != nil {
		lang = ctrl.Status().WebLanguage
	}
	return WebLanguageStatus{Language: lang, Languages: languageOptions()}
}

// TrustUSBController is implemented by the daemon and demo UI so passwordless
// USB tethering access can be read and changed live.
type TrustUSBController interface {
	TrustUSBTether() bool
	SetTrustUSBTether(enabled bool) error
}

// TrustUSBStatus is the live passwordless USB tethering setting.
type TrustUSBStatus struct {
	Enabled bool `json:"enabled"`
}

// TrustUSBRequest updates passwordless USB tethering access.
type TrustUSBRequest struct {
	Enabled *bool `json:"enabled"`
}

func TrustUSBState(ctrl Controller) TrustUSBStatus {
	if c, ok := ctrl.(TrustUSBController); ok {
		return TrustUSBStatus{Enabled: c.TrustUSBTether()}
	}
	if ctrl != nil {
		return TrustUSBStatus{Enabled: ctrl.Status().TrustUSBTether}
	}
	return TrustUSBStatus{}
}

func handleTrustUSB(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	c, ok := ctrl.(TrustUSBController)
	if !ok {
		writeError(w, http.StatusNotFound, "USB trust is unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, TrustUSBState(ctrl))
	case http.MethodPost:
		var req TrustUSBRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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
		writeJSON(w, http.StatusOK, TrustUSBState(ctrl))
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleWebLanguage(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	c, ok := ctrl.(WebLanguageController)
	if !ok {
		writeError(w, http.StatusNotFound, "web language is unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, LanguageStatus(ctrl))
	case http.MethodPost:
		var req WebLanguageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		if err := c.SetWebLanguage(req.Language); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, LanguageStatus(ctrl))
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func handleDNS(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.DNS())
	case http.MethodPost:
		var req DNSRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

func handleConntrack(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Conntrack())
	case http.MethodPost:
		var req ConntrackRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

func handleDoctor(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, ctrl.Doctor())
}

func handleRPFilter(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.RPFilter())
	case http.MethodPost:
		var req RPFilterRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

func handleRecovery(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.Recovery())
	case http.MethodPost:
		var req RecoveryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

func handleIPv6(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ctrl.IPv6())
	case http.MethodPost:
		var req IPv6Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

func handleVPN(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		if getter, ok := ctrl.(interface{ VPN() VPNStatus }); ok {
			writeJSON(w, http.StatusOK, getter.VPN())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status().VPN)
	case http.MethodPost:
		var req VPNRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, ErrorResponse{Error: msg})
}

func handleNetworkManager(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	switch r.Method {
	case http.MethodGet:
		if refresher, ok := ctrl.(interface{ RefreshNetworkManager() NetworkManagerStatus }); ok {
			writeJSON(w, http.StatusOK, refresher.RefreshNetworkManager())
			return
		}
		writeJSON(w, http.StatusOK, ctrl.Status().NetworkManager)
	case http.MethodPost:
		var req NetworkManagerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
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

// UnixClient returns an HTTP client that talks to the daemon Unix socket.
func UnixClient(socket string) *http.Client {
	return &http.Client{
		Timeout: 45 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socket)
			},
			IdleConnTimeout: 30 * time.Second,
			MaxIdleConns:    2,
		},
	}
}
