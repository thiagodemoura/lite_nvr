package controllers

import (
	"litenvr/internal/models"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"net/http"
)

// StatusController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type StatusController struct {
	reg   *services.Registry
	alarm *services.Alarm
}

func NewStatusController(reg *services.Registry, alarm *services.Alarm) *StatusController {
	return &StatusController{
		reg:   reg,
		alarm: alarm,
	}
}

func (ctl *StatusController) Show(w http.ResponseWriter, r *http.Request) {
	cams := ctl.reg.All()
	list := make([]models.CameraStatus, 0, len(cams))
	for _, c := range cams {
		list = append(list, c.Status())
	}
	views.WriteJSON(w, map[string]any{"alarm": ctl.alarm.State(), "cameras": list})
}

// Health answers the liveness probe; it is the only route that needs no credentials.
func (ctl *StatusController) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok"))
}
