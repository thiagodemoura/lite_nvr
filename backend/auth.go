package main

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"
)

const (
	sessionCookie = "litenvr_session"
	sessionTTL    = 7 * 24 * time.Hour
)

// principal é quem fez o pedido. Method: "admin" (usuário/senha), "google" ou "token".
type principal struct {
	Method string
	Email  string
}

type principalKey struct{}

func principalOf(r *http.Request) (principal, bool) {
	p, ok := r.Context().Value(principalKey{}).(principal)
	return p, ok
}

type authenticator struct {
	cfg   *AuthConfig
	store *Store
	key   []byte
	now   func() time.Time
}

func newAuthenticator(cfg *AuthConfig, store *Store) *authenticator {
	a := &authenticator{cfg: cfg, store: store, now: time.Now}
	if cfg != nil {
		a.key = []byte(cfg.SessionKey)
	}
	return a
}

func (a *authenticator) googleEnabled() bool { return a.cfg != nil && a.cfg.Google != nil }

// Authenticate tenta, nesta ordem: token (Bearer), cookie de sessão, Basic.
// viaCookie diz se a sessão veio do cookie (o navegador o envia sozinho, então exige mais cuidado com CSRF).
func (a *authenticator) Authenticate(r *http.Request) (p principal, viaCookie bool, ok bool) {
	if a.cfg == nil {
		return principal{Method: "none"}, false, true
	}
	if token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); found && a.store != nil {
		if _, ok := a.store.LookupToken(strings.TrimSpace(token), a.now()); ok {
			return principal{Method: "token"}, false, true
		}
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		if claims, ok := readSession(a.key, c.Value, a.now()); ok {
			p := principal{Method: claims.Method}
			if claims.Method == "google" {
				p.Email = claims.Sub
			}
			return p, true, true
		}
	}
	if u, pw, ok := r.BasicAuth(); ok &&
		subtle.ConstantTimeCompare([]byte(u), []byte(a.cfg.User)) == 1 &&
		subtle.ConstantTimeCompare([]byte(pw), []byte(a.cfg.Password)) == 1 {
		return principal{Method: "admin"}, false, true
	}
	return principal{}, false, false
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (a *authenticator) setSessionCookie(w http.ResponseWriter, r *http.Request, sub, method string) {
	exp := a.now().Add(sessionTTL)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: newSession(a.key, sub, method, exp), Path: "/",
		Expires: exp, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

func (a *authenticator) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

// needsLogin diz se o caminho exige credenciais. A casca da interface (HTML e assets) fica aberta
// quando o login com Google está ligado, para a tela de login carregar; nada nela é secreto.
func (a *authenticator) needsLogin(path string) bool {
	if a.cfg == nil || path == "/healthz" || strings.HasPrefix(path, "/auth/") || strings.HasPrefix(path, "/login/oauth2/") {
		return false
	}
	if a.googleEnabled() {
		for _, p := range []string{"/api/", "/media/", "/docs", "/openapi.yaml"} {
			if strings.HasPrefix(path, p) {
				return true
			}
		}
		return false
	}
	return true
}

func withPrincipal(r *http.Request, p principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p))
}

func (s *server) authMethods(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"google": s.auth.googleEnabled()})
}

func (s *server) authMe(w http.ResponseWriter, r *http.Request) {
	p, _ := principalOf(r)
	if p.Method == "" {
		p.Method = "none"
	}
	writeJSON(w, map[string]string{"method": p.Method, "email": p.Email})
}
