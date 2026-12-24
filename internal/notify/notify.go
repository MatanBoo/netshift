package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
)

const (
	DefaultTimeout = 9 * time.Second
	telegramAPI    = "https://api.telegram.org"

	KindFailover = "failover"
	KindFailback = "failback"
	KindManual   = "manual"
	KindLinkDown = "link_down"
	KindLinkUp   = "link_up"
	KindTest     = "test"
	KindDataCap  = "data_cap"
)

// Event is a single notification payload dispatched to enabled channels.
type Event struct {
	Kind      string    `json:"event"`
	Hostname  string    `json:"hostname"`
	Timestamp time.Time `json:"timestamp"`
	From      string    `json:"from,omitempty"`
	To        string    `json:"to,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Summary   string    `json:"summary"`
	Iface     string    `json:"interface,omitempty"`
}

// ChannelResult is the outcome of sending to one provider.
type ChannelResult struct {
	Channel string `json:"channel"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
}

// TestResponse is returned by the test endpoint.
type TestResponse struct {
	Results []ChannelResult `json:"results"`
}

// Update is a partial live configuration change from the Web UI or API.
type Update struct {
	Enabled  *bool           `json:"enabled"`
	Events   *EventsUpdate   `json:"events"`
	Discord  *DiscordUpdate  `json:"discord"`
	Telegram *TelegramUpdate `json:"telegram"`
	Ntfy     *NtfyUpdate     `json:"ntfy"`
	Webhook  *WebhookUpdate  `json:"webhook"`
}

type EventsUpdate struct {
	Failover *bool `json:"failover"`
	Failback *bool `json:"failback"`
	Manual   *bool `json:"manual"`
	LinkDown *bool `json:"link_down"`
	LinkUp   *bool `json:"link_up"`
}

type DiscordUpdate struct {
	Enabled    *bool   `json:"enabled"`
	WebhookURL *string `json:"webhook_url"`
}

type TelegramUpdate struct {
	Enabled  *bool   `json:"enabled"`
	BotToken *string `json:"bot_token"`
	ChatID   *string `json:"chat_id"`
}

type NtfyUpdate struct {
	Enabled   *bool   `json:"enabled"`
	ServerURL *string `json:"server_url"`
	Topic     *string `json:"topic"`
	Token     *string `json:"token"`
	Priority  *string `json:"priority"`
}

type WebhookUpdate struct {
	Enabled *bool              `json:"enabled"`
	URL     *string            `json:"url"`
	Headers *map[string]string `json:"headers"`
}

// View is the public, secret-safe notification configuration.
type View struct {
	Enabled        bool                            `json:"enabled"`
	Events         config.NotificationEventsConfig `json:"events"`
	Discord        DiscordView                     `json:"discord"`
	Telegram       TelegramView                    `json:"telegram"`
	Ntfy           NtfyView                        `json:"ntfy"`
	Webhook        WebhookView                     `json:"webhook"`
	Persisted      bool                            `json:"persisted,omitempty"`
	PersistWarning string                          `json:"persist_warning,omitempty"`
}

type DiscordView struct {
	Enabled       bool   `json:"enabled"`
	WebhookURL    string `json:"webhook_url"`
	WebhookURLSet bool   `json:"webhook_url_set"`
}

type TelegramView struct {
	Enabled     bool   `json:"enabled"`
	BotToken    string `json:"bot_token"`
	BotTokenSet bool   `json:"bot_token_set"`
	ChatID      string `json:"chat_id"`
}

type NtfyView struct {
	Enabled   bool   `json:"enabled"`
	ServerURL string `json:"server_url"`
	Topic     string `json:"topic"`
	Token     string `json:"token"`
	TokenSet  bool   `json:"token_set"`
	Priority  string `json:"priority"`
}

type WebhookView struct {
	Enabled    bool              `json:"enabled"`
	URL        string            `json:"url"`
	URLSet     bool              `json:"url_set"`
	Headers    map[string]string `json:"headers"`
	HeadersSet bool              `json:"headers_set"`
}

// Manager holds live notification settings and dispatches events.
type Manager struct {
	mu          sync.RWMutex
	cfg         config.NotificationsConfig
	log         *slog.Logger
	client      *http.Client
	hostname    string
	telegramAPI string
	timeout     time.Duration
}

func NewManager(cfg config.NotificationsConfig, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	cfg = cfg.Clone()
	cfg.Normalize()
	host, _ := os.Hostname()
	if host == "" {
		host = "netshift"
	}
	return &Manager{
		cfg:         cfg,
		log:         log,
		client:      &http.Client{Timeout: DefaultTimeout},
		hostname:    host,
		telegramAPI: telegramAPI,
		timeout:     DefaultTimeout,
	}
}

func (m *Manager) Hostname() string { return m.hostname }

func (m *Manager) Config() config.NotificationsConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Clone()
}

func (m *Manager) View() View {
	return PublicView(m.Config())
}

func (m *Manager) SetConfig(cfg config.NotificationsConfig) {
	cfg = cfg.Clone()
	cfg.Normalize()
	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
}

// Apply merges a partial update, preserving masked or empty secrets.
func (m *Manager) Apply(upd Update) (config.NotificationsConfig, error) {
	next := m.Config()
	if err := Merge(&next, upd); err != nil {
		return config.NotificationsConfig{}, err
	}
	next.Normalize()
	probe := config.Defaults()
	probe.Notifications = next
	if err := probe.Validate(); err != nil {
		return config.NotificationsConfig{}, err
	}
	m.SetConfig(next)
	return next, nil
}

// Notify dispatches asynchronously so a slow webhook never blocks failover.
func (m *Manager) Notify(ev Event) {
	cfg := m.Config()
	if !cfg.MasterEnabled() {
		return
	}
	if !eventEnabled(cfg.Events, ev.Kind) {
		return
	}
	ev = m.prepare(ev)
	go m.deliver(cfg, ev, false)
}

// Test sends a real notification and waits for per-channel results.
// Tests ignore the master mute switch so users can verify credentials
// before unmuting. A specific channel is tested even if it is disabled,
// as long as it has the required settings.
func (m *Manager) Test(ctx context.Context, channel string) TestResponse {
	cfg := m.Config()
	ev := m.prepare(Event{
		Kind:    KindTest,
		Summary: "netshift test notification",
		Reason:  "manual test from dashboard",
	})
	channel = strings.ToLower(strings.TrimSpace(channel))
	var results []ChannelResult
	send := func(name string, enabled bool, ready bool, fn func(context.Context, config.NotificationsConfig, Event) error) {
		if channel != "" && channel != name {
			return
		}
		if channel == "" && !enabled {
			return
		}
		if !ready {
			results = append(results, ChannelResult{Channel: name, Error: "channel is not fully configured"})
			return
		}
		cctx, cancel := context.WithTimeout(ctx, m.timeout)
		err := fn(cctx, cfg, ev)
		cancel()
		if err != nil {
			m.log.Warn("notification test failed", "channel", name, "err", err)
			results = append(results, ChannelResult{Channel: name, Error: err.Error()})
			return
		}
		results = append(results, ChannelResult{Channel: name, OK: true})
	}

	send("discord", cfg.Discord.Enabled, strings.TrimSpace(cfg.Discord.WebhookURL) != "", m.sendDiscord)
	send("telegram", cfg.Telegram.Enabled, strings.TrimSpace(cfg.Telegram.BotToken) != "" && strings.TrimSpace(cfg.Telegram.ChatID) != "", m.sendTelegram)
	send("ntfy", cfg.Ntfy.Enabled, strings.TrimSpace(cfg.Ntfy.Topic) != "", m.sendNtfy)
	send("webhook", cfg.Webhook.Enabled, strings.TrimSpace(cfg.Webhook.URL) != "", m.sendWebhook)

	if channel != "" && len(results) == 0 {
		results = append(results, ChannelResult{Channel: channel, Error: "unknown channel"})
	}
	if results == nil {
		results = []ChannelResult{}
	}
	return TestResponse{Results: results}
}

func (m *Manager) prepare(ev Event) Event {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	if ev.Hostname == "" {
		ev.Hostname = m.hostname
	}
	if ev.Summary == "" {
		ev.Summary = defaultSummary(ev)
	}
	return ev
}

func (m *Manager) deliver(cfg config.NotificationsConfig, ev Event, wait bool) []ChannelResult {
	type job struct {
		name string
		fn   func(context.Context, config.NotificationsConfig, Event) error
	}
	var jobs []job
	if cfg.Discord.Enabled && strings.TrimSpace(cfg.Discord.WebhookURL) != "" {
		jobs = append(jobs, job{"discord", m.sendDiscord})
	}
	if cfg.Telegram.Enabled && strings.TrimSpace(cfg.Telegram.BotToken) != "" && strings.TrimSpace(cfg.Telegram.ChatID) != "" {
		jobs = append(jobs, job{"telegram", m.sendTelegram})
	}
	if cfg.Ntfy.Enabled && strings.TrimSpace(cfg.Ntfy.Topic) != "" {
		jobs = append(jobs, job{"ntfy", m.sendNtfy})
	}
	if cfg.Webhook.Enabled && strings.TrimSpace(cfg.Webhook.URL) != "" {
		jobs = append(jobs, job{"webhook", m.sendWebhook})
	}

	results := make([]ChannelResult, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
			defer cancel()
			err := j.fn(ctx, cfg, ev)
			if err != nil {
				m.log.Warn("notification delivery failed", "channel", j.name, "event", ev.Kind, "err", err)
				results[i] = ChannelResult{Channel: j.name, Error: err.Error()}
				return
			}
			m.log.Debug("notification delivered", "channel", j.name, "event", ev.Kind)
			results[i] = ChannelResult{Channel: j.name, OK: true}
		}(i, j)
	}
	if wait {
		wg.Wait()
		return results
	}
	go wg.Wait()
	return nil
}

func eventEnabled(events config.NotificationEventsConfig, kind string) bool {
	switch kind {
	case KindFailover:
		return events.Failover
	case KindFailback:
		return events.Failback
	case KindManual:
		return events.Manual
	case KindLinkDown:
		return events.LinkDown
	case KindLinkUp:
		return events.LinkUp
	case KindTest:
		return true
	default:
		return true
	}
}

func defaultSummary(ev Event) string {
	switch ev.Kind {
	case KindFailover:
		return fmt.Sprintf("Failover: %s → %s", ev.From, ev.To)
	case KindFailback:
		return fmt.Sprintf("Failback: %s → %s", ev.From, ev.To)
	case KindManual:
		return fmt.Sprintf("Manual switch: %s → %s", ev.From, ev.To)
	case KindLinkDown:
		return fmt.Sprintf("Link down: %s", ev.Iface)
	case KindLinkUp:
		return fmt.Sprintf("Link up: %s", ev.Iface)
	case KindTest:
		return "netshift test notification"
	case KindDataCap:
		return "Cellular data cap reached"
	default:
		return "netshift event"
	}
}

func PublicView(cfg config.NotificationsConfig) View {
	cfg = cfg.Clone()
	cfg.Normalize()
	headers := map[string]string{}
	headersSet := false
	for k, v := range cfg.Webhook.Headers {
		if strings.TrimSpace(v) != "" {
			headers[k] = config.MaskedSecret
			headersSet = true
		} else {
			headers[k] = ""
		}
	}
	return View{
		Enabled: cfg.MasterEnabled(),
		Events:  cfg.Events,
		Discord: DiscordView{
			Enabled:       cfg.Discord.Enabled,
			WebhookURL:    maskIfSet(cfg.Discord.WebhookURL),
			WebhookURLSet: strings.TrimSpace(cfg.Discord.WebhookURL) != "",
		},
		Telegram: TelegramView{
			Enabled:     cfg.Telegram.Enabled,
			BotToken:    maskIfSet(cfg.Telegram.BotToken),
			BotTokenSet: strings.TrimSpace(cfg.Telegram.BotToken) != "",
			ChatID:      cfg.Telegram.ChatID,
		},
		Ntfy: NtfyView{
			Enabled:   cfg.Ntfy.Enabled,
			ServerURL: cfg.Ntfy.ServerURL,
			Topic:     cfg.Ntfy.Topic,
			Token:     maskIfSet(cfg.Ntfy.Token),
			TokenSet:  strings.TrimSpace(cfg.Ntfy.Token) != "",
			Priority:  cfg.Ntfy.Priority,
		},
		Webhook: WebhookView{
			Enabled:    cfg.Webhook.Enabled,
			URL:        maskIfSet(cfg.Webhook.URL),
			URLSet:     strings.TrimSpace(cfg.Webhook.URL) != "",
			Headers:    headers,
			HeadersSet: headersSet,
		},
	}
}

func Merge(dst *config.NotificationsConfig, upd Update) error {
	if upd.Enabled != nil {
		dst.Enabled = config.BoolPtr(*upd.Enabled)
	}
	if upd.Events != nil {
		if upd.Events.Failover != nil {
			dst.Events.Failover = *upd.Events.Failover
		}
		if upd.Events.Failback != nil {
			dst.Events.Failback = *upd.Events.Failback
		}
		if upd.Events.Manual != nil {
			dst.Events.Manual = *upd.Events.Manual
		}
		if upd.Events.LinkDown != nil {
			dst.Events.LinkDown = *upd.Events.LinkDown
		}
		if upd.Events.LinkUp != nil {
			dst.Events.LinkUp = *upd.Events.LinkUp
		}
	}
	if upd.Discord != nil {
		if upd.Discord.Enabled != nil {
			dst.Discord.Enabled = *upd.Discord.Enabled
		}
		if upd.Discord.WebhookURL != nil {
			next, err := mergeSecret(dst.Discord.WebhookURL, *upd.Discord.WebhookURL)
			if err != nil {
				return err
			}
			dst.Discord.WebhookURL = next
		}
	}
	if upd.Telegram != nil {
		if upd.Telegram.Enabled != nil {
			dst.Telegram.Enabled = *upd.Telegram.Enabled
		}
		if upd.Telegram.BotToken != nil {
			next, err := mergeSecret(dst.Telegram.BotToken, *upd.Telegram.BotToken)
			if err != nil {
				return err
			}
			dst.Telegram.BotToken = next
		}
		if upd.Telegram.ChatID != nil {
			dst.Telegram.ChatID = strings.TrimSpace(*upd.Telegram.ChatID)
		}
	}
	if upd.Ntfy != nil {
		if upd.Ntfy.Enabled != nil {
			dst.Ntfy.Enabled = *upd.Ntfy.Enabled
		}
		if upd.Ntfy.ServerURL != nil {
			dst.Ntfy.ServerURL = strings.TrimSpace(*upd.Ntfy.ServerURL)
		}
		if upd.Ntfy.Topic != nil {
			dst.Ntfy.Topic = strings.TrimSpace(*upd.Ntfy.Topic)
		}
		if upd.Ntfy.Token != nil {
			next, err := mergeSecret(dst.Ntfy.Token, *upd.Ntfy.Token)
			if err != nil {
				return err
			}
			dst.Ntfy.Token = next
		}
		if upd.Ntfy.Priority != nil {
			dst.Ntfy.Priority = strings.TrimSpace(*upd.Ntfy.Priority)
		}
	}
	if upd.Webhook != nil {
		if upd.Webhook.Enabled != nil {
			dst.Webhook.Enabled = *upd.Webhook.Enabled
		}
		if upd.Webhook.URL != nil {
			next, err := mergeSecret(dst.Webhook.URL, *upd.Webhook.URL)
			if err != nil {
				return err
			}
			dst.Webhook.URL = next
		}
		if upd.Webhook.Headers != nil {
			merged := map[string]string{}
			if dst.Webhook.Headers != nil {
				for k, v := range dst.Webhook.Headers {
					merged[k] = v
				}
			}
			for k, v := range *upd.Webhook.Headers {
				k = strings.TrimSpace(k)
				if k == "" {
					continue
				}
				if config.WantsClearSecret(v) {
					delete(merged, k)
					continue
				}
				if config.IsMaskedOrEmpty(v) {
					if _, ok := merged[k]; ok {
						continue
					}
					continue
				}
				merged[k] = v
			}
			dst.Webhook.Headers = merged
		}
	}
	return nil
}

func mergeSecret(current, incoming string) (string, error) {
	if config.WantsClearSecret(incoming) {
		return "", nil
	}
	if config.IsMaskedOrEmpty(incoming) {
		return current, nil
	}
	return strings.TrimSpace(incoming), nil
}

func maskIfSet(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return config.MaskedSecret
}

func postJSON(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "netshift")
	for k, v := range headers {
		if strings.TrimSpace(k) == "" {
			continue
		}
		req.Header.Set(k, v)
	}
	return doRequest(client, req)
}

func doRequest(client *http.Client, req *http.Request) error {
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	return nil
}

func colorFor(kind string) int {
	switch kind {
	case KindFailover, KindLinkDown, KindDataCap:
		return 0xF59E0B
	case KindFailback, KindLinkUp:
		return 0x22C55E
	default:
		return 0x3B82F6
	}
}

func titleFor(ev Event) string {
	switch ev.Kind {
	case KindFailover:
		return "WAN failover"
	case KindFailback:
		return "WAN failback"
	case KindManual:
		return "Manual WAN switch"
	case KindLinkDown:
		return "WAN link down"
	case KindLinkUp:
		return "WAN link up"
	case KindTest:
		return "netshift test"
	case KindDataCap:
		return "Cellular data cap"
	default:
		return "netshift"
	}
}
