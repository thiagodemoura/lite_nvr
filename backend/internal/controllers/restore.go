package controllers

import (
	"encoding/json"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"net/http"
)

// RestoreController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type RestoreController struct {
	reg     *services.Registry
	cleaner *services.Cleaner
}

func NewRestoreController(reg *services.Registry, cleaner *services.Cleaner) *RestoreController {
	return &RestoreController{
		reg:     reg,
		cleaner: cleaner,
	}
}

func (ctl *RestoreController) Restore(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "merge"
	}
	if mode != "merge" && mode != "replace" {
		views.HTTPError(w, http.StatusBadRequest, "mode deve ser merge ou replace")
		return
	}
	var b models.Backup
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&b); err != nil || b.App != "litenvr" {
		views.HTTPError(w, http.StatusBadRequest, "arquivo de backup inválido")
		return
	}
	stats, err := ctl.reg.Restore(b, mode)
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ctl.cleaner != nil {
		ctl.cleaner.Reload()
	}
	views.WriteJSON(w, stats)
}
