package controllers

import (
	"litenvr/internal/config"
	"litenvr/internal/views"
	"net/http"
)

// InfoController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type InfoController struct {
	cfg     *config.Config
	version string
	commit  string
}

func NewInfoController(cfg *config.Config, version string, commit string) *InfoController {
	return &InfoController{
		cfg:     cfg,
		version: version,
		commit:  commit,
	}
}

func (ctl *InfoController) Show(w http.ResponseWriter, r *http.Request) {
	views.WriteJSON(w, map[string]any{
		"version": ctl.version, "commit": ctl.commit, "data_dir": ctl.cfg.DataDir, "recordings_dir": ctl.cfg.RecordingsDir,
		"db_path": ctl.cfg.DBPath, "record_default": ctl.cfg.RecordDefault, "retention_days": ctl.cfg.RetentionDays,
		"max_disk_gb": ctl.cfg.MaxDiskGB, "mqtt": ctl.cfg.MQTT != nil, "auth": ctl.cfg.Auth != nil,
	})
}
