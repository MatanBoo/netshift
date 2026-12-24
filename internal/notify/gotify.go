package notify

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendGotify(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	server := strings.TrimRight(strings.TrimSpace(cfg.Gotify.ServerURL), "/")
	token := strings.TrimSpace(cfg.Gotify.AppToken)
	if server == "" || token == "" {
		return fmt.Errorf("gotify server_url and app_token are required")
	}
	priority := config.DefaultGotifyPrio
	if cfg.Gotify.Priority != nil {
		priority = *cfg.Gotify.Priority
	}
	endpoint := server + "/message?token=" + url.QueryEscape(token)
	payload := map[string]any{
		"title":    titleFor(ev),
		"message":  gotifyBody(ev),
		"priority": priority,
	}
	return postJSON(ctx, m.client, endpoint, nil, payload)
}

func gotifyBody(ev Event) string {
	var b strings.Builder
	b.WriteString(ev.Summary)
	if ev.Hostname != "" {
		b.WriteString("\nHost: ")
		b.WriteString(ev.Hostname)
	}
	if ev.From != "" || ev.To != "" {
		b.WriteString("\nRoute: ")
		b.WriteString(strings.TrimSpace(ev.From + " → " + ev.To))
	}
	if ev.Iface != "" {
		b.WriteString("\nInterface: ")
		b.WriteString(ev.Iface)
	}
	if ev.Reason != "" && ev.Reason != ev.Summary {
		b.WriteString("\nReason: ")
		b.WriteString(ev.Reason)
	}
	return b.String()
}
