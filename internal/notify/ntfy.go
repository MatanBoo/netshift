package notify

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendNtfy(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	server := strings.TrimRight(strings.TrimSpace(cfg.Ntfy.ServerURL), "/")
	if server == "" {
		server = config.DefaultNtfyServer
	}
	topic := strings.TrimSpace(cfg.Ntfy.Topic)
	if topic == "" {
		return fmt.Errorf("ntfy topic is empty")
	}
	url := server + "/" + url.PathEscape(topic)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(ntfyBody(ev)))
	if err != nil {
		return err
	}
	req.Header.Set("Title", titleFor(ev))
	req.Header.Set("Tags", ntfyTags(ev.Kind))
	req.Header.Set("User-Agent", "netshift")
	if p := strings.TrimSpace(cfg.Ntfy.Priority); p != "" {
		req.Header.Set("Priority", sanitizeHeader(p))
	} else {
		req.Header.Set("Priority", defaultNtfyPriority(ev.Kind))
	}
	if tok := strings.TrimSpace(cfg.Ntfy.Token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+sanitizeHeader(tok))
	}
	return doRequest(m.client, req)
}

func ntfyBody(ev Event) string {
	var b strings.Builder
	b.WriteString(ev.Summary)
	if ev.Reason != "" && ev.Reason != ev.Summary {
		b.WriteString("\n")
		b.WriteString(ev.Reason)
	}
	if ev.Hostname != "" {
		b.WriteString("\nHost: ")
		b.WriteString(ev.Hostname)
	}
	return b.String()
}

func ntfyTags(kind string) string {
	switch kind {
	case KindFailover, KindLinkDown:
		return "warning,rotating_light"
	case KindFailback, KindLinkUp:
		return "white_check_mark"
	case KindTest:
		return "bell"
	default:
		return "arrows_counterclockwise"
	}
}

func defaultNtfyPriority(kind string) string {
	switch kind {
	case KindFailover, KindLinkDown:
		return "high"
	default:
		return "default"
	}
}
