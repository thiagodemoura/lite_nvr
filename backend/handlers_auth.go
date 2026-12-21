package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"html"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *server) authMethods(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"google": s.auth.GoogleEnabled()})
}

func (s *server) authMe(w http.ResponseWriter, r *http.Request) {
	p, _ := services.PrincipalOf(r)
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
	s.auth.SetSessionCookie(w, r, "admin", "admin")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// tokenManager lets through only who signed in by session or password: a token neither creates nor deletes tokens.
func (s *server) tokenManager(w http.ResponseWriter, r *http.Request) (services.Principal, bool) {
	if s.cfg.Auth == nil || s.store == nil {
		httpError(w, http.StatusConflict, "autenticação desligada")
		return services.Principal{}, false
	}
	p, _ := services.PrincipalOf(r)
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

type oauthState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Exp      int64  `json:"exp"`
}

func randomString() string {
	raw := make([]byte, 24)
	rand.Read(raw)
	return services.B64.EncodeToString(raw)
}

func (s *server) googleLogin(w http.ResponseWriter, r *http.Request) {
	prov, err := s.google.Provider(r.Context())
	if err != nil {
		log.Printf("google: descoberta do provedor falhou: %v", err)
		googleUnavailable(w)
		return
	}
	st := oauthState{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), Exp: time.Now().Add(services.OauthTTL).Unix()}
	payload, _ := json.Marshal(st)
	http.SetCookie(w, &http.Cookie{
		Name: services.OauthCookieName, Value: services.SignValue(s.auth.Key, payload), Path: "/", MaxAge: int(services.OauthTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: services.IsHTTPS(r),
	})
	url := s.google.OAuth(prov).AuthCodeURL(st.State, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier))
	http.Redirect(w, r, url, http.StatusFound)
}

func (s *server) googleCallback(w http.ResponseWriter, r *http.Request) {
	// the cookie holds state, nonce and verifier; it is good only once
	http.SetCookie(w, &http.Cookie{Name: services.OauthCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: services.IsHTTPS(r)})
	var st oauthState
	c, err := r.Cookie(services.OauthCookieName)
	if err != nil {
		browserPage(w, http.StatusBadRequest, "Pedido de login inválido", "O pedido de login venceu ou não é válido. Volte e tente de novo.")
		return
	}
	payload, ok := services.VerifyValue(s.auth.Key, c.Value)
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
	prov, err := s.google.Provider(r.Context())
	if err != nil {
		log.Printf("google: descoberta do provedor falhou: %v", err)
		googleUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	cfg := s.google.OAuth(prov)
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
	if idt.Claims(&claims) != nil || !claims.EmailVerified || !s.google.Allowed(claims.Email) {
		log.Printf("google: e-mail recusado: %q (verificado: %v)", claims.Email, claims.EmailVerified)
		deny(w)
		return
	}
	s.auth.SetSessionCookie(w, r, strings.ToLower(claims.Email), "google")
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
