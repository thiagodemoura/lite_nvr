package controllers

import (
	"encoding/json"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"net/http"
)

// AlarmController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type AlarmController struct {
	alarm *services.Alarm
}

func NewAlarmController(alarm *services.Alarm) *AlarmController {
	return &AlarmController{
		alarm: alarm,
	}
}

func (ctl *AlarmController) Set(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string `json:"command"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if err := ctl.alarm.Command(body.Command); err != nil {
		views.HTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	views.WriteJSON(w, map[string]string{"alarm": ctl.alarm.State()})
}
