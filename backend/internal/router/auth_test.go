package router

import (
	"encoding/json"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func doJSON(h http.Handler, method, path, body string, mod func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if mod != nil {
		mod(r)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func basicAdmin(r *http.Request) { r.SetBasicAuth("admin", "secret") }

func cookieFrom(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == services.SessionCookie {
			return c
		}
	}
	return nil
}

func TestAdminLoginSetsCookie(t *testing.T) {
	h, _, _ := testServer(t, true)
	rec := doJSON(h, http.MethodPost, "/auth/admin", `{"user":"admin","password":"secret"}`, nil)
	c := cookieFrom(rec)
	if rec.Code != http.StatusNoContent || c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("login: %d cookie=%+v", rec.Code, c)
	}
	if rec := do(h, http.MethodGet, "/api/info", withCookie(c.Value)); rec.Code != http.StatusOK {
		t.Fatalf("cookie from login got %d", rec.Code)
	}
}

func TestAdminLoginWrongPassword(t *testing.T) {
	h, _, _ := testServer(t, true)
	for _, body := range []string{`{"user":"admin","password":"nope"}`, `{"user":"root","password":"secret"}`, `{}`, `not json`} {
		rec := doJSON(h, http.MethodPost, "/auth/admin", body, nil)
		if rec.Code != http.StatusUnauthorized || cookieFrom(rec) != nil {
			t.Fatalf("body %q: %d cookie=%v", body, rec.Code, cookieFrom(rec))
		}
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	h, cfg, _ := testServer(t, true)
	rec := doJSON(h, http.MethodPost, "/auth/logout", `{}`, withCookie(goodSession(cfg, "alice@example.com", "google")))
	c := cookieFrom(rec)
	if rec.Code != http.StatusNoContent || c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout: %d cookie=%+v", rec.Code, c)
	}
}

func TestCreateListDeleteToken(t *testing.T) {
	h, _, _ := testServer(t, false)
	rec := doJSON(h, http.MethodPost, "/api/tokens", `{"name":"home assistant"}`, basicAdmin)
	var created struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
		Name  string `json:"name"`
	}
	json.Unmarshal(rec.Body.Bytes(), &created)
	if rec.Code != http.StatusCreated || !strings.HasPrefix(created.Token, models.TokenPrefix) || created.Name != "home assistant" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(h, http.MethodGet, "/api/info", withBearer(created.Token)); rec.Code != http.StatusOK {
		t.Fatalf("new token got %d", rec.Code)
	}
	list := doJSON(h, http.MethodGet, "/api/tokens", "", basicAdmin)
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), created.Token) || !strings.Contains(list.Body.String(), "home assistant") {
		t.Fatalf("list: %d %s", list.Code, list.Body.String())
	}
	if rec := doJSON(h, http.MethodDelete, "/api/tokens/"+itoa(created.ID), "", basicAdmin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/info", withBearer(created.Token)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token got %d", rec.Code)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestTokenCannotManageTokens(t *testing.T) {
	h, _, store := testServer(t, false)
	plain, rec, _ := store.CreateToken("ha", "admin", nil)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/tokens", ""},
		{http.MethodPost, "/api/tokens", `{"name":"x"}`},
		{http.MethodDelete, "/api/tokens/" + itoa(rec.ID), ""},
	} {
		if r := doJSON(h, c.method, c.path, c.body, withBearer(plain)); r.Code != http.StatusForbidden {
			t.Fatalf("%s %s with token got %d, want 403", c.method, c.path, r.Code)
		}
	}
}

func TestTokenNameValidation(t *testing.T) {
	h, _, _ := testServer(t, false)
	for _, body := range []string{
		`{"name":""}`, `{"name":"   "}`, `{"name":"` + strings.Repeat("a", 65) + `"}`,
		`{"name":"x","expires_in_days":0}`, `{"name":"x","expires_in_days":5000}`, `not json`,
	} {
		if rec := doJSON(h, http.MethodPost, "/api/tokens", body, basicAdmin); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q got %d, want 400", body, rec.Code)
		}
	}
	if rec := doJSON(h, http.MethodPost, "/api/tokens", `{"name":"x","expires_in_days":30}`, basicAdmin); rec.Code != http.StatusCreated {
		t.Fatalf("valid expiry got %d", rec.Code)
	}
}

func TestTokensWhenAuthDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newServer(&config.Config{}, nil, nil, tokenStore(t))
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/tokens", ""},
		{http.MethodPost, "/api/tokens", `{"name":"x"}`},
		{http.MethodDelete, "/api/tokens/1", ""},
	} {
		if rec := doJSON(h, c.method, c.path, c.body, nil); rec.Code != http.StatusConflict {
			t.Fatalf("%s %s with auth disabled got %d, want 409", c.method, c.path, rec.Code)
		}
	}
}

func TestDeleteUnknownToken(t *testing.T) {
	h, _, _ := testServer(t, false)
	if rec := doJSON(h, http.MethodDelete, "/api/tokens/999", "", basicAdmin); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", rec.Code)
	}
	if rec := doJSON(h, http.MethodDelete, "/api/tokens/abc", "", basicAdmin); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id got %d, want 400", rec.Code)
	}
}
