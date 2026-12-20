package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const goodGoogle = `{"client_id":"${GOOGLE_CLIENT_ID}","client_secret":"${GOOGLE_CLIENT_SECRET}",
	"redirect_url":"https://nvr.example/login/oauth2/code/google","allowed_emails":["a@example.com"]}`

func TestLoadConfigExpandsGoogleSecrets(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "the-id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "the-secret")
	t.Setenv("SESSION_KEY", "0123456789abcdef0123")

	cfg, err := loadConfig(writeConfig(t, `{"auth":{"user":"admin","password":"pw","session_key":"${SESSION_KEY}","google":`+goodGoogle+`}}`))
	if err != nil {
		t.Fatal(err)
	}
	g := cfg.Auth.Google
	if g == nil || g.ClientID != "the-id" || g.ClientSecret != "the-secret" || cfg.Auth.SessionKey != "0123456789abcdef0123" {
		t.Fatalf("secrets not expanded: %+v session=%q", g, cfg.Auth.SessionKey)
	}
}

func TestLoadConfigDisablesBrokenGoogle(t *testing.T) {
	t.Setenv("GOOGLE_CLIENT_ID", "the-id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "the-secret")
	longKey := `"session_key":"0123456789abcdef0123"`
	cases := map[string]string{
		"missing client id":    `"google":{"client_secret":"s","redirect_url":"https://x/cb","allowed_emails":["a@b.c"]},` + longKey,
		"missing secret":       `"google":{"client_id":"i","redirect_url":"https://x/cb","allowed_emails":["a@b.c"]},` + longKey,
		"unset env for secret": `"google":{"client_id":"i","client_secret":"${NOT_SET_ANYWHERE}","redirect_url":"https://x/cb","allowed_emails":["a@b.c"]},` + longKey,
		"missing redirect":     `"google":{"client_id":"i","client_secret":"s","allowed_emails":["a@b.c"]},` + longKey,
		"empty allowlist":      `"google":{"client_id":"i","client_secret":"s","redirect_url":"https://x/cb","allowed_emails":[]},` + longKey,
		"short session key":    `"google":{"client_id":"i","client_secret":"s","redirect_url":"https://x/cb","allowed_emails":["a@b.c"]},"session_key":"short"`,
	}
	for name, auth := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, err := loadConfig(writeConfig(t, `{"auth":{"user":"admin","password":"pw",`+auth+`}}`))
			if err != nil {
				t.Fatalf("a broken google block must not stop startup: %v", err)
			}
			if cfg.Auth == nil || cfg.Auth.Google != nil || cfg.Auth.User != "admin" || cfg.Auth.Password != "pw" {
				t.Fatalf("google not switched off with admin kept: %+v", cfg.Auth)
			}
			if len(cfg.Auth.SessionKey) < 16 {
				t.Fatalf("no usable session key: %q", cfg.Auth.SessionKey)
			}
		})
	}
}

func TestLoadConfigGeneratesSessionKeyWhenMissing(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, `{"auth":{"user":"admin","password":"pw"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Auth.SessionKey) < 32 {
		t.Fatalf("generated session key too short: %d", len(cfg.Auth.SessionKey))
	}
	other, _ := loadConfig(writeConfig(t, `{"auth":{"user":"admin","password":"pw"}}`))
	if strings.Compare(cfg.Auth.SessionKey, other.Auth.SessionKey) == 0 {
		t.Fatal("generated session keys are not random")
	}
}
