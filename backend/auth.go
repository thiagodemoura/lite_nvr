package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	sessionCookie = "litenvr_session"
	sessionTTL    = 7 * 24 * time.Hour
)

// principal is who made the request. Method: "admin" (username/password), "google" or "token".
type principal struct {
	Method  string
	Email   string
	Session bool // signed in through a session cookie (the UI shows "Sign out")
}

type principalKey struct{}

func principalOf(r *http.Request) (principal, bool) {
	p, ok := r.Context().Value(principalKey{}).(principal)
	return p, ok
}

type authenticator struct {
	cfg   *config.AuthConfig
	store *models.Store
	key   []byte
	now   func() time.Time
}

func newAuthenticator(cfg *config.AuthConfig, store *models.Store) *authenticator {
	a := &authenticator{cfg: cfg, store: store, now: time.Now}
	if cfg != nil {
		a.key = []byte(cfg.SessionKey)
	}
	return a
}

func (a *authenticator) googleEnabled() bool { return a.cfg != nil && a.cfg.Google != nil }

// emailAllowed applies on every request (not only at sign-in): whoever leaves the list, or loses Google, loses access immediately.
func (a *authenticator) emailAllowed(email string) bool {
	return a.googleEnabled() && emailInList(a.cfg.Google.AllowedEmails, email)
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
func (a *authenticator) sessionKeyFor(method string) []byte {
	if method != "admin" || a.cfg == nil {
		return a.key
	}
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte("admin|" + a.cfg.Password))
	return mac.Sum(nil)
}

// Authenticate tries, in this order: token (Bearer), session cookie, Basic.
// viaCookie says whether the session came from the cookie (the browser sends it by itself, so it needs more CSRF care).
func (a *authenticator) Authenticate(r *http.Request) (p principal, viaCookie bool, ok bool) {
	if a.cfg == nil {
		return principal{Method: "none"}, false, true
	}
	if token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); found && a.store != nil {
		// a token is valid while whoever created it still has access: the administrator, or an e-mail still on the list
		if rec, ok := a.store.LookupToken(strings.TrimSpace(token), a.now()); ok &&
			(rec.CreatedBy == "admin" || a.emailAllowed(rec.CreatedBy)) {
			return principal{Method: "token"}, false, true
		}
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		if claims, ok := readSession(a.key, c.Value, a.now()); ok && claims.Method == "google" && a.emailAllowed(claims.Sub) {
			return principal{Method: "google", Email: claims.Sub, Session: true}, true, true
		}
		if claims, ok := readSession(a.sessionKeyFor("admin"), c.Value, a.now()); ok && claims.Method == "admin" {
			return principal{Method: "admin", Session: true}, true, true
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
		Name: sessionCookie, Value: newSession(a.sessionKeyFor(method), sub, method, exp), Path: "/",
		Expires: exp, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

func (a *authenticator) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

// needsLogin says whether the path requires credentials. The UI shell (HTML and assets) is open
// when Google sign-in is on, so the login screen can load; nothing in it is secret.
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
	writeJSON(w, map[string]string{"method": p.Method, "email": p.Email, "session": strconv.FormatBool(p.Session)})
}

func readJSON(r *http.Request, v any) bool {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(v) == nil
}

// POST /auth/admin: the same username and password as Basic, exchanged for a session cookie (for the login screen).
func (s *server) adminLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Auth == nil {
		httpError(w, http.StatusConflict, "autenticação desligada")
		return
	}
	var raw struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if !readJSON(r, &raw) ||
		subtle.ConstantTimeCompare([]byte(raw.User), []byte(s.cfg.Auth.User)) != 1 ||
		subtle.ConstantTimeCompare([]byte(raw.Password), []byte(s.cfg.Auth.Password)) != 1 {
		httpError(w, http.StatusUnauthorized, "usuário ou senha inválidos")
		return
	}
	s.auth.setSessionCookie(w, r, "admin", "admin")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// tokenManager lets through only who signed in by session or password: a token neither creates nor deletes tokens.
func (s *server) tokenManager(w http.ResponseWriter, r *http.Request) (principal, bool) {
	if s.cfg.Auth == nil || s.store == nil {
		httpError(w, http.StatusConflict, "autenticação desligada")
		return principal{}, false
	}
	p, _ := principalOf(r)
	if p.Method == "token" {
		httpError(w, http.StatusForbidden, "tokens não podem gerenciar tokens")
		return p, false
	}
	return p, true
}

func (s *server) listTokens(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.tokenManager(w, r); !ok {
		return
	}
	list, err := s.store.ListTokens()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, list)
}

func (s *server) createToken(w http.ResponseWriter, r *http.Request) {
	p, ok := s.tokenManager(w, r)
	if !ok {
		return
	}
	var in struct {
		Name          string `json:"name"`
		ExpiresInDays *int   `json:"expires_in_days"`
	}
	if !readJSON(r, &in) {
		httpError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		httpError(w, http.StatusBadRequest, "nome: de 1 a 64 caracteres")
		return
	}
	var exp *time.Time
	if in.ExpiresInDays != nil {
		if *in.ExpiresInDays < 1 || *in.ExpiresInDays > 3650 {
			httpError(w, http.StatusBadRequest, "expires_in_days: de 1 a 3650")
			return
		}
		t := time.Now().Add(time.Duration(*in.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	by := p.Email
	if by == "" {
		by = "admin"
	}
	plain, rec, err := s.store.CreateToken(name, by, exp)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(struct {
		models.TokenRecord
		Token string `json:"token"`
	}{rec, plain})
}

func (s *server) deleteToken(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.tokenManager(w, r); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpError(w, http.StatusBadRequest, "id inválido")
		return
	}
	switch err := s.store.DeleteToken(id); {
	case errors.Is(err, models.ErrNotFound):
		httpError(w, http.StatusNotFound, "token não encontrado")
	case err != nil:
		httpError(w, http.StatusInternalServerError, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
