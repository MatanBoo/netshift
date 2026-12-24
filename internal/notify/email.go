package notify

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/MatanBoo/netshift/internal/config"
)

func (m *Manager) sendEmail(ctx context.Context, cfg config.NotificationsConfig, ev Event) error {
	host := strings.TrimSpace(cfg.Email.Host)
	from, err := sanitizeMailbox(cfg.Email.From)
	if err != nil {
		return fmt.Errorf("email from: %w", err)
	}
	recipients, err := sanitizeMailboxes(cfg.Email.To)
	if err != nil {
		return fmt.Errorf("email to: %w", err)
	}
	if host == "" || from == "" || len(recipients) == 0 {
		return fmt.Errorf("email host, from, and to are required")
	}
	port := cfg.Email.Port
	if port <= 0 {
		port = config.DefaultEmailPort
	}
	timeout := m.timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		if remain := time.Until(deadline); remain > 0 && remain < timeout {
			timeout = remain
		}
	}

	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	dialer := net.Dialer{Timeout: timeout}
	tlsCfg := m.emailTLSConfig(host)
	implicitTLS := port == 465 || m.emailImplicitTLS

	var conn net.Conn
	if implicitTLS {
		raw, dialErr := dialer.DialContext(ctx, "tcp", addr)
		if dialErr != nil {
			return dialErr
		}
		tlsConn := tls.Client(raw, tlsCfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return err
		}
		conn = tlsConn
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()

	if !implicitTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return err
			}
		} else if strings.TrimSpace(cfg.Email.Username) != "" || strings.TrimSpace(cfg.Email.Password) != "" {
			return fmt.Errorf("SMTP STARTTLS is required before authentication")
		}
	}
	if user := strings.TrimSpace(cfg.Email.Username); user != "" {
		auth := smtp.PlainAuth("", user, cfg.Email.Password, host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	msg := emailMessage(from, recipients, titleFor(ev), emailBody(ev))
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func (m *Manager) emailTLSConfig(host string) *tls.Config {
	if m.smtpTLS != nil {
		cfg := m.smtpTLS.Clone()
		if cfg.ServerName == "" {
			cfg.ServerName = host
		}
		return cfg
	}
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

func sanitizeMailboxes(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		addr, err := sanitizeMailbox(part)
		if err != nil {
			return nil, err
		}
		if addr == "" || seen[strings.ToLower(addr)] {
			continue
		}
		seen[strings.ToLower(addr)] = true
		out = append(out, addr)
	}
	return out, nil
}

func sanitizeMailbox(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("address contains CR or LF")
	}
	parsed, err := mail.ParseAddress(raw)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(parsed.Address, "\r\n") {
		return "", fmt.Errorf("address contains CR or LF")
	}
	return parsed.Address, nil
}

func emailBody(ev Event) string {
	var b strings.Builder
	b.WriteString(ev.Summary)
	b.WriteString("\r\n\r\nHost: ")
	b.WriteString(ev.Hostname)
	b.WriteString("\r\nEvent: ")
	b.WriteString(ev.Kind)
	if ev.From != "" || ev.To != "" {
		b.WriteString("\r\nRoute: ")
		b.WriteString(strings.TrimSpace(ev.From + " → " + ev.To))
	}
	if ev.Iface != "" {
		b.WriteString("\r\nInterface: ")
		b.WriteString(ev.Iface)
	}
	if ev.Reason != "" {
		b.WriteString("\r\nReason: ")
		b.WriteString(ev.Reason)
	}
	b.WriteString("\r\nTime: ")
	b.WriteString(ev.Timestamp.UTC().Format(time.RFC3339))
	b.WriteString("\r\n")
	return b.String()
}

func emailMessage(from string, to []string, subject, body string) string {
	var b strings.Builder
	b.WriteString("From: ")
	b.WriteString(sanitizeHeader(from))
	b.WriteString("\r\nTo: ")
	b.WriteString(sanitizeHeader(strings.Join(to, ", ")))
	b.WriteString("\r\nSubject: ")
	b.WriteString(sanitizeHeader(subject))
	b.WriteString("\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n")
	b.WriteString(body)
	return b.String()
}

func sanitizeHeader(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return v
}
