package controllers

import (
	"encoding/json"
	"fmt"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// CameraController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type CameraController struct {
	reg   *services.Registry
	store *models.Store
}

func NewCameraController(reg *services.Registry, store *models.Store) *CameraController {
	return &CameraController{
		reg:   reg,
		store: store,
	}
}

// setFlag: POST /api/cameras/sala/record  {"on": true}
func (ctl *CameraController) SetFlag(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.On == nil {
		views.HTTPError(w, http.StatusBadRequest, `envie {"on": true} ou {"on": false}`)
		return
	}
	if err := c.SetFlag(r.PathValue("flag"), *body.On); err != nil {
		views.HTTPError(w, http.StatusNotFound, err.Error())
		return
	}
	views.WriteJSON(w, c.Status())
}

func (ctl *CameraController) SaveSnapshot(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	name, err := c.SaveSnapshot()
	if err != nil {
		views.HTTPError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	views.WriteJSON(w, map[string]string{"file": name, "url": "media/" + c.Name() + "/snapshots/" + name})
}

func (ctl *CameraController) Snapshot(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	img := c.Snapshot()
	if img == nil {
		views.HTTPError(w, http.StatusServiceUnavailable, "sem imagem no momento")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}

// live delivers MJPEG (multipart), accepted by browsers and by Home Assistant's MJPEG integration.
func (ctl *CameraController) Live(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	ch := c.Subscribe()
	defer c.Unsubscribe(ch)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store")
	fl, _ := w.(http.Flusher)
	send := func(img []byte) error {
		if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(img)); err != nil {
			return err
		}
		if _, err := w.Write(append(img, '\r', '\n')); err != nil {
			return err
		}
		if fl != nil {
			fl.Flush()
		}
		return nil
	}
	if img := c.Snapshot(); img != nil {
		if send(img) != nil {
			return
		}
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case img := <-ch:
			if send(img) != nil {
				return
			}
		}
	}
}

func dayRange(r *http.Request) (time.Time, time.Time) {
	d, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("date"), time.Local)
	if err != nil {
		d = services.DayStart(time.Now())
	}
	return d, d.AddDate(0, 0, 1)
}

func (ctl *CameraController) Recordings(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	from, to := dayRange(r)
	evs := c.Events(from, to)
	out := []models.Segment{}
	for _, seg := range services.ListSegments(c.Dir()) {
		if seg.Start.Before(from) || !seg.Start.Before(to) {
			continue
		}
		seg.Motion = services.Overlaps(seg, evs, 0, 0, "motion")
		out = append(out, seg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	views.WriteJSON(w, out)
}

// DeleteRecording: DELETE /api/cameras/sala/recordings/20260101-100000.mp4
// Only a file that shows up in the listing can be deleted, never the one still being written.
func (ctl *CameraController) DeleteRecording(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	file := r.PathValue("file")
	for _, seg := range services.ListSegments(c.Dir()) {
		if seg.File != file {
			continue
		}
		if seg.Recording {
			views.HTTPError(w, http.StatusConflict, "este trecho ainda está sendo gravado")
			return
		}
		if err := os.Remove(filepath.Join(c.Dir(), seg.File)); err != nil && !os.IsNotExist(err) {
			log.Printf("[%s] não consegui apagar %s: %v", c.Name(), seg.File, err)
			views.HTTPError(w, http.StatusInternalServerError, "não consegui apagar a gravação")
			return
		}
		log.Printf("[%s] gravação apagada: %s", c.Name(), seg.File)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	views.HTTPError(w, http.StatusNotFound, "gravação não encontrada")
}

func (ctl *CameraController) Events(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	from, to := dayRange(r)
	evs := c.Events(from, to)
	if evs == nil {
		evs = []models.Event{}
	}
	sort.Slice(evs, func(i, j int) bool { return evs[i].Start.After(evs[j].Start) })
	views.WriteJSON(w, evs)
}

func (ctl *CameraController) Snapshots(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	from, to := dayRange(r)
	ents, _ := filepathGlob(filepath.Join(c.Dir(), "snapshots", "*.jpg"))
	out := []string{}
	for _, p := range ents {
		name := filepath.Base(p)
		t, err := time.ParseInLocation("20060102-150405", strings.TrimSuffix(name, ".jpg"), time.Local)
		if err == nil && !t.Before(from) && t.Before(to) {
			out = append(out, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	views.WriteJSON(w, out)
}

var filepathGlob = filepath.Glob

func (ctl *CameraController) Create(w http.ResponseWriter, r *http.Request) {
	var cc models.CameraConfig
	if err := json.NewDecoder(r.Body).Decode(&cc); err != nil {
		views.HTTPError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	c, err := ctl.reg.Add(cc)
	if err != nil {
		views.HTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(c.Status())
}

func (ctl *CameraController) Delete(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	if err := ctl.reg.RemoveWithRecordings(c.Name()); err != nil {
		views.HTTPError(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (ctl *CameraController) view(rec models.CameraRecord) views.CameraView {
	v := views.CameraView{CameraRecord: rec, HasPassword: rec.Password != "", Dir: ctl.reg.DirFor(rec)}
	if c := ctl.reg.Get(rec.Name); c != nil {
		st := c.Status()
		v.Status = &st
	}
	return v
}

func (ctl *CameraController) List(w http.ResponseWriter, r *http.Request) {
	recs, err := ctl.store.ListCameras()
	if err != nil {
		views.HTTPError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]views.CameraView, 0, len(recs))
	for _, rec := range recs {
		out = append(out, ctl.view(rec))
	}
	views.WriteJSON(w, out)
}

func (ctl *CameraController) Config(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	rec, err := ctl.store.GetCamera(c.Name())
	if err != nil {
		views.HTTPError(w, http.StatusNotFound, err.Error())
		return
	}
	views.WriteJSON(w, ctl.view(rec))
}

func (ctl *CameraController) Update(w http.ResponseWriter, r *http.Request) {
	c := camera(ctl.reg, w, r)
	if c == nil {
		return
	}
	var cc models.CameraConfig
	if err := json.NewDecoder(r.Body).Decode(&cc); err != nil {
		views.HTTPError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	nc, err := ctl.reg.Update(c.Name(), cc)
	if err != nil {
		views.HTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, _ := ctl.store.GetCamera(nc.Name())
	views.WriteJSON(w, ctl.view(rec))
}
