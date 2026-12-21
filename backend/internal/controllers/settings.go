package controllers

import (
	"encoding/json"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"net/http"
	"strings"
	"time"
)

// SettingsController serves the retention and cleanup settings.
type SettingsController struct {
	cfg     *config.Config
	store   *models.Store
	cleaner *services.Cleaner // nil when no cleanup is running (tests)
}

func NewSettingsController(cfg *config.Config, store *models.Store, cleaner *services.Cleaner) *SettingsController {
	return &SettingsController{cfg: cfg, store: store, cleaner: cleaner}
}

type cameraRetention struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Days  int    `json:"days"` // 0 = default

	Detect *models.DetectSettings `json:"detect"` // null = default
}

func (ctl *SettingsController) Show(w http.ResponseWriter, r *http.Request) {
	rs, err := ctl.store.Retention()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	detect, perCamera, err := ctl.store.Detection()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	recs, err := ctl.store.ListCameras()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cams := make([]cameraRetention, 0, len(recs))
	for _, rec := range recs {
		cam := cameraRetention{Name: rec.Name, Title: rec.Title, Days: rs.Cameras[rec.Name]}
		if d, ok := perCamera[rec.Name]; ok {
			cam.Detect = &d
		}
		cams = append(cams, cam)
	}
	out := map[string]any{
		"default_days": rs.DefaultDays, "config_days": ctl.cfg.RetentionDays, "max_days": models.MaxRetentionDays,
		"cleanup_cron": rs.CleanupCron, "interval_seconds": ctl.cfg.CleanupSeconds, "cameras": cams,
		"detect": detect, "detector_available": ctl.cfg.Detector != nil,
	}
	if ctl.cleaner != nil {
		// computed here: the cleaner may not have picked up a change made just now
		next := ctl.cleaner.NextRun()
		if rs.CleanupCron != "" {
			if s, err := models.ParseCron(rs.CleanupCron); err == nil {
				next = s.Next(time.Now())
			}
		}
		if !next.IsZero() {
			out["next_run"] = next
		}
	}
	views.WriteJSON(w, out)
}

// Update: PUT /api/settings. Absent fields stay as they are; 0 days means "use the default".
func (ctl *SettingsController) Update(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DefaultDays *int           `json:"default_days"`
		CleanupCron *string        `json:"cleanup_cron"`
		Cameras     map[string]int `json:"cameras"`

		Detect       *models.DetectSettings            `json:"detect"`
		CameraDetect map[string]*models.DetectSettings `json:"camera_detect"` // null = default
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		views.HTTPError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	rs, err := ctl.store.Retention()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if body.DefaultDays != nil {
		rs.DefaultDays = *body.DefaultDays
	}
	if body.CleanupCron != nil {
		rs.CleanupCron = strings.TrimSpace(*body.CleanupCron)
	}
	for name, days := range body.Cameras {
		if _, err := ctl.store.GetCamera(name); err != nil {
			views.HTTPError(w, http.StatusBadRequest, "câmera não encontrada: "+name)
			return
		}
		rs.Cameras[name] = days
	}
	if err := rs.Validate(); err != nil {
		views.HTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	detect, perCamera, err := ctl.store.Detection()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if body.Detect != nil {
		detect = *body.Detect
	}
	for name, d := range body.CameraDetect {
		if _, err := ctl.store.GetCamera(name); err != nil {
			views.HTTPError(w, http.StatusBadRequest, "câmera não encontrada: "+name)
			return
		}
		if d == nil {
			delete(perCamera, name)
		} else {
			perCamera[name] = *d
		}
	}
	all := []models.DetectSettings{detect}
	for _, d := range perCamera {
		all = append(all, d)
	}
	for _, d := range all {
		if err := d.Validate(); err != nil {
			views.HTTPError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if body.Detect != nil || body.CameraDetect != nil {
		if err := ctl.store.SaveDetection(detect, perCamera); err != nil {
			views.HTTPError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := ctl.store.SaveRetention(rs); err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ctl.cleaner != nil {
		ctl.cleaner.Reload()
	}
	ctl.Show(w, r)
}
