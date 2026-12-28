package config

import (
	"strings"
	"testing"
)

func TestRedactYAMLMasksSecrets(t *testing.T) {
	in := []byte(`
web:
  password: hunter2
  token: abcdef
notifications:
  discord:
    webhook_url: https://discord.com/api/webhooks/secret
  telegram:
    bot_token: 123:xyz
  webhook:
    url: https://example.invalid/hook
    headers:
      Authorization: Bearer super-secret
  email:
    password: smtp-pass
`)
	out := string(RedactYAML(in))
	for _, secret := range []string{"hunter2", "abcdef", "discord.com/api/webhooks/secret", "123:xyz", "super-secret", "smtp-pass", "example.invalid/hook"} {
		if strings.Contains(out, secret) {
			t.Fatalf("secret %q leaked in:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, MaskedSecret) {
		t.Fatalf("expected masked secrets, got:\n%s", out)
	}
}

func TestRedactTextMasksAssignments(t *testing.T) {
	got := RedactText("password=hunter2 Authorization: Bearer abc.def webhook https://discord.com/api/webhooks/xyz")
	if strings.Contains(got, "hunter2") || strings.Contains(got, "abc.def") || strings.Contains(got, "webhooks/xyz") {
		t.Fatalf("leaked secrets: %s", got)
	}
}

func TestPendingApplyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := PendingApplyPath(dir + "/state.json")
	want := PendingApply{Pending: true, TimeoutSeconds: 60, ConfigPath: "/tmp/c.yaml", PreviousYAML: "old", AppliedYAML: "new"}
	if err := SavePendingApply(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPendingApply(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Pending || got.PreviousYAML != "old" || got.AppliedYAML != "new" {
		t.Fatalf("got=%+v", got)
	}
	if err := ClearPendingApply(path); err != nil {
		t.Fatal(err)
	}
	got, err = LoadPendingApply(path)
	if err != nil || got.Pending {
		t.Fatalf("cleared pending=%+v err=%v", got, err)
	}
}
