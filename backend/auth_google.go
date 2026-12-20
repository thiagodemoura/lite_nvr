package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html"
	"litenvr/internal/config"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	oauthCookieName = "litenvr_oauth"
	oauthTTL        = 10 * time.Minute
	googleIssuer    = "https://accounts.google.com"
)

// googleAuth does the Google sign-in (OpenID Connect, authorization-code flow with PKCE).
// Provider discovery is lazy: no network at startup, so without internet
// only the Google button fails and username/password sign-in keeps working.
type googleAuth struct {
	cfg  *config.GoogleConfig
	mu   sync.Mutex
	prov *oidc.Provider
}

func newGoogleAuth(cfg *config.GoogleConfig) *googleAuth { return &googleAuth{cfg: cfg} }

func (g *googleAuth) provider(ctx context.Context) (*oidc.Provider, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.prov != nil {
		return g.prov, nil
	}
	issuer := g.cfg.Issuer
	if issuer == "" {
		issuer = googleIssuer
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err // not cached: try again on the next sign-in
	}
	g.prov = p
	return p, nil
}

func (g *googleAuth) oauth(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID: g.cfg.ClientID, ClientSecret: g.cfg.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: g.cfg.RedirectURL, Scopes: []string{oidc.ScopeOpenID, "email"},
	}
}

func (g *googleAuth) allowed(email string) bool { return emailInList(g.cfg.AllowedEmails, email) }

type oauthState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Exp      int64  `json:"exp"`
}

func randomString() string {
	raw := make([]byte, 24)
	rand.Read(raw)
	return b64.EncodeToString(raw)
}

func (s *server) googleLogin(w http.ResponseWriter, r *http.Request) {
	prov, err := s.google.provider(r.Context())
	if err != nil {
		log.Printf("google: descoberta do provedor falhou: %v", err)
		googleUnavailable(w)
		return
	}
	st := oauthState{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), Exp: time.Now().Add(oauthTTL).Unix()}
	payload, _ := json.Marshal(st)
	http.SetCookie(w, &http.Cookie{
		Name: oauthCookieName, Value: signValue(s.auth.key, payload), Path: "/", MaxAge: int(oauthTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
	url := s.google.oauth(prov).AuthCodeURL(st.State, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier))
	http.Redirect(w, r, url, http.StatusFound)
}

func (s *server) googleCallback(w http.ResponseWriter, r *http.Request) {
	// the cookie holds state, nonce and verifier; it is good only once
	http.SetCookie(w, &http.Cookie{Name: oauthCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
	var st oauthState
	c, err := r.Cookie(oauthCookieName)
	if err != nil {
		browserPage(w, http.StatusBadRequest, "Pedido de login inválido", "O pedido de login venceu ou não é válido. Volte e tente de novo.")
		return
	}
	payload, ok := verifyValue(s.auth.key, c.Value)
	if !ok || json.Unmarshal(payload, &st) != nil || time.Now().Unix() >= st.Exp ||
		subtle.ConstantTimeCompare([]byte(st.State), []byte(r.URL.Query().Get("state"))) != 1 || st.State == "" {
		browserPage(w, http.StatusBadRequest, "Pedido de login inválido", "O pedido de login venceu ou não é válido. Volte e tente de novo.")
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		log.Printf("google: login recusado pelo provedor: %s", e)
		browserPage(w, http.StatusForbidden, "Login cancelado", "O login com o Google foi cancelado ou recusado. Volte e tente de novo.")
		return
	}
	prov, err := s.google.provider(r.Context())
	if err != nil {
		log.Printf("google: descoberta do provedor falhou: %v", err)
		googleUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	cfg := s.google.oauth(prov)
	tok, err := cfg.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(st.Verifier))
	if err != nil {
		log.Printf("google: troca do código falhou: %v", err)
		googleUnavailable(w)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := prov.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		log.Printf("google: ID token não verificado: %v", err)
		googleUnavailable(w)
		return
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(st.Nonce)) != 1 {
		log.Print("google: nonce do ID token não confere")
		deny(w)
		return
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if idt.Claims(&claims) != nil || !claims.EmailVerified || !s.google.allowed(claims.Email) {
		log.Printf("google: e-mail recusado: %q (verificado: %v)", claims.Email, claims.EmailVerified)
		deny(w)
		return
	}
	s.auth.setSessionCookie(w, r, strings.ToLower(claims.Email), "google")
	http.Redirect(w, r, "/", http.StatusFound)
}

// browserPage answers with a page (not JSON): these addresses are opened by the browser, through a link.
func browserPage(w http.ResponseWriter, code int, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>LiteNVR</title><body style="font-family:system-ui;margin:3rem">`+
		`<h2>%s</h2><p>%s</p><p><a href="/">Voltar</a></p>`, html.EscapeString(title), html.EscapeString(msg))
}

// deny: Google answered, but this account does not get in (e-mail not on the list, not verified, or a wrong nonce).
func deny(w http.ResponseWriter) {
	browserPage(w, http.StatusForbidden, "Acesso não autorizado", "Esta conta do Google não está na lista de acesso do LiteNVR.")
}

// googleUnavailable: a failure on Google's side or in the configuration, never "account not on the list".
func googleUnavailable(w http.ResponseWriter) {
	browserPage(w, http.StatusBadGateway, "Não foi possível entrar com o Google",
		"Não foi possível falar com o Google agora. Volte e entre com usuário e senha, ou tente de novo mais tarde.")
}
