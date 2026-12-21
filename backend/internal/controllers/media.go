package controllers

import (
	"litenvr/internal/services"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// MediaController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type MediaController struct {
	reg *services.Registry
}

func NewMediaController(reg *services.Registry) *MediaController {
	return &MediaController{
		reg: reg,
	}
}

var mediaRe = regexp.MustCompile(`^\d{8}-\d{6}\.(mp4|jpg)$`)

func (ctl *MediaController) Serve(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	file := r.PathValue("file")
	if !mediaRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	dir := c.Dir()
	if strings.HasSuffix(file, ".jpg") {
		dir = filepath.Join(dir, "snapshots")
	}
	if r.URL.Query().Has("download") {
		w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(c.Name()+"-"+file))
	}
	http.ServeFile(w, r, filepath.Join(dir, file)) // accepts Range: the video can be seeked
}
