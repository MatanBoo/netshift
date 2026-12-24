package notify

import (
	"context"
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendDiscord(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	url := strings.TrimSpace(cfg.Discord.WebhookURL)
	if url == "" {
		return fmt.Errorf("discord webhook_url is empty")
	}
	fields := []map[string]any{
		{"name": "Host", "value": ev.Hostname, "inline": true},
		{"name": "Event", "value": ev.Kind, "inline": true},
	}
	if ev.From != "" || ev.To != "" {
		fields = append(fields, map[string]any{"name": "Route", "value": strings.TrimSpace(ev.From + " → " + ev.To), "inline": false})
	}
	if ev.Iface != "" {
		fields = append(fields, map[string]any{"name": "Interface", "value": ev.Iface, "inline": true})
	}
	if ev.Reason != "" {
		fields = append(fields, map[string]any{"name": "Reason", "value": ev.Reason, "inline": false})
	}
	payload := map[string]any{
		"username": "netshift",
		"embeds": []map[string]any{{
			"title":       titleFor(ev),
			"description": ev.Summary,
			"color":       colorFor(ev.Kind),
			"timestamp":   ev.Timestamp.UTC().Format("2006-01-02T15:04:05Z"),
			"fields":      fields,
			"footer":      map[string]any{"text": "netshift dual-WAN failover"},
		}},
	}
	return postJSON(ctx, m.client, url, nil, payload)
}
