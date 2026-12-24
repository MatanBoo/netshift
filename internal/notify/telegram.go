package notify

import (
	"context"
	"fmt"
	"html"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendTelegram(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	token := strings.TrimSpace(cfg.Telegram.BotToken)
	chatID := strings.TrimSpace(cfg.Telegram.ChatID)
	if token == "" || chatID == "" {
		return fmt.Errorf("telegram bot_token and chat_id are required")
	}
	base := strings.TrimRight(m.telegramAPI, "/")
	url := fmt.Sprintf("%s/bot%s/sendMessage", base, token)
	text := telegramText(ev)
	payload := map[string]any{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "HTML",
	}
	return postJSON(ctx, m.client, url, nil, payload)
}

func telegramText(ev Event) string {
	var b strings.Builder
	b.WriteString("<b>")
	b.WriteString(html.EscapeString(titleFor(ev)))
	b.WriteString("</b>\n")
	b.WriteString(html.EscapeString(ev.Summary))
	b.WriteString("\nHost: <code>")
	b.WriteString(html.EscapeString(ev.Hostname))
	b.WriteString("</code>")
	if ev.From != "" || ev.To != "" {
		b.WriteString("\nRoute: <code>")
		b.WriteString(html.EscapeString(ev.From))
		b.WriteString(" → ")
		b.WriteString(html.EscapeString(ev.To))
		b.WriteString("</code>")
	}
	if ev.Iface != "" {
		b.WriteString("\nInterface: <code>")
		b.WriteString(html.EscapeString(ev.Iface))
		b.WriteString("</code>")
	}
	if ev.Reason != "" {
		b.WriteString("\nReason: ")
		b.WriteString(html.EscapeString(ev.Reason))
	}
	return b.String()
}
