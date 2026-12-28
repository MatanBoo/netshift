package config

import (
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var sensitiveKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key|user[_-]?key|webhook|authorization|auth[_-]?header|private[_-]?key)`)

// RedactYAML returns a copy of a config document with secrets replaced.
func RedactYAML(data []byte) []byte {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return []byte(RedactText(string(data)))
	}
	redactNode(&doc, "")
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return []byte(RedactText(string(data)))
	}
	return out
}

func redactNode(n *yaml.Node, key string) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, c := range n.Content {
			redactNode(c, key)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			v := n.Content[i+1]
			if isSensitiveKey(k) {
				redactValue(v)
				continue
			}
			if strings.EqualFold(k, "headers") && v.Kind == yaml.MappingNode {
				for j := 0; j+1 < len(v.Content); j += 2 {
					redactValue(v.Content[j+1])
				}
				continue
			}
			redactNode(v, k)
		}
	case yaml.ScalarNode:
		if isSensitiveKey(key) && strings.TrimSpace(n.Value) != "" {
			n.Value = MaskedSecret
			n.Tag = "!!str"
		}
		if n.Tag == "!!str" && n.Value != MaskedSecret {
			n.Value = RedactText(n.Value)
		}
	}
}

func redactValue(n *yaml.Node) {
	if n == nil {
		return
	}
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				redactValue(n.Content[i+1])
			}
			return
		}
		for _, c := range n.Content {
			redactValue(c)
		}
		return
	}
	if strings.TrimSpace(n.Value) == "" {
		return
	}
	n.Kind = yaml.ScalarNode
	n.Tag = "!!str"
	n.Value = MaskedSecret
	n.Content = nil
}

func isSensitiveKey(key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	switch strings.ToLower(key) {
	case "password", "passwd", "token", "bot_token", "api_token", "app_token",
		"user_key", "webhook_url", "url", "secret", "password_hash", "authorization", "topic":
		return true
	}
	return sensitiveKey.MatchString(key)
}

var (
	secretAssign = regexp.MustCompile(`(?i)((?:password|passwd|password[_-]?hash|token|secret|api[_-]?key|webhook)[=:]\s*)([^\s]+)`)
	authHeader   = regexp.MustCompile(`(?i)(authorization[=:]\s*)([^\r\n]+)`)
	bearerToken  = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._\-+=/]+`)
	urlWithCreds = regexp.MustCompile(`(?i)https?://[^\s]+`)
	jsonSecret   = regexp.MustCompile(`(?i)("[a-z_]*(?:password|passwd|password_hash|token|secret|api_key|user_key|webhook_url|topic)"\s*:\s*)"(?:[^"\\]|\\.)*"`)
	telegramBot  = regexp.MustCompile(`(?i)(api\.telegram\.org/bot)[0-9]+:[A-Za-z0-9_\-]+`)
	urlUserInfo  = regexp.MustCompile(`(?i)([a-z][a-z0-9+.\-]*://)[^/\s"'@]+@`)
)

// RedactText masks secrets in free-form logs and diagnostic output.
func RedactText(s string) string {
	s = jsonSecret.ReplaceAllString(s, `${1}"`+MaskedSecret+`"`)
	s = telegramBot.ReplaceAllString(s, `${1}`+MaskedSecret)
	s = urlUserInfo.ReplaceAllString(s, `${1}`+MaskedSecret+`@`)
	s = bearerToken.ReplaceAllString(s, `${1}`+MaskedSecret)
	s = authHeader.ReplaceAllString(s, `${1}`+MaskedSecret)
	s = secretAssign.ReplaceAllString(s, `${1}`+MaskedSecret)
	s = urlWithCreds.ReplaceAllStringFunc(s, func(u string) string {
		lower := strings.ToLower(u)
		if strings.Contains(lower, "webhook") || strings.Contains(lower, "hooks.") ||
			strings.Contains(lower, "discord.com/api") || strings.Contains(lower, "hooks.slack.com") {
			return MaskedSecret
		}
		return u
	})
	return s
}
