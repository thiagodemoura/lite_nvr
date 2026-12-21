package controllers

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"litenvr/internal/config"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// AuthController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type AuthController struct {
	cfg    *config.Config
	auth   *services.Authenticator
	google *services.GoogleAuth
}

func NewAuthController(cfg *config.Config, auth *services.Authenticator, google *services.GoogleAuth) *AuthController {
	return &AuthController{
		cfg:    cfg,
		auth:   auth,
		google: google,
	}
}

func (ctl *AuthController) Methods(w http.ResponseWriter, r *http.Request) {
	views.WriteJSON(w, map[string]bool{"google": ctl.auth.GoogleEnabled()})
}

func (ctl *AuthController) Me(w http.ResponseWriter, r *http.Request) {
	p, _ := services.PrincipalOf(r)
	if p.Method == "" {
		p.Method = "none"
	}
	views.WriteJSON(w, map[string]string{"method": p.Method, "email": p.Email, "session": strconv.FormatBool(p.Session)})
}

func readJSON(r *http.Request, v any) bool {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(v) == nil
}

// POST /auth/admin: the same username and password as Basic, exchanged for a session cookie (for the login screen).
func (ctl *AuthController) AdminLogin(w http.ResponseWriter, r *http.Request) {
	if ctl.cfg.Auth == nil {
		views.HTTPError(w, http.StatusConflict, "autenticação desligada")
		return
	}
	var raw struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if !readJSON(r, &raw) ||
		subtle.ConstantTimeCompare([]byte(raw.User), []byte(ctl.cfg.Auth.User)) != 1 ||
		subtle.ConstantTimeCompare([]byte(raw.Password), []byte(ctl.cfg.Auth.Password)) != 1 {
		views.HTTPError(w, http.StatusUnauthorized, "usuário ou senha inválidos")
		return
	}
	ctl.auth.SetSessionCookie(w, r, "admin", "admin")
	w.WriteHeader(http.StatusNoContent)
}

func (ctl *AuthController) Logout(w http.ResponseWriter, r *http.Request) {
	ctl.auth.ClearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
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
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (ctl *AuthController) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	prov, err := ctl.google.Provider(r.Context())
	if err != nil {
		log.Printf("google: descoberta do provedor falhou: %v", err)
		views.GoogleUnavailable(w)
		return
	}
	st := oauthState{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), Exp: time.Now().Add(services.OauthTTL).Unix()}
	payload, _ := json.Marshal(st)
	http.SetCookie(w, &http.Cookie{
		Name: services.OauthCookieName, Value: services.SignValue(ctl.auth.Key, payload), Path: "/", MaxAge: int(services.OauthTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: services.IsHTTPS(r),
	})
	url := ctl.google.OAuth(prov).AuthCodeURL(st.State, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier))
	http.Redirect(w, r, url, http.StatusFound)
}

func (ctl *AuthController) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	// the cookie holds state, nonce and verifier; it is good only once
	http.SetCookie(w, &http.Cookie{Name: services.OauthCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: services.IsHTTPS(r)})
	var st oauthState
	c, err := r.Cookie(services.OauthCookieName)
	if err != nil {
		views.BrowserPage(w, http.StatusBadRequest, "Pedido de login inválido", "O pedido de login venceu ou não é válido. Volte e tente de novo.")
		return
	}
	payload, ok := services.VerifyValue(ctl.auth.Key, c.Value)
	if !ok || json.Unmarshal(payload, &st) != nil || time.Now().Unix() >= st.Exp ||
		subtle.ConstantTimeCompare([]byte(st.State), []byte(r.URL.Query().Get("state"))) != 1 || st.State == "" {
		views.BrowserPage(w, http.StatusBadRequest, "Pedido de login inválido", "O pedido de login venceu ou não é válido. Volte e tente de novo.")
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		log.Printf("google: login recusado pelo provedor: %s", e)
		views.BrowserPage(w, http.StatusForbidden, "Login cancelado", "O login com o Google foi cancelado ou recusado. Volte e tente de novo.")
		return
	}
	prov, err := ctl.google.Provider(r.Context())
	if err != nil {
		log.Printf("google: descoberta do provedor falhou: %v", err)
		views.GoogleUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	cfg := ctl.google.OAuth(prov)
	tok, err := cfg.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(st.Verifier))
	if err != nil {
		log.Printf("google: troca do código falhou: %v", err)
		views.GoogleUnavailable(w)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := prov.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		log.Printf("google: ID token não verificado: %v", err)
		views.GoogleUnavailable(w)
		return
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(st.Nonce)) != 1 {
		log.Print("google: nonce do ID token não confere")
		views.Deny(w)
		return
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if idt.Claims(&claims) != nil || !claims.EmailVerified || !ctl.google.Allowed(claims.Email) {
		log.Printf("google: e-mail recusado: %q (verificado: %v)", claims.Email, claims.EmailVerified)
		views.Deny(w)
		return
	}
	ctl.auth.SetSessionCookie(w, r, strings.ToLower(claims.Email), "google")
	http.Redirect(w, r, "/", http.StatusFound)
}
