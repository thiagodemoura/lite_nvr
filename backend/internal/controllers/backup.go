package controllers

import (
	"encoding/json"
	"litenvr/internal/models"
	"litenvr/internal/views"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// BackupController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type BackupController struct {
	store *models.Store
}

func NewBackupController(store *models.Store) *BackupController {
	return &BackupController{
		store: store,
	}
}

func (ctl *BackupController) Export(w http.ResponseWriter, r *http.Request) {
	recs, err := ctl.store.ListCameras()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	secrets := r.URL.Query().Get("secrets") == "1" || r.URL.Query().Get("secrets") == "true"
	b := models.Backup{App: "litenvr", Version: 1, ExportedAt: time.Now(), IncludesSecrets: secrets,
		Cameras: []models.CameraRecord{}, Settings: ctl.store.Settings()}
	for _, rec := range recs {
		if !secrets {
			rec.Password = ""
		}
		b.Cameras = append(b.Cameras, rec)
	}
	name := "litenvr-backup-" + time.Now().Format("20060102-150405") + ".json"
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(b)
}

func (ctl *BackupController) ExportDB(w http.ResponseWriter, r *http.Request) {
	tmp := filepath.Join(os.TempDir(), "litenvr-backup-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".db")
	defer os.Remove(tmp)
	if err := ctl.store.Snapshot(tmp); err != nil {
		views.HTTPError(w, http.StatusInternalServerError, "não consegui copiar o banco: "+err.Error())
		return
	}
	name := "litenvr-" + time.Now().Format("20060102-150405") + ".db"
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	http.ServeFile(w, r, tmp)
}
