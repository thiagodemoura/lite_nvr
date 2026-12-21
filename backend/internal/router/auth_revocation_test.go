package router

import (
	"litenvr/internal/config"
	"litenvr/internal/services"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// Whoever leaves the e-mail list loses their session and the tokens they created, at once.
func TestRemovedEmailLosesSession(t *testing.T) {
	h, cfg, _ := testServer(t, true) // list: alice@example.com
	if rec := do(h, http.MethodGet, "/api/info", withCookie(goodSession(cfg, "alice@example.com", "google"))); rec.Code != http.StatusOK {
		t.Fatalf("listed user got %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/info", withCookie(goodSession(cfg, "mallory@example.com", "google"))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("user no longer on the list got %d, want 401", rec.Code)
	}
}

func TestGoogleCookieRejectedWhenGoogleDisabled(t *testing.T) {
	h, cfg, _ := testServer(t, false)
	if rec := do(h, http.MethodGet, "/api/info", withCookie(goodSession(cfg, "alice@example.com", "google"))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("google cookie with google off got %d, want 401", rec.Code)
	}
}

func TestTokenOfRemovedGoogleUserRejected(t *testing.T) {
	h, _, store := testServer(t, true)
	admin, _, _ := store.CreateToken("a", "admin", nil)
	listed, _, _ := store.CreateToken("b", "alice@example.com", nil)
	removed, _, _ := store.CreateToken("c", "mallory@example.com", nil)
	for name, tc := range map[string]struct {
		token string
		want  int
	}{"admin-made": {admin, 200}, "listed user": {listed, 200}, "removed user": {removed, 401}} {
		if rec := do(h, http.MethodGet, "/api/info", withBearer(tc.token)); rec.Code != tc.want {
			t.Fatalf("%s token got %d, want %d", name, rec.Code, tc.want)
		}
	}
	h2, _, store2 := testServer(t, false) // Google off: tokens created by a Google e-mail stop working
	byGoogle, _, _ := store2.CreateToken("d", "alice@example.com", nil)
	if rec := do(h2, http.MethodGet, "/api/info", withBearer(byGoogle)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token made by a google user with google off got %d, want 401", rec.Code)
	}
}

func TestAdminSessionDiesWhenPasswordChanges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mk := func(password string) http.Handler {
		return newServer(&config.Config{Auth: &config.AuthConfig{User: "admin", Password: password, SessionKey: string(testKey)}}, nil, nil, tokenStore(t))
	}
	oldServer, newServer2 := mk("old-password"), mk("new-password")
	rec := doJSON(oldServer, http.MethodPost, "/auth/admin", `{"user":"admin","password":"old-password"}`, nil)
	c := cookieFrom(rec)
	if c == nil {
		t.Fatalf("login failed: %d", rec.Code)
	}
	if rec := do(oldServer, http.MethodGet, "/api/info", withCookie(c.Value)); rec.Code != http.StatusOK {
		t.Fatalf("session on the same password got %d", rec.Code)
	}
	if rec := do(newServer2, http.MethodGet, "/api/info", withCookie(c.Value)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("admin session survived a password change: %d", rec.Code)
	}
}

func TestGoogleCookieCannotPassAsAdmin(t *testing.T) {
	h, cfg, _ := testServer(t, true)
	forged := services.NewSession([]byte(cfg.Auth.SessionKey), "admin", "admin", time.Now().Add(time.Hour)) // signed only with the base key
	if rec := do(h, http.MethodGet, "/api/info", withCookie(forged)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("admin cookie signed with the base key got %d, want 401", rec.Code)
	}
}

// A failure on Google's side must not look like "account not on the list", and the browser needs a page, not JSON.
func TestGoogleCallbackExchangeFailureIsNotReportedAsDenied(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	l := startLogin(t, h, f)
	f.challenge = "something-else" // the token endpoint refuses the exchange
	rec := callback(h, l.state, l.cookie)
	body := rec.Body.String()
	if rec.Code != http.StatusBadGateway || strings.Contains(body, "não está na lista") || !strings.Contains(body, "usuário e senha") ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || cookieFrom(rec) != nil {
		t.Fatalf("exchange failure: %d %q %s", rec.Code, rec.Header().Get("Content-Type"), body)
	}
}

func TestGoogleProviderDownShowsAPageNotJSON(t *testing.T) {
	f := newFakeOIDC(t)
	h, _ := googleServer(t, f)
	f.srv.Close()
	rec := do(h, http.MethodGet, "/auth/google/login", nil)
	if rec.Code != http.StatusBadGateway || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(rec.Body.String(), "usuário e senha") {
		t.Fatalf("provider down: %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}
