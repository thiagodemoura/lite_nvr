package controllers

import (
	"encoding/json"
	"errors"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// TokenController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type TokenController struct {
	cfg   *config.Config
	store *models.Store
}

func NewTokenController(cfg *config.Config, store *models.Store) *TokenController {
	return &TokenController{
		cfg:   cfg,
		store: store,
	}
}

// tokenManager lets through only who signed in by session or password: a token neither creates nor deletes tokens.
func (ctl *TokenController) tokenManager(w http.ResponseWriter, r *http.Request) (services.Principal, bool) {
	if ctl.cfg.Auth == nil || ctl.store == nil {
		views.HTTPError(w, http.StatusConflict, "autenticação desligada")
		return services.Principal{}, false
	}
	p, _ := services.PrincipalOf(r)
	if p.Method == "token" {
		views.HTTPError(w, http.StatusForbidden, "tokens não podem gerenciar tokens")
		return p, false
	}
	return p, true
}

func (ctl *TokenController) List(w http.ResponseWriter, r *http.Request) {
	if _, ok := ctl.tokenManager(w, r); !ok {
		return
	}
	list, err := ctl.store.ListTokens()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views.WriteJSON(w, list)
}

func (ctl *TokenController) Create(w http.ResponseWriter, r *http.Request) {
	p, ok := ctl.tokenManager(w, r)
	if !ok {
		return
	}
	var in struct {
		Name          string `json:"name"`
		ExpiresInDays *int   `json:"expires_in_days"`
	}
	if !readJSON(r, &in) {
		views.HTTPError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		views.HTTPError(w, http.StatusBadRequest, "nome: de 1 a 64 caracteres")
		return
	}
	var exp *time.Time
	if in.ExpiresInDays != nil {
		if *in.ExpiresInDays < 1 || *in.ExpiresInDays > 3650 {
			views.HTTPError(w, http.StatusBadRequest, "expires_in_days: de 1 a 3650")
			return
		}
		t := time.Now().Add(time.Duration(*in.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	by := p.Email
	if by == "" {
		by = "admin"
	}
	plain, rec, err := ctl.store.CreateToken(name, by, exp)
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(struct {
		models.TokenRecord
		Token string `json:"token"`
	}{rec, plain})
}

func (ctl *TokenController) Delete(w http.ResponseWriter, r *http.Request) {
	if _, ok := ctl.tokenManager(w, r); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		views.HTTPError(w, http.StatusBadRequest, "id inválido")
		return
	}
	switch err := ctl.store.DeleteToken(id); {
	case errors.Is(err, models.ErrNotFound):
		views.HTTPError(w, http.StatusNotFound, "token não encontrado")
	case err != nil:
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
