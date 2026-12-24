package notify

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
)

func TestSlackPushoverGotifyAndTeamsProviders(t *testing.T) {
	var slackHits, pushoverHits, gotifyHits, teamsHits atomic.Int32
	var mu sync.Mutex
	var lastSlack, lastGotifyPath, lastGotifyToken, lastTeams string
	var lastPushover url.Values
	var lastGotify map[string]any

	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastSlack = string(body)
		mu.Unlock()
		slackHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer slack.Close()

	pushover := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		lastPushover = r.PostForm
		mu.Unlock()
		pushoverHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1}`))
	}))
	defer pushover.Close()

	gotify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		lastGotifyPath = r.URL.Path
		lastGotifyToken = r.URL.Query().Get("token")
		lastGotify = payload
		mu.Unlock()
		gotifyHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer gotify.Close()

	teams := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastTeams = string(body)
		mu.Unlock()
		teamsHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer teams.Close()

	prio := 8
	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(true)
	cfg.Slack = config.SlackNotifyConfig{Enabled: true, WebhookURL: slack.URL}
	cfg.Pushover = config.PushoverNotifyConfig{Enabled: true, APIToken: "app-token", UserKey: "user-key", Priority: "1"}
	cfg.Gotify = config.GotifyNotifyConfig{Enabled: true, ServerURL: gotify.URL, AppToken: "gotify-secret", Priority: &prio}
	cfg.Teams = config.TeamsNotifyConfig{Enabled: true, WebhookURL: teams.URL}

	m := NewManager(cfg, nil)
	m.pushoverAPI = pushover.URL
	m.Notify(Event{Kind: KindFailover, From: "eth0", To: "usb0", Reason: "eth0 link down"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if slackHits.Load() == 1 && pushoverHits.Load() == 1 && gotifyHits.Load() == 1 && teamsHits.Load() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if slackHits.Load() != 1 || pushoverHits.Load() != 1 || gotifyHits.Load() != 1 || teamsHits.Load() != 1 {
		t.Fatalf("hits slack=%d pushover=%d gotify=%d teams=%d", slackHits.Load(), pushoverHits.Load(), gotifyHits.Load(), teamsHits.Load())
	}

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(lastSlack, `"blocks"`) || !strings.Contains(lastSlack, "WAN failover") {
		t.Fatalf("slack body=%s", lastSlack)
	}
	if lastPushover.Get("token") != "app-token" || lastPushover.Get("user") != "user-key" || lastPushover.Get("priority") != "1" {
		t.Fatalf("pushover form=%v", lastPushover)
	}
	if lastGotifyPath != "/message" || lastGotifyToken != "gotify-secret" {
		t.Fatalf("gotify path=%q token=%q", lastGotifyPath, lastGotifyToken)
	}
	if lastGotify["title"] != "WAN failover" || lastGotify["priority"] != float64(8) {
		t.Fatalf("gotify payload=%#v", lastGotify)
	}
	if !strings.Contains(lastTeams, `"@type":"MessageCard"`) || !strings.Contains(lastTeams, "AdaptiveCard") {
		t.Fatalf("teams body=%s", lastTeams)
	}
}

func TestEmailSMTPPlainAndSTARTTLSAndImplicitTLS(t *testing.T) {
	plain := startSMTPServer(t, smtpModePlain)
	defer plain.Close()
	starttls := startSMTPServer(t, smtpModeSTARTTLS)
	defer starttls.Close()
	implicit := startSMTPServer(t, smtpModeImplicitTLS)
	defer implicit.Close()

	send := func(srv *smtpTestServer, implicitTLS bool, auth bool) {
		cfg := config.Defaults().Notifications
		cfg.Enabled = config.BoolPtr(true)
		cfg.Email = config.EmailNotifyConfig{
			Enabled: true,
			Host:    "127.0.0.1",
			Port:    srv.Port,
			From:    "netshift@example.com",
			To:      "ops@example.com, noc@example.com",
		}
		if auth {
			cfg.Email.Username = "alerts"
			cfg.Email.Password = "smtp-secret"
		}
		m := NewManager(cfg, nil)
		m.smtpTLS = &tls.Config{InsecureSkipVerify: true, ServerName: "127.0.0.1"}
		m.emailImplicitTLS = implicitTLS
		res := m.Test(context.Background(), "email")
		if len(res.Results) != 1 || !res.Results[0].OK {
			t.Fatalf("email test=%+v server=%s", res, srv.Mode)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && srv.Messages() == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		if srv.Messages() != 1 {
			t.Fatalf("%s messages=%d", srv.Mode, srv.Messages())
		}
		body := srv.Last()
		if !strings.Contains(body, "Subject: netshift test") || !strings.Contains(body, "ops@example.com") {
			t.Fatalf("%s body=%s", srv.Mode, body)
		}
		if auth && !strings.Contains(strings.ToUpper(srv.AuthUser()), "AUTH PLAIN") {
			t.Fatalf("%s auth=%q", srv.Mode, srv.AuthUser())
		}
		if !auth && srv.AuthUser() != "" {
			t.Fatalf("%s unexpected auth=%q", srv.Mode, srv.AuthUser())
		}
	}

	send(plain, false, false)
	send(starttls, false, true)
	send(implicit, true, true)
}

func TestEmailRejectsHeaderInjectionAndPlaintextAuth(t *testing.T) {
	if _, err := sanitizeMailbox("netshift@example.com\r\nBcc: victim@example.com"); err == nil {
		t.Fatal("CRLF in From must be rejected")
	}
	if _, err := sanitizeMailboxes("ops@example.com\nBcc: victim@example.com"); err == nil {
		t.Fatal("LF in To must be rejected")
	}

	plain := startSMTPServer(t, smtpModePlain)
	defer plain.Close()
	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(true)
	cfg.Email = config.EmailNotifyConfig{
		Enabled:  true,
		Host:     "127.0.0.1",
		Port:     plain.Port,
		Username: "alerts",
		Password: "smtp-secret",
		From:     "netshift@example.com",
		To:       "ops@example.com",
	}
	m := NewManager(cfg, nil)
	res := m.Test(context.Background(), "email")
	if len(res.Results) != 1 || res.Results[0].OK || !strings.Contains(res.Results[0].Error, "STARTTLS") {
		t.Fatalf("plaintext AUTH should fail closed: %+v", res)
	}
}

func TestNewChannelSecretMaskingAndPreservation(t *testing.T) {
	cfg := config.Defaults().Notifications
	cfg.Slack.WebhookURL = "https://hooks.slack.example/secret"
	cfg.Email.Password = "smtp-secret"
	cfg.Email.Host = "smtp.example.com"
	cfg.Pushover.APIToken = "pushover-token"
	cfg.Pushover.UserKey = "pushover-user"
	cfg.Gotify.AppToken = "gotify-token"
	cfg.Gotify.ServerURL = "https://gotify.example"
	cfg.Teams.WebhookURL = "https://outlook.example/webhook-secret"
	m := NewManager(cfg, nil)

	view := m.View()
	if view.Slack.WebhookURL != config.MaskedSecret || !view.Slack.WebhookURLSet {
		t.Fatalf("slack view=%+v", view.Slack)
	}
	if view.Email.Password != config.MaskedSecret || !view.Email.PasswordSet || view.Email.Host != "smtp.example.com" {
		t.Fatalf("email view=%+v", view.Email)
	}
	if view.Pushover.APIToken != config.MaskedSecret || view.Pushover.UserKey != config.MaskedSecret {
		t.Fatalf("pushover view=%+v", view.Pushover)
	}
	if view.Gotify.AppToken != config.MaskedSecret || view.Gotify.ServerURL != "https://gotify.example" {
		t.Fatalf("gotify view=%+v", view.Gotify)
	}
	if view.Teams.WebhookURL != config.MaskedSecret || !view.Teams.WebhookURLSet {
		t.Fatalf("teams view=%+v", view.Teams)
	}
	raw, _ := json.Marshal(view)
	for _, secret := range []string{"hooks.slack.example/secret", "smtp-secret", "pushover-token", "pushover-user", "gotify-token", "webhook-secret"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret %q leaked: %s", secret, raw)
		}
	}

	masked := config.MaskedSecret
	empty := ""
	next, err := m.Apply(Update{
		Slack:    &SlackUpdate{WebhookURL: &masked},
		Email:    &EmailUpdate{Password: &empty},
		Pushover: &PushoverUpdate{APIToken: &masked, UserKey: &empty},
		Gotify:   &GotifyUpdate{AppToken: &masked},
		Teams:    &TeamsUpdate{WebhookURL: &empty},
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.Slack.WebhookURL != "https://hooks.slack.example/secret" || next.Email.Password != "smtp-secret" {
		t.Fatalf("secrets not preserved: %+v", next)
	}
	if next.Pushover.APIToken != "pushover-token" || next.Pushover.UserKey != "pushover-user" {
		t.Fatalf("pushover secrets not preserved: %+v", next.Pushover)
	}
	if next.Gotify.AppToken != "gotify-token" || next.Teams.WebhookURL != "https://outlook.example/webhook-secret" {
		t.Fatalf("gotify/teams secrets not preserved: %+v %+v", next.Gotify, next.Teams)
	}

	clear := config.ClearSecret
	next, err = m.Apply(Update{Email: &EmailUpdate{Password: &clear}, Slack: &SlackUpdate{WebhookURL: &clear}})
	if err != nil {
		t.Fatal(err)
	}
	if next.Email.Password != "" || next.Slack.WebhookURL != "" {
		t.Fatalf("clear failed: %+v %+v", next.Email, next.Slack)
	}
}

func TestNewChannelTestUnknownAndUnconfigured(t *testing.T) {
	cfg := config.Defaults().Notifications
	m := NewManager(cfg, nil)
	res := m.Test(context.Background(), "slack")
	if len(res.Results) != 1 || res.Results[0].OK || res.Results[0].Error == "" {
		t.Fatalf("unconfigured slack=%+v", res)
	}
	res = m.Test(context.Background(), "pager")
	if len(res.Results) != 1 || res.Results[0].Error != "unknown channel" {
		t.Fatalf("unknown=%+v", res)
	}
}

type smtpMode string

const (
	smtpModePlain       smtpMode = "plain"
	smtpModeSTARTTLS    smtpMode = "starttls"
	smtpModeImplicitTLS smtpMode = "implicit"
)

type smtpTestServer struct {
	Mode     smtpMode
	Port     int
	ln       net.Listener
	mu       sync.Mutex
	messages []string
	authUser string
	cert     tls.Certificate
}

func (s *smtpTestServer) Close() { _ = s.ln.Close() }

func (s *smtpTestServer) Messages() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages)
}

func (s *smtpTestServer) Last() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) == 0 {
		return ""
	}
	return s.messages[len(s.messages)-1]
}

func (s *smtpTestServer) AuthUser() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authUser
}

func startSMTPServer(t *testing.T, mode smtpMode) *smtpTestServer {
	t.Helper()
	cert := mustTestCert(t)
	var ln net.Listener
	var err error
	if mode == smtpModeImplicitTLS {
		ln, err = tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	srv := &smtpTestServer{Mode: mode, Port: ln.Addr().(*net.TCPAddr).Port, ln: ln, cert: cert}
	go srv.serve()
	return srv
}

func (s *smtpTestServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *smtpTestServer) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	write := func(line string) {
		_, _ = rw.WriteString(line + "\r\n")
		_ = rw.Flush()
	}
	write("220 netshift-test ESMTP")
	tlsOn := s.Mode == smtpModeImplicitTLS
	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimSpace(line)
		upper := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
			write("250-localhost")
			if s.Mode == smtpModeSTARTTLS && !tlsOn {
				write("250-STARTTLS")
			}
			write("250-AUTH PLAIN")
			write("250 OK")
		case upper == "STARTTLS":
			write("220 Ready to start TLS")
			tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			rw = bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
			tlsOn = true
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			s.mu.Lock()
			s.authUser = cmd
			s.mu.Unlock()
			write("235 Authentication succeeded")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			write("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			write("250 OK")
		case upper == "DATA":
			write("354 End data with <CR><LF>.<CR><LF>")
			var b strings.Builder
			for {
				dataLine, err := rw.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(dataLine, "\r\n") == "." {
					break
				}
				b.WriteString(dataLine)
			}
			s.mu.Lock()
			s.messages = append(s.messages, b.String())
			s.mu.Unlock()
			write("250 OK")
		case upper == "QUIT":
			write("221 Bye")
			return
		default:
			write("250 OK")
		}
	}
}

func mustTestCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}
