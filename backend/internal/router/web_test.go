package router

import (
	"encoding/json"
	"fmt"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestGinHandlerSetsPathValues(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	defer gin.SetMode(oldMode)

	router := gin.New()
	router.GET("/cameras/:name/:flag", ginHandler(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s:%s", r.PathValue("name"), r.PathValue("flag"))
	}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/cameras/front/record", nil))

	if recorder.Code != http.StatusOK || recorder.Body.String() != "front:record" {
		t.Fatalf("got status %d and body %q, want 200 and %q", recorder.Code, recorder.Body.String(), "front:record")
	}
}

func TestServerGinMiddleware(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	defer gin.SetMode(oldMode)

	handler := newServer(&config.Config{Auth: &config.AuthConfig{User: "admin", Password: "secret"}}, nil, nil, nil)

	tests := []struct {
		name       string
		method     string
		path       string
		user       string
		password   string
		content    string
		wantStatus int
		wantBody   string
	}{
		{name: "health bypasses auth", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK, wantBody: "ok"},
		{name: "api requires basic auth", method: http.MethodGet, path: "/api/info", wantStatus: http.StatusUnauthorized},
		{name: "authorized api works", method: http.MethodGet, path: "/api/info", user: "admin", password: "secret", wantStatus: http.StatusOK},
		{name: "commands require json", method: http.MethodPost, path: "/api/cameras", user: "admin", password: "secret", wantStatus: http.StatusUnsupportedMediaType},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.user != "" {
				request.SetBasicAuth(tt.user, tt.password)
			}
			if tt.content != "" {
				request.Header.Set("Content-Type", tt.content)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d; body: %s", recorder.Code, tt.wantStatus, recorder.Body.String())
			}
			if tt.wantBody != "" && recorder.Body.String() != tt.wantBody {
				t.Fatalf("got body %q, want %q", recorder.Body.String(), tt.wantBody)
			}
		})
	}
}

func testServer(t *testing.T, withGoogle bool) (http.Handler, *config.Config, *models.Store) {
	t.Helper()
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })
	cfg := &config.Config{Auth: &config.AuthConfig{User: "admin", Password: "secret", SessionKey: string(testKey)}}
	if withGoogle {
		cfg.Auth.Google = &config.GoogleConfig{ClientID: "id", ClientSecret: "s", RedirectURL: "https://x/login/oauth2/code/google", AllowedEmails: []string{"alice@example.com"}}
	}
	store := tokenStore(t)
	return newServer(cfg, nil, nil, store), cfg, store
}

func do(h http.Handler, method, path string, mod func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if mod != nil {
		mod(r)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func withCookie(value string) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: services.SessionCookie, Value: value}) }
}

func withBearer(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

func goodSession(cfg *config.Config, email, method string) string {
	key := services.NewAuthenticator(cfg.Auth, nil).SessionKeyFor(method)
	return services.NewSession(key, email, method, time.Now().Add(time.Hour))
}

func TestBearerTokenAuthenticates(t *testing.T) {
	h, _, store := testServer(t, false)
	plain, _, _ := store.CreateToken("ha", "admin", nil)

	if rec := do(h, http.MethodGet, "/api/info", withBearer(plain)); rec.Code != http.StatusOK {
		t.Fatalf("valid token got %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/info", withBearer(plain+"x")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token got %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/info", withBearer("")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("empty bearer got %d", rec.Code)
	}
}

func TestExpiredTokenRejected(t *testing.T) {
	h, _, store := testServer(t, false)
	past := time.Now().Add(-time.Minute)
	plain, _, _ := store.CreateToken("old", "admin", &past)

	if rec := do(h, http.MethodGet, "/api/info", withBearer(plain)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired token got %d", rec.Code)
	}
}

func TestSessionCookieAuthenticates(t *testing.T) {
	h, cfg, _ := testServer(t, true)
	if rec := do(h, http.MethodGet, "/api/info", withCookie(goodSession(cfg, "alice@example.com", "google"))); rec.Code != http.StatusOK {
		t.Fatalf("valid cookie got %d", rec.Code)
	}
}

func TestTamperedCookieRejected(t *testing.T) {
	h, cfg, _ := testServer(t, true)
	v := goodSession(cfg, "alice@example.com", "google")
	bad := v[:len(v)-2] + "AA"
	if rec := do(h, http.MethodGet, "/api/info", withCookie(bad)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered cookie got %d", rec.Code)
	}
}

func TestCookieFromOtherKeyRejected(t *testing.T) {
	h, _, _ := testServer(t, true)
	v := services.NewSession([]byte("some-other-key-0123456789abcdef"), "alice@example.com", "google", time.Now().Add(time.Hour))
	if rec := do(h, http.MethodGet, "/api/info", withCookie(v)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("foreign cookie got %d", rec.Code)
	}
}

func TestExpiredCookieRejected(t *testing.T) {
	h, cfg, _ := testServer(t, true)
	v := services.NewSession([]byte(cfg.Auth.SessionKey), "alice@example.com", "google", time.Now().Add(-time.Minute))
	if rec := do(h, http.MethodGet, "/api/info", withCookie(v)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired cookie got %d", rec.Code)
	}
}

func TestBasicStillWorks(t *testing.T) {
	for _, google := range []bool{false, true} {
		h, _, _ := testServer(t, google)
		rec := do(h, http.MethodGet, "/api/info", func(r *http.Request) { r.SetBasicAuth("admin", "secret") })
		if rec.Code != http.StatusOK {
			t.Fatalf("basic auth (google=%v) got %d", google, rec.Code)
		}
	}
}

// The server never asks the browser for Basic credentials: the browser would cache them
// and keep sending them, which hides the "Sign out" button. Sign-in is the login form.
func TestNeverChallengesWithBasic(t *testing.T) {
	for _, google := range []bool{false, true} {
		h, _, _ := testServer(t, google)
		rec := do(h, http.MethodGet, "/api/info", nil)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "" {
			t.Fatalf("google=%v: %d %q", google, rec.Code, rec.Header().Get("WWW-Authenticate"))
		}
	}
}

// The UI shell is open whenever sign-in is on, so the login form can load; the API stays closed.
func TestStaticShellOpenWhenAuthIsOn(t *testing.T) {
	for _, google := range []bool{false, true} {
		h, _, _ := testServer(t, google)
		if rec := do(h, http.MethodGet, "/", nil); rec.Code != http.StatusOK {
			t.Fatalf("shell (google=%v) got %d", google, rec.Code)
		}
		for _, path := range []string{"/api/status", "/media/x/y.mp4", "/docs", "/openapi.yaml"} {
			if rec := do(h, http.MethodGet, path, nil); rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s (google=%v) got %d, want 401", path, google, rec.Code)
			}
		}
	}
}

// Scripts and the Home Assistant integration can still send Basic in the Authorization header.
func TestBasicHeaderStillAccepted(t *testing.T) {
	h, _, _ := testServer(t, false)
	rec := do(h, http.MethodGet, "/api/info", func(r *http.Request) { r.SetBasicAuth("admin", "secret") })
	if rec.Code != http.StatusOK {
		t.Fatalf("basic header got %d", rec.Code)
	}
}

func TestCookieDeleteRequiresJSONContentType(t *testing.T) {
	h, cfg, _ := testServer(t, true)
	cookie := withCookie(goodSession(cfg, "alice@example.com", "google"))
	if rec := do(h, http.MethodDelete, "/api/cameras/x", cookie); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("cookie DELETE without JSON got %d, want 415", rec.Code)
	}
	rec := do(h, http.MethodDelete, "/api/cameras/x", func(r *http.Request) {
		cookie(r)
		r.Header.Set("Content-Type", "application/json")
	})
	if rec.Code == http.StatusUnsupportedMediaType || rec.Code == http.StatusUnauthorized {
		t.Fatalf("cookie DELETE with JSON got %d", rec.Code)
	}
}

func TestBasicDeleteUnchanged(t *testing.T) {
	h, _, _ := testServer(t, false)
	rec := do(h, http.MethodDelete, "/api/cameras/x", func(r *http.Request) { r.SetBasicAuth("admin", "secret") })
	if rec.Code == http.StatusUnsupportedMediaType || rec.Code == http.StatusUnauthorized {
		t.Fatalf("basic DELETE got %d", rec.Code)
	}
}

func TestAuthDisabledStaysOpen(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newServer(&config.Config{}, nil, nil, tokenStore(t))
	if rec := do(h, http.MethodGet, "/api/info", nil); rec.Code != http.StatusOK {
		t.Fatalf("open server got %d", rec.Code)
	}
	var me map[string]string
	rec := do(h, http.MethodGet, "/api/auth/me", nil)
	json.Unmarshal(rec.Body.Bytes(), &me)
	if rec.Code != http.StatusOK || me["method"] != "none" {
		t.Fatalf("me on open server: %d %v", rec.Code, me)
	}
}

func TestMeReportsMethod(t *testing.T) {
	h, cfg, store := testServer(t, true)
	plain, _, _ := store.CreateToken("ha", "admin", nil)
	cases := []struct {
		name, method, email, session string
		mod                          func(*http.Request)
	}{
		{"basic", "admin", "", "false", func(r *http.Request) { r.SetBasicAuth("admin", "secret") }},
		{"google cookie", "google", "alice@example.com", "true", withCookie(goodSession(cfg, "alice@example.com", "google"))},
		{"admin cookie", "admin", "", "true", withCookie(goodSession(cfg, "admin", "admin"))},
		{"token", "token", "", "false", withBearer(plain)},
	}
	for _, c := range cases {
		var me map[string]string
		rec := do(h, http.MethodGet, "/api/auth/me", c.mod)
		json.Unmarshal(rec.Body.Bytes(), &me)
		if rec.Code != http.StatusOK || me["method"] != c.method || me["email"] != c.email || me["session"] != c.session {
			t.Fatalf("%s: got %d %v", c.name, rec.Code, me)
		}
	}
	if rec := do(h, http.MethodGet, "/api/auth/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me without credentials got %d", rec.Code)
	}
}

func TestMethodsEndpointIsOpen(t *testing.T) {
	for _, google := range []bool{false, true} {
		h, _, _ := testServer(t, google)
		var m map[string]bool
		rec := do(h, http.MethodGet, "/auth/methods", nil)
		json.Unmarshal(rec.Body.Bytes(), &m)
		if rec.Code != http.StatusOK || m["google"] != google {
			t.Fatalf("methods (google=%v): %d %v", google, rec.Code, m)
		}
	}
}
