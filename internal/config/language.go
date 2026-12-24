package config

import "strings"

// WebLanguage is one supported dashboard language.
type WebLanguage struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// WebLanguages is the ordered list shown by the CLI and dashboard.
func WebLanguages() []WebLanguage {
	return []WebLanguage{
		{Code: "en", Name: "English", Dir: "ltr"},
		{Code: "he", Name: "עברית", Dir: "rtl"},
		{Code: "ar", Name: "العربية", Dir: "rtl"},
		{Code: "ru", Name: "Русский", Dir: "ltr"},
		{Code: "es", Name: "Español", Dir: "ltr"},
		{Code: "pt", Name: "Português", Dir: "ltr"},
		{Code: "fr", Name: "Français", Dir: "ltr"},
		{Code: "de", Name: "Deutsch", Dir: "ltr"},
		{Code: "zh", Name: "中文", Dir: "ltr"},
	}
}

// ValidWebLanguage reports whether code is a supported dashboard language.
func ValidWebLanguage(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "en", "he", "ar", "ru", "es", "pt", "fr", "de", "zh":
		return true
	default:
		return false
	}
}

// NormalizeWebLanguage maps empty / auto / regional tags onto a stored value.
// Unknown values are left unchanged so Validate can reject them.
func NormalizeWebLanguage(code string) string {
	raw := strings.ToLower(strings.TrimSpace(code))
	raw = strings.ReplaceAll(raw, "_", "-")
	if raw == "" || raw == "auto" {
		return ""
	}
	if i := strings.IndexByte(raw, '-'); i > 0 {
		raw = raw[:i]
	}
	return raw
}

func (c *Config) NormalizeWebLanguage() {
	c.Web.Language = NormalizeWebLanguage(c.Web.Language)
}
