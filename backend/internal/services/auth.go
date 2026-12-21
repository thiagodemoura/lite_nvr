package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"net/http"
	"strings"
	"time"
)

const (
	SessionCookie = "litenvr_session"
	sessionTTL    = 7 * 24 * time.Hour
)

// principal is who made the request. Method: "admin" (username/password), "google" or "token".
type Principal struct {
	Method  string
	Email   string
	Session bool // signed in through a session cookie (the UI shows "Sign out")
}

type principalKey struct{}

func PrincipalOf(r *http.Request) (Principal, bool) {
	p, ok := r.Context().Value(principalKey{}).(Principal)
	return p, ok
}

type Authenticator struct {
	cfg   *config.AuthConfig
	store *models.Store
	Key   []byte
	now   func() time.Time
}

func NewAuthenticator(cfg *config.AuthConfig, store *models.Store) *Authenticator {
	a := &Authenticator{cfg: cfg, store: store, now: time.Now}
	if cfg != nil {
		a.Key = []byte(cfg.SessionKey)
	}
	return a
}

func (a *Authenticator) GoogleEnabled() bool { return a.cfg != nil && a.cfg.Google != nil }

// emailAllowed applies on every request (not only at sign-in): whoever leaves the list, or loses Google, loses access immediately.
func (a *Authenticator) emailAllowed(email string) bool {
	return a.GoogleEnabled() && emailInList(a.cfg.Google.AllowedEmails, email)
}

func emailInList(list []string, email string) bool {
	for _, e := range list {
		if strings.EqualFold(strings.TrimSpace(e), strings.TrimSpace(email)) {
			return true
		}
	}
	return false
}

// sessionKeyFor: administrator sessions are signed with a key that includes the current password,
// so changing the password drops the old sessions. Google sessions use the base key.
func (a *Authenticator) SessionKeyFor(method string) []byte {
	if method != "admin" || a.cfg == nil {
		return a.Key
	}
	mac := hmac.New(sha256.New, a.Key)
	mac.Write([]byte("admin|" + a.cfg.Password))
	return mac.Sum(nil)
}

// Authenticate tries, in this order: token (Bearer), session cookie, Basic.
// viaCookie says whether the session came from the cookie (the browser sends it by itself, so it needs more CSRF care).
func (a *Authenticator) Authenticate(r *http.Request) (p Principal, viaCookie bool, ok bool) {
	if a.cfg == nil {
		return Principal{Method: "none"}, false, true
	}
	if token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); found && a.store != nil {
		// a token is valid while whoever created it still has access: the administrator, or an e-mail still on the list
		if rec, ok := a.store.LookupToken(strings.TrimSpace(token), a.now()); ok &&
			(rec.CreatedBy == "admin" || a.emailAllowed(rec.CreatedBy)) {
			return Principal{Method: "token"}, false, true
		}
	}
	if c, err := r.Cookie(SessionCookie); err == nil {
		if claims, ok := readSession(a.Key, c.Value, a.now()); ok && claims.Method == "google" && a.emailAllowed(claims.Sub) {
			return Principal{Method: "google", Email: claims.Sub, Session: true}, true, true
		}
		if claims, ok := readSession(a.SessionKeyFor("admin"), c.Value, a.now()); ok && claims.Method == "admin" {
			return Principal{Method: "admin", Session: true}, true, true
		}
	}
	if u, pw, ok := r.BasicAuth(); ok &&
		subtle.ConstantTimeCompare([]byte(u), []byte(a.cfg.User)) == 1 &&
		subtle.ConstantTimeCompare([]byte(pw), []byte(a.cfg.Password)) == 1 {
		return Principal{Method: "admin"}, false, true
	}
	return Principal{}, false, false
}

func IsHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (a *Authenticator) SetSessionCookie(w http.ResponseWriter, r *http.Request, sub, method string) {
	exp := a.now().Add(sessionTTL)
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: NewSession(a.SessionKeyFor(method), sub, method, exp), Path: "/",
		Expires: exp, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: IsHTTPS(r),
	})
}

func (a *Authenticator) ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: IsHTTPS(r),
	})
}

// needsLogin says whether the path requires credentials. The UI shell (HTML and assets) is open
// when Google sign-in is on, so the login screen can load; nothing in it is secret.
func (a *Authenticator) NeedsLogin(path string) bool {
	if a.cfg == nil || path == "/healthz" || strings.HasPrefix(path, "/auth/") || strings.HasPrefix(path, "/login/oauth2/") {
		return false
	}
	if a.GoogleEnabled() {
		for _, p := range []string{"/api/", "/media/", "/docs", "/openapi.yaml"} {
			if strings.HasPrefix(path, p) {
				return true
			}
		}
		return false
	}
	return true
}

func WithPrincipal(r *http.Request, p Principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p))
}
