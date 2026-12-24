package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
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
	Slack    *SlackUpdate    `json:"slack"`
	Email    *EmailUpdate    `json:"email"`
	Pushover *PushoverUpdate `json:"pushover"`
	Gotify   *GotifyUpdate   `json:"gotify"`
	Teams    *TeamsUpdate    `json:"teams"`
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

type SlackUpdate struct {
	Enabled    *bool   `json:"enabled"`
	WebhookURL *string `json:"webhook_url"`
}

type EmailUpdate struct {
	Enabled  *bool   `json:"enabled"`
	Host     *string `json:"host"`
	Port     *int    `json:"port"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	From     *string `json:"from"`
	To       *string `json:"to"`
}

type PushoverUpdate struct {
	Enabled  *bool   `json:"enabled"`
	APIToken *string `json:"api_token"`
	UserKey  *string `json:"user_key"`
	Priority *string `json:"priority"`
}

type GotifyUpdate struct {
	Enabled   *bool   `json:"enabled"`
	ServerURL *string `json:"server_url"`
	AppToken  *string `json:"app_token"`
	Priority  *int    `json:"priority"`
}

type TeamsUpdate struct {
	Enabled    *bool   `json:"enabled"`
	WebhookURL *string `json:"webhook_url"`
}

// View is the public, secret-safe notification configuration.
type View struct {
	Enabled        bool                            `json:"enabled"`
	Events         config.NotificationEventsConfig `json:"events"`
	Discord        DiscordView                     `json:"discord"`
	Telegram       TelegramView                    `json:"telegram"`
	Ntfy           NtfyView                        `json:"ntfy"`
	Webhook        WebhookView                     `json:"webhook"`
	Slack          SlackView                       `json:"slack"`
	Email          EmailView                       `json:"email"`
	Pushover       PushoverView                    `json:"pushover"`
	Gotify         GotifyView                      `json:"gotify"`
	Teams          TeamsView                       `json:"teams"`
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

type SlackView struct {
	Enabled       bool   `json:"enabled"`
	WebhookURL    string `json:"webhook_url"`
	WebhookURLSet bool   `json:"webhook_url_set"`
}

type EmailView struct {
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	PasswordSet bool   `json:"password_set"`
	From        string `json:"from"`
	To          string `json:"to"`
}

type PushoverView struct {
	Enabled     bool   `json:"enabled"`
	APIToken    string `json:"api_token"`
	APITokenSet bool   `json:"api_token_set"`
	UserKey     string `json:"user_key"`
	UserKeySet  bool   `json:"user_key_set"`
	Priority    string `json:"priority"`
}

type GotifyView struct {
	Enabled     bool   `json:"enabled"`
	ServerURL   string `json:"server_url"`
	AppToken    string `json:"app_token"`
	AppTokenSet bool   `json:"app_token_set"`
	Priority    int    `json:"priority"`
}

type TeamsView struct {
	Enabled       bool   `json:"enabled"`
	WebhookURL    string `json:"webhook_url"`
	WebhookURLSet bool   `json:"webhook_url_set"`
}

// Manager holds live notification settings and dispatches events.
type Manager struct {
	mu               sync.RWMutex
	cfg              config.NotificationsConfig
	log              *slog.Logger
	client           *http.Client
	hostname         string
	telegramAPI      string
	pushoverAPI      string
	timeout          time.Duration
	smtpTLS          *tls.Config
	emailImplicitTLS bool
	deliverSem       chan struct{}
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
		cfg: cfg,
		log: log,
		client: &http.Client{
			Timeout: DefaultTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				IdleConnTimeout:       30 * time.Second,
				TLSHandshakeTimeout:   5 * time.Second,
				ResponseHeaderTimeout: 8 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
			},
		},
		hostname:    host,
		telegramAPI: telegramAPI,
		pushoverAPI: config.DefaultPushoverAPI,
		timeout:     DefaultTimeout,
		deliverSem:  make(chan struct{}, 4),
	}
}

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
	if m.deliverSem != nil {
		select {
		case m.deliverSem <- struct{}{}:
		default:
			m.log.Warn("notification dropped because the delivery queue is full", "event", ev.Kind)
			return
		}
	}
	go func() {
		if m.deliverSem != nil {
			defer func() { <-m.deliverSem }()
		}
		m.deliver(cfg, ev)
	}()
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
	send("slack", cfg.Slack.Enabled, strings.TrimSpace(cfg.Slack.WebhookURL) != "", m.sendSlack)
	send("email", cfg.Email.Enabled, emailReady(cfg.Email), m.sendEmail)
	send("pushover", cfg.Pushover.Enabled, strings.TrimSpace(cfg.Pushover.APIToken) != "" && strings.TrimSpace(cfg.Pushover.UserKey) != "", m.sendPushover)
	send("gotify", cfg.Gotify.Enabled, strings.TrimSpace(cfg.Gotify.ServerURL) != "" && strings.TrimSpace(cfg.Gotify.AppToken) != "", m.sendGotify)
	send("teams", cfg.Teams.Enabled, strings.TrimSpace(cfg.Teams.WebhookURL) != "", m.sendTeams)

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

func (m *Manager) deliver(cfg config.NotificationsConfig, ev Event) {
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
	if cfg.Slack.Enabled && strings.TrimSpace(cfg.Slack.WebhookURL) != "" {
		jobs = append(jobs, job{"slack", m.sendSlack})
	}
	if cfg.Email.Enabled && emailReady(cfg.Email) {
		jobs = append(jobs, job{"email", m.sendEmail})
	}
	if cfg.Pushover.Enabled && strings.TrimSpace(cfg.Pushover.APIToken) != "" && strings.TrimSpace(cfg.Pushover.UserKey) != "" {
		jobs = append(jobs, job{"pushover", m.sendPushover})
	}
	if cfg.Gotify.Enabled && strings.TrimSpace(cfg.Gotify.ServerURL) != "" && strings.TrimSpace(cfg.Gotify.AppToken) != "" {
		jobs = append(jobs, job{"gotify", m.sendGotify})
	}
	if cfg.Teams.Enabled && strings.TrimSpace(cfg.Teams.WebhookURL) != "" {
		jobs = append(jobs, job{"teams", m.sendTeams})
	}

	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
			defer cancel()
			err := j.fn(ctx, cfg, ev)
			if err != nil {
				m.log.Warn("notification delivery failed", "channel", j.name, "event", ev.Kind, "err", err)
				return
			}
			m.log.Debug("notification delivered", "channel", j.name, "event", ev.Kind)
		}(j)
	}
	wg.Wait()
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
		Slack: SlackView{
			Enabled:       cfg.Slack.Enabled,
			WebhookURL:    maskIfSet(cfg.Slack.WebhookURL),
			WebhookURLSet: strings.TrimSpace(cfg.Slack.WebhookURL) != "",
		},
		Email: EmailView{
			Enabled:     cfg.Email.Enabled,
			Host:        cfg.Email.Host,
			Port:        cfg.Email.Port,
			Username:    cfg.Email.Username,
			Password:    maskIfSet(cfg.Email.Password),
			PasswordSet: strings.TrimSpace(cfg.Email.Password) != "",
			From:        cfg.Email.From,
			To:          cfg.Email.To,
		},
		Pushover: PushoverView{
			Enabled:     cfg.Pushover.Enabled,
			APIToken:    maskIfSet(cfg.Pushover.APIToken),
			APITokenSet: strings.TrimSpace(cfg.Pushover.APIToken) != "",
			UserKey:     maskIfSet(cfg.Pushover.UserKey),
			UserKeySet:  strings.TrimSpace(cfg.Pushover.UserKey) != "",
			Priority:    cfg.Pushover.Priority,
		},
		Gotify: GotifyView{
			Enabled:     cfg.Gotify.Enabled,
			ServerURL:   cfg.Gotify.ServerURL,
			AppToken:    maskIfSet(cfg.Gotify.AppToken),
			AppTokenSet: strings.TrimSpace(cfg.Gotify.AppToken) != "",
			Priority:    gotifyPriority(cfg.Gotify),
		},
		Teams: TeamsView{
			Enabled:       cfg.Teams.Enabled,
			WebhookURL:    maskIfSet(cfg.Teams.WebhookURL),
			WebhookURLSet: strings.TrimSpace(cfg.Teams.WebhookURL) != "",
		},
	}
}

func emailReady(cfg config.EmailNotifyConfig) bool {
	return strings.TrimSpace(cfg.Host) != "" && strings.TrimSpace(cfg.From) != "" && strings.TrimSpace(cfg.To) != ""
}

func gotifyPriority(cfg config.GotifyNotifyConfig) int {
	if cfg.Priority != nil {
		return *cfg.Priority
	}
	return config.DefaultGotifyPrio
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
					continue
				}
				if strings.ContainsAny(k, "\r\n") || strings.ContainsAny(v, "\r\n") {
					return fmt.Errorf("webhook header %q contains CR or LF", k)
				}
				merged[k] = v
			}
			dst.Webhook.Headers = merged
		}
	}
	if upd.Slack != nil {
		if upd.Slack.Enabled != nil {
			dst.Slack.Enabled = *upd.Slack.Enabled
		}
		if upd.Slack.WebhookURL != nil {
			next, err := mergeSecret(dst.Slack.WebhookURL, *upd.Slack.WebhookURL)
			if err != nil {
				return err
			}
			dst.Slack.WebhookURL = next
		}
	}
	if upd.Email != nil {
		if upd.Email.Enabled != nil {
			dst.Email.Enabled = *upd.Email.Enabled
		}
		if upd.Email.Host != nil {
			dst.Email.Host = strings.TrimSpace(*upd.Email.Host)
		}
		if upd.Email.Port != nil {
			dst.Email.Port = *upd.Email.Port
		}
		if upd.Email.Username != nil {
			dst.Email.Username = strings.TrimSpace(*upd.Email.Username)
		}
		if upd.Email.Password != nil {
			next, err := mergeSecret(dst.Email.Password, *upd.Email.Password)
			if err != nil {
				return err
			}
			dst.Email.Password = next
		}
		if upd.Email.From != nil {
			dst.Email.From = strings.TrimSpace(*upd.Email.From)
		}
		if upd.Email.To != nil {
			dst.Email.To = strings.TrimSpace(*upd.Email.To)
		}
	}
	if upd.Pushover != nil {
		if upd.Pushover.Enabled != nil {
			dst.Pushover.Enabled = *upd.Pushover.Enabled
		}
		if upd.Pushover.APIToken != nil {
			next, err := mergeSecret(dst.Pushover.APIToken, *upd.Pushover.APIToken)
			if err != nil {
				return err
			}
			dst.Pushover.APIToken = next
		}
		if upd.Pushover.UserKey != nil {
			next, err := mergeSecret(dst.Pushover.UserKey, *upd.Pushover.UserKey)
			if err != nil {
				return err
			}
			dst.Pushover.UserKey = next
		}
		if upd.Pushover.Priority != nil {
			dst.Pushover.Priority = strings.TrimSpace(*upd.Pushover.Priority)
		}
	}
	if upd.Gotify != nil {
		if upd.Gotify.Enabled != nil {
			dst.Gotify.Enabled = *upd.Gotify.Enabled
		}
		if upd.Gotify.ServerURL != nil {
			dst.Gotify.ServerURL = strings.TrimSpace(*upd.Gotify.ServerURL)
		}
		if upd.Gotify.AppToken != nil {
			next, err := mergeSecret(dst.Gotify.AppToken, *upd.Gotify.AppToken)
			if err != nil {
				return err
			}
			dst.Gotify.AppToken = next
		}
		if upd.Gotify.Priority != nil {
			p := *upd.Gotify.Priority
			dst.Gotify.Priority = &p
		}
	}
	if upd.Teams != nil {
		if upd.Teams.Enabled != nil {
			dst.Teams.Enabled = *upd.Teams.Enabled
		}
		if upd.Teams.WebhookURL != nil {
			next, err := mergeSecret(dst.Teams.WebhookURL, *upd.Teams.WebhookURL)
			if err != nil {
				return err
			}
			dst.Teams.WebhookURL = next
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
		k = strings.TrimSpace(k)
		if k == "" || strings.ContainsAny(k, "\r\n") || strings.ContainsAny(v, "\r\n") {
			continue
		}
		req.Header.Set(k, v)
	}
	return doRequest(client, req)
}

func postForm(ctx context.Context, client *http.Client, rawURL string, form url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "netshift")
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
