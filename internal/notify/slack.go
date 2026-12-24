package notify

import (
	"context"
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendSlack(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	url := strings.TrimSpace(cfg.Slack.WebhookURL)
	if url == "" {
		return fmt.Errorf("slack webhook_url is empty")
	}
	payload := map[string]any{
		"text": titleFor(ev) + ": " + ev.Summary,
		"blocks": []map[string]any{
			{
				"type": "header",
				"text": map[string]any{"type": "plain_text", "text": titleFor(ev)},
			},
			{
				"type": "section",
				"text": map[string]any{"type": "mrkdwn", "text": slackBody(ev)},
			},
		},
	}
	return postJSON(ctx, m.client, url, nil, payload)
}

func slackBody(ev Event) string {
	var b strings.Builder
	b.WriteString(ev.Summary)
	b.WriteString("\n*Host:* ")
	b.WriteString(ev.Hostname)
	if ev.From != "" || ev.To != "" {
		b.WriteString("\n*Route:* ")
		b.WriteString(strings.TrimSpace(ev.From + " → " + ev.To))
	}
	if ev.Iface != "" {
		b.WriteString("\n*Interface:* ")
		b.WriteString(ev.Iface)
	}
	if ev.Reason != "" {
		b.WriteString("\n*Reason:* ")
		b.WriteString(ev.Reason)
	}
	return b.String()
}
