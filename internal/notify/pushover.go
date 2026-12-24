package notify

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendPushover(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	token := strings.TrimSpace(cfg.Pushover.APIToken)
	user := strings.TrimSpace(cfg.Pushover.UserKey)
	if token == "" || user == "" {
		return fmt.Errorf("pushover api_token and user_key are required")
	}
	form := url.Values{}
	form.Set("token", token)
	form.Set("user", user)
	form.Set("title", titleFor(ev))
	form.Set("message", pushoverBody(ev))
	if p := strings.TrimSpace(cfg.Pushover.Priority); p != "" {
		form.Set("priority", p)
	}
	base := strings.TrimRight(m.pushoverAPI, "/")
	if base == "" {
		base = config.DefaultPushoverAPI
	}
	return postForm(ctx, m.client, base+"/1/messages.json", form)
}

func pushoverBody(ev Event) string {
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
