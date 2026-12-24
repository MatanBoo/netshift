package notify

import (
	"context"
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendWebhook(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	url := strings.TrimSpace(cfg.Webhook.URL)
	if url == "" {
		return fmt.Errorf("webhook url is empty")
	}
	payload := map[string]any{
		"event":     ev.Kind,
		"hostname":  ev.Hostname,
		"timestamp": ev.Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00"),
		"from":      ev.From,
		"to":        ev.To,
		"reason":    ev.Reason,
		"summary":   ev.Summary,
	}
	if ev.Iface != "" {
		payload["interface"] = ev.Iface
	}
	return postJSON(ctx, m.client, url, cfg.Webhook.Headers, payload)
}
