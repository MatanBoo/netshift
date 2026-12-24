package notify

import (
	"context"
	"fmt"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendTeams(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	url := strings.TrimSpace(cfg.Teams.WebhookURL)
	if url == "" {
		return fmt.Errorf("teams webhook_url is empty")
	}
	facts := []map[string]any{
		{"name": "Host", "value": ev.Hostname},
		{"name": "Event", "value": ev.Kind},
	}
	adaptiveFacts := []map[string]any{
		{"title": "Host", "value": ev.Hostname},
		{"title": "Event", "value": ev.Kind},
	}
	if ev.From != "" || ev.To != "" {
		route := strings.TrimSpace(ev.From + " → " + ev.To)
		facts = append(facts, map[string]any{"name": "Route", "value": route})
		adaptiveFacts = append(adaptiveFacts, map[string]any{"title": "Route", "value": route})
	}
	if ev.Iface != "" {
		facts = append(facts, map[string]any{"name": "Interface", "value": ev.Iface})
		adaptiveFacts = append(adaptiveFacts, map[string]any{"title": "Interface", "value": ev.Iface})
	}
	if ev.Reason != "" {
		facts = append(facts, map[string]any{"name": "Reason", "value": ev.Reason})
		adaptiveFacts = append(adaptiveFacts, map[string]any{"title": "Reason", "value": ev.Reason})
	}
	payload := map[string]any{
		"@type":      "MessageCard",
		"@context":   "https://schema.org/extensions",
		"summary":    ev.Summary,
		"themeColor": fmt.Sprintf("%06X", colorFor(ev.Kind)),
		"title":      titleFor(ev),
		"text":       ev.Summary,
		"sections": []map[string]any{{
			"facts": facts,
		}},
		"type": "message",
		"attachments": []map[string]any{{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"content": map[string]any{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
				"type":    "AdaptiveCard",
				"version": "1.4",
				"body": []map[string]any{
					{"type": "TextBlock", "size": "Medium", "weight": "Bolder", "text": titleFor(ev)},
					{"type": "TextBlock", "wrap": true, "text": ev.Summary},
					{"type": "FactSet", "facts": adaptiveFacts},
				},
			},
		}},
	}
	return postJSON(ctx, m.client, url, nil, payload)
}
