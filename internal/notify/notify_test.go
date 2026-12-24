package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
)

func TestDiscordTelegramNtfyAndWebhookProviders(t *testing.T) {
	var discordHits, telegramHits, ntfyHits, webhookHits atomic.Int32
	var mu sync.Mutex
	var lastDiscord, lastTelegram, lastTelegramPath, lastNtfyPath, lastNtfyTitle, lastNtfyPriority, lastNtfyAuth, lastNtfyTags, lastWebhookAuth string
	var lastWebhook map[string]any

	discord := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastDiscord = string(body)
		mu.Unlock()
		discordHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer discord.Close()

	telegram := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastTelegramPath = r.URL.Path
		lastTelegram = string(body)
		mu.Unlock()
		telegramHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer telegram.Close()

	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastNtfyPath = r.URL.Path
		lastNtfyTitle = r.Header.Get("Title")
		lastNtfyPriority = r.Header.Get("Priority")
		lastNtfyAuth = r.Header.Get("Authorization")
		lastNtfyTags = r.Header.Get("Tags")
		mu.Unlock()
		ntfyHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfy.Close()

	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		lastWebhookAuth = r.Header.Get("Authorization")
		lastWebhook = payload
		mu.Unlock()
		webhookHits.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer hook.Close()

	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(true)
	cfg.Discord = config.DiscordNotifyConfig{Enabled: true, WebhookURL: discord.URL}
	cfg.Telegram = config.TelegramNotifyConfig{Enabled: true, BotToken: "TOKEN123", ChatID: "42"}
	cfg.Ntfy = config.NtfyNotifyConfig{Enabled: true, ServerURL: ntfy.URL, Topic: "netshift", Token: "ntfy-secret", Priority: "high"}
	cfg.Webhook = config.WebhookNotifyConfig{Enabled: true, URL: hook.URL, Headers: map[string]string{"Authorization": "Bearer hook-secret"}}

	m := NewManager(cfg, nil)
	m.telegramAPI = telegram.URL
	m.Notify(Event{Kind: KindFailover, From: "eth0", To: "usb0", Reason: "eth0 link down"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if discordHits.Load() == 1 && telegramHits.Load() == 1 && ntfyHits.Load() == 1 && webhookHits.Load() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if discordHits.Load() != 1 || telegramHits.Load() != 1 || ntfyHits.Load() != 1 || webhookHits.Load() != 1 {
		t.Fatalf("hits discord=%d telegram=%d ntfy=%d webhook=%d", discordHits.Load(), telegramHits.Load(), ntfyHits.Load(), webhookHits.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(lastDiscord, `"embeds"`) || !strings.Contains(lastDiscord, "WAN failover") {
		t.Fatalf("discord body=%s", lastDiscord)
	}
	if !strings.Contains(lastTelegramPath, "/botTOKEN123/sendMessage") {
		t.Fatalf("telegram path=%s", lastTelegramPath)
	}
	if !strings.Contains(lastTelegram, `"chat_id":"42"`) || !strings.Contains(lastTelegram, "HTML") {
		t.Fatalf("telegram body=%s", lastTelegram)
	}
	if lastNtfyPath != "/netshift" || lastNtfyTitle == "" || lastNtfyPriority != "high" || lastNtfyAuth != "Bearer ntfy-secret" || lastNtfyTags == "" {
		t.Fatalf("ntfy path=%q title=%q priority=%q auth=%q tags=%q", lastNtfyPath, lastNtfyTitle, lastNtfyPriority, lastNtfyAuth, lastNtfyTags)
	}
	if lastWebhookAuth != "Bearer hook-secret" {
		t.Fatalf("webhook auth=%q", lastWebhookAuth)
	}
	for _, key := range []string{"event", "hostname", "timestamp", "from", "to", "reason", "summary"} {
		if _, ok := lastWebhook[key]; !ok {
			t.Errorf("webhook payload missing %s: %#v", key, lastWebhook)
		}
	}
}

func TestMasterAndPerChannelDisable(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(false)
	cfg.Discord = config.DiscordNotifyConfig{Enabled: true, WebhookURL: srv.URL}
	m := NewManager(cfg, nil)
	m.Notify(Event{Kind: KindFailover, From: "eth0", To: "usb0", Reason: "down"})
	time.Sleep(150 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("master off still sent %d", hits.Load())
	}

	cfg.Enabled = config.BoolPtr(true)
	cfg.Discord.Enabled = false
	m.SetConfig(cfg)
	m.Notify(Event{Kind: KindFailover, From: "eth0", To: "usb0", Reason: "down"})
	time.Sleep(150 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("channel off still sent %d", hits.Load())
	}

	cfg.Discord.Enabled = true
	cfg.Events.Failover = false
	m.SetConfig(cfg)
	m.Notify(Event{Kind: KindFailover, From: "eth0", To: "usb0", Reason: "down"})
	time.Sleep(150 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("event off still sent %d", hits.Load())
	}

	cfg.Events.Failover = true
	m.SetConfig(cfg)
	m.Notify(Event{Kind: KindFailover, From: "eth0", To: "usb0", Reason: "down"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && hits.Load() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected delivery after re-enable, hits=%d", hits.Load())
	}
}

func TestDispatchIsNonBlocking(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(1500 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(true)
	cfg.Webhook = config.WebhookNotifyConfig{Enabled: true, URL: srv.URL}
	m := NewManager(cfg, nil)

	start := time.Now()
	m.Notify(Event{Kind: KindManual, From: "eth0", To: "usb0", Reason: "manual override"})
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("Notify blocked for %s", time.Since(start))
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow webhook was never contacted")
	}
}

func TestSecretMaskingAndPreservation(t *testing.T) {
	cfg := config.Defaults().Notifications
	cfg.Discord.WebhookURL = "https://discord.example/secret"
	cfg.Telegram.BotToken = "bot-secret"
	cfg.Telegram.ChatID = "99"
	cfg.Ntfy.Token = "ntfy-secret"
	cfg.Ntfy.Topic = "alerts"
	cfg.Webhook.URL = "https://hooks.example/secret"
	cfg.Webhook.Headers = map[string]string{"Authorization": "Bearer abc"}
	m := NewManager(cfg, nil)

	view := m.View()
	if view.Discord.WebhookURL != config.MaskedSecret || !view.Discord.WebhookURLSet {
		t.Fatalf("discord view=%+v", view.Discord)
	}
	if view.Telegram.BotToken != config.MaskedSecret || view.Telegram.ChatID != "99" {
		t.Fatalf("telegram view=%+v", view.Telegram)
	}
	if view.Ntfy.Token != config.MaskedSecret || view.Ntfy.Topic != "alerts" {
		t.Fatalf("ntfy view=%+v", view.Ntfy)
	}
	if view.Webhook.URL != config.MaskedSecret || view.Webhook.Headers["Authorization"] != config.MaskedSecret {
		t.Fatalf("webhook view=%+v", view.Webhook)
	}
	if view.Slack.WebhookURL != "" || view.Email.Password != "" || view.Teams.WebhookURL != "" {
		t.Fatalf("empty new-channel secrets should stay empty: %+v %+v %+v", view.Slack, view.Email, view.Teams)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "bot-secret") || strings.Contains(string(raw), "discord.example/secret") {
		t.Fatalf("secrets leaked: %s", raw)
	}

	empty := ""
	masked := config.MaskedSecret
	next, err := m.Apply(Update{
		Discord:  &DiscordUpdate{WebhookURL: &masked},
		Telegram: &TelegramUpdate{BotToken: &empty},
		Ntfy:     &NtfyUpdate{Token: &masked},
		Webhook:  &WebhookUpdate{URL: &empty, Headers: &map[string]string{"Authorization": "********"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.Discord.WebhookURL != "https://discord.example/secret" || next.Telegram.BotToken != "bot-secret" {
		t.Fatalf("secrets not preserved: %+v", next)
	}
	if next.Ntfy.Token != "ntfy-secret" || next.Webhook.URL != "https://hooks.example/secret" {
		t.Fatalf("secrets not preserved: %+v", next)
	}
	if next.Webhook.Headers["Authorization"] != "Bearer abc" {
		t.Fatalf("header secret not preserved: %+v", next.Webhook.Headers)
	}

	replaced := "https://discord.example/new"
	next, err = m.Apply(Update{Discord: &DiscordUpdate{WebhookURL: &replaced}})
	if err != nil {
		t.Fatal(err)
	}
	if next.Discord.WebhookURL != replaced {
		t.Fatalf("replace failed: %s", next.Discord.WebhookURL)
	}

	clear := config.ClearSecret
	next, err = m.Apply(Update{Telegram: &TelegramUpdate{BotToken: &clear}})
	if err != nil {
		t.Fatal(err)
	}
	if next.Telegram.BotToken != "" {
		t.Fatalf("clear failed: %s", next.Telegram.BotToken)
	}
}

func TestChannelTestReportsStatus(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer okSrv.Close()
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer badSrv.Close()

	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(false)
	cfg.Discord = config.DiscordNotifyConfig{Enabled: true, WebhookURL: okSrv.URL}
	cfg.Webhook = config.WebhookNotifyConfig{Enabled: true, URL: badSrv.URL}
	m := NewManager(cfg, nil)

	res := m.Test(context.Background(), "discord")
	if len(res.Results) != 1 || !res.Results[0].OK {
		t.Fatalf("discord test=%+v", res)
	}
	res = m.Test(context.Background(), "")
	if len(res.Results) != 2 {
		t.Fatalf("expected two enabled channels, got %+v", res)
	}
	var sawFail bool
	for _, r := range res.Results {
		if r.Channel == "webhook" && !r.OK && r.Error != "" {
			sawFail = true
		}
	}
	if !sawFail {
		t.Fatalf("expected webhook failure, got %+v", res)
	}
}

func TestNotifyHTTPDoesNotFollowRedirects(t *testing.T) {
	var leaked atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusFound)
	}))
	defer redirect.Close()

	cfg := config.Defaults().Notifications
	cfg.Enabled = config.BoolPtr(true)
	cfg.Discord = config.DiscordNotifyConfig{Enabled: true, WebhookURL: redirect.URL}
	m := NewManager(cfg, nil)
	res := m.Test(context.Background(), "discord")
	if len(res.Results) != 1 || res.Results[0].OK {
		t.Fatalf("redirecting webhook must fail closed: %+v", res)
	}
	if leaked.Load() != 0 {
		t.Fatal("notification client followed a redirect and leaked the payload")
	}
}

func TestNtfyEscapesTopicPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := config.Defaults().Notifications
	cfg.Ntfy = config.NtfyNotifyConfig{Enabled: true, ServerURL: srv.URL, Topic: "ops/alerts"}
	m := NewManager(cfg, nil)
	res := m.Test(context.Background(), "ntfy")
	if len(res.Results) != 1 || !res.Results[0].OK {
		t.Fatalf("ntfy test=%+v", res)
	}
	if gotPath != "/ops%2Falerts" {
		t.Fatalf("ntfy topic path=%q", gotPath)
	}
}

func TestWebhookRejectsHeaderCRLF(t *testing.T) {
	cfg := config.Defaults().Notifications
	m := NewManager(cfg, nil)
	headers := map[string]string{"X-Test": "ok\r\nX-Injected: 1"}
	_, err := m.Apply(Update{Webhook: &WebhookUpdate{Headers: &headers}})
	if err == nil {
		t.Fatal("expected CRLF webhook header to be rejected")
	}
}
