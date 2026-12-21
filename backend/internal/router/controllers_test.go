package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"litenvr/internal/config"
	"litenvr/internal/services"
)

// env is a full server (auth off) with a real registry whose cameras never reach an FFmpeg.
type env struct {
	h     http.Handler
	reg   *services.Registry
	alarm *services.Alarm
	cfg   *config.Config
}

func newEnv(t *testing.T) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store := tokenStore(t)
	cfg := &config.Config{RecordingsDir: t.TempDir(), DataDir: t.TempDir(), FFmpeg: "ffmpeg-does-not-exist", SegmentSeconds: 60}
	ctx, cancel := context.WithCancel(context.Background())
	reg := services.NewRegistry(ctx, cfg, store, services.Hooks{})
	t.Cleanup(func() { cancel(); reg.Wait() })
	alarm := services.NewAlarm(store, filepath.Join(cfg.DataDir, "state.json"))
	alarm.SetRegistry(reg)
	return &env{h: newServer(cfg, reg, alarm, store), reg: reg, alarm: alarm, cfg: cfg}
}

func (e *env) call(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" || method != http.MethodGet {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func (e *env) addCamera(t *testing.T, name string) {
	t.Helper()
	body := `{"name":"` + name + `","record_url":"rtsp://192.168.1.10/` + name + `","username":"u","password":"secret"}`
	if rec := e.call(http.MethodPost, "/api/cameras", body); rec.Code != http.StatusCreated {
		t.Fatalf("add %s: %d %s", name, rec.Code, rec.Body.String())
	}
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
}

func TestCameraControllerLifecycle(t *testing.T) {
	e := newEnv(t)
	if rec := e.call(http.MethodGet, "/api/cameras", ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty list: %d %q", rec.Code, rec.Body.String())
	}
	e.addCamera(t, "sala")

	rec := e.call(http.MethodGet, "/api/cameras", "")
	var list []map[string]any
	decode(t, rec, &list)
	if len(list) != 1 || list[0]["name"] != "sala" || list[0]["has_password"] != true {
		t.Fatalf("list = %v", list)
	}
	if _, leaked := list[0]["password"]; leaked || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatal("the camera password leaked through the API")
	}

	if rec := e.call(http.MethodGet, "/api/cameras/sala/config", ""); rec.Code != 200 || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatalf("config: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.call(http.MethodPut, "/api/cameras/sala", `{"title":"Sala","record_url":"rtsp://192.168.1.10/sala"}`); rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.call(http.MethodDelete, "/api/cameras/sala", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if e.reg.Get("sala") != nil {
		t.Fatal("camera still registered after delete")
	}
}

func TestCameraControllerRejectsBadInput(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")
	for name, tc := range map[string]struct {
		method, path, body string
		want               int
	}{
		"invalid JSON":      {http.MethodPost, "/api/cameras", "{", http.StatusBadRequest},
		"duplicate name":    {http.MethodPost, "/api/cameras", `{"name":"sala","record_url":"rtsp://x/y"}`, http.StatusBadRequest},
		"invalid name":      {http.MethodPost, "/api/cameras", `{"name":"Bad Name","record_url":"rtsp://x/y"}`, http.StatusBadRequest},
		"unknown camera":    {http.MethodGet, "/api/cameras/nope/config", "", http.StatusNotFound},
		"update unknown":    {http.MethodPut, "/api/cameras/nope", `{"record_url":"rtsp://x/y"}`, http.StatusNotFound},
		"delete unknown":    {http.MethodDelete, "/api/cameras/nope", "", http.StatusNotFound},
		"flag without body": {http.MethodPost, "/api/cameras/sala/record", `{}`, http.StatusBadRequest},
		"unknown flag":      {http.MethodPost, "/api/cameras/sala/explode", `{"on":true}`, http.StatusNotFound},
		"events unknown":    {http.MethodGet, "/api/cameras/nope/events", "", http.StatusNotFound},
	} {
		if rec := e.call(tc.method, tc.path, tc.body); rec.Code != tc.want {
			t.Errorf("%s: got %d (%s), want %d", name, rec.Code, strings.TrimSpace(rec.Body.String()), tc.want)
		}
	}
}

func TestCameraControllerSetFlag(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")
	rec := e.call(http.MethodPost, "/api/cameras/sala/record", `{"on":true}`)
	if rec.Code != 200 {
		t.Fatalf("set flag: %d %s", rec.Code, rec.Body.String())
	}
	var st map[string]any
	decode(t, rec, &st)
	if st["recording_enabled"] == nil && !strings.Contains(rec.Body.String(), "record") {
		t.Errorf("status does not show the record flag: %s", rec.Body.String())
	}
}

func TestCameraControllerRecordingsEventsAndSnapshots(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")
	dir := e.reg.Get("sala").Dir()
	// fixed times inside today, so the test does not depend on the time of day it runs
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
	stamp := func(d time.Time) string { return d.Format("20060102-150405") }
	seg1 := day.Add(-3 * time.Hour)
	seg2 := day.Add(-2 * time.Hour)
	yesterday := day.AddDate(0, 0, -1)
	for _, d := range []time.Time{seg1, seg2, yesterday} {
		p := filepath.Join(dir, stamp(d)+".mp4")
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, d.Add(5*time.Minute), d.Add(5*time.Minute))
	}
	ev := `{"start":"` + seg1.Add(time.Minute).Format(time.RFC3339) + `","end":"` + seg1.Add(2*time.Minute).Format(time.RFC3339) + `","kind":"motion"}` + "\n"
	os.WriteFile(filepath.Join(dir, "events-"+day.Format("20060102")+".jsonl"), []byte(ev), 0o644)
	os.MkdirAll(filepath.Join(dir, "snapshots"), 0o755)
	os.WriteFile(filepath.Join(dir, "snapshots", stamp(seg1)+".jpg"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "snapshots", stamp(yesterday)+".jpg"), []byte("x"), 0o644)

	var segs []map[string]any
	decode(t, e.call(http.MethodGet, "/api/cameras/sala/recordings?date="+day.Format("2006-01-02"), ""), &segs)
	if len(segs) != 2 {
		t.Fatalf("recordings of the day = %d, want 2", len(segs))
	}
	if segs[0]["file"] != stamp(seg2)+".mp4" || segs[1]["file"] != stamp(seg1)+".mp4" {
		t.Errorf("recordings are not newest first: %v", segs)
	}
	if segs[1]["motion"] != true || segs[0]["motion"] == true {
		t.Errorf("motion flags = %v / %v, want only the older segment", segs[1]["motion"], segs[0]["motion"])
	}

	var evs []map[string]any
	decode(t, e.call(http.MethodGet, "/api/cameras/sala/events?date="+day.Format("2006-01-02"), ""), &evs)
	if len(evs) != 1 || evs[0]["kind"] != "motion" {
		t.Errorf("events = %v", evs)
	}
	var none []any
	rec := e.call(http.MethodGet, "/api/cameras/sala/events?date=1999-01-01", "")
	decode(t, rec, &none)
	if none == nil || len(none) != 0 {
		t.Errorf("events of an empty day = %q, want []", rec.Body.String())
	}

	var snaps []string
	decode(t, e.call(http.MethodGet, "/api/cameras/sala/snapshots?date="+day.Format("2006-01-02"), ""), &snaps)
	if len(snaps) != 1 || snaps[0] != stamp(seg1)+".jpg" {
		t.Errorf("snapshots = %v", snaps)
	}
}

func TestCameraControllerSnapshotWithoutImageIs503(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")
	if rec := e.call(http.MethodGet, "/api/cameras/sala/snapshot.jpg", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("snapshot.jpg without a frame: %d", rec.Code)
	}
	if rec := e.call(http.MethodPost, "/api/cameras/sala/snapshot", `{}`); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("save snapshot without a frame: %d", rec.Code)
	}
}

func TestMediaControllerServesOnlyRecordingNames(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")
	dir := e.reg.Get("sala").Dir()
	os.WriteFile(filepath.Join(dir, "20260101-120000.mp4"), []byte("video"), 0o644)
	os.MkdirAll(filepath.Join(dir, "snapshots"), 0o755)
	os.WriteFile(filepath.Join(dir, "snapshots", "20260101-120000.jpg"), []byte("photo"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("nope"), 0o644)

	if rec := e.call(http.MethodGet, "/media/sala/20260101-120000.mp4", ""); rec.Code != 200 || rec.Body.String() != "video" {
		t.Errorf("video: %d %q", rec.Code, rec.Body.String())
	}
	if rec := e.call(http.MethodGet, "/media/sala/snapshots/20260101-120000.jpg", ""); rec.Code != 200 || rec.Body.String() != "photo" {
		t.Errorf("snapshot: %d %q", rec.Code, rec.Body.String())
	}
	rec := e.call(http.MethodGet, "/media/sala/20260101-120000.mp4?download=1", "")
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "sala-20260101-120000.mp4") {
		t.Errorf("download header = %q", cd)
	}
	for _, p := range []string{"/media/sala/secret.txt", "/media/sala/..%2Fsecret.txt", "/media/nope/20260101-120000.mp4"} {
		if rec := e.call(http.MethodGet, p, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", p, rec.Code)
		}
	}
}

func TestAlarmAndStatusControllers(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")
	rec := e.call(http.MethodPost, "/api/alarm", `{"command":"ARM_AWAY"}`)
	var out map[string]string
	decode(t, rec, &out)
	if rec.Code != 200 || out["alarm"] != "armed_away" {
		t.Fatalf("arm: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.call(http.MethodPost, "/api/alarm", `{"command":"EXPLODE"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown command: %d", rec.Code)
	}
	var st struct {
		Alarm   string           `json:"alarm"`
		Cameras []map[string]any `json:"cameras"`
	}
	decode(t, e.call(http.MethodGet, "/api/status", ""), &st)
	if st.Alarm != "armed_away" || len(st.Cameras) != 1 {
		t.Errorf("status = %+v", st)
	}
}

func TestHealthIsPlainTextOk(t *testing.T) {
	e := newEnv(t)
	rec := e.call(http.MethodGet, "/healthz", "")
	if rec.Code != 200 || rec.Body.String() != "ok" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("healthz: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
}

func TestBackupAndRestoreControllers(t *testing.T) {
	e := newEnv(t)
	e.addCamera(t, "sala")

	rec := e.call(http.MethodGet, "/api/backup", "")
	var b map[string]any
	decode(t, rec, &b)
	if rec.Code != 200 || b["app"] != "litenvr" || b["includes_secrets"] != false || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatalf("backup without secrets: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "litenvr-backup-") {
		t.Errorf("backup filename header = %q", rec.Header().Get("Content-Disposition"))
	}
	full := e.call(http.MethodGet, "/api/backup?secrets=1", "")
	if !strings.Contains(full.Body.String(), `"secret"`) {
		t.Error("backup with secrets=1 does not include the password")
	}
	if db := e.call(http.MethodGet, "/api/backup.db", ""); db.Code != 200 || !strings.HasPrefix(db.Body.String(), "SQLite format 3") {
		t.Errorf("backup.db: %d, starts %q", db.Code, db.Body.String()[:min(16, db.Body.Len())])
	}

	// restore on another server: the cameras come back, with no password in the secret-free backup
	other := newEnv(t)
	rec = other.call(http.MethodPost, "/api/restore", rec.Body.String())
	var stats map[string]int
	decode(t, rec, &stats)
	if rec.Code != 200 || stats["criadas"] != 1 || other.reg.Get("sala") == nil {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	if rec := other.call(http.MethodPost, "/api/restore?mode=bogus", `{"app":"litenvr"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad mode: %d", rec.Code)
	}
	if rec := other.call(http.MethodPost, "/api/restore", `{"app":"other"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("foreign file: %d", rec.Code)
	}
	if rec := other.call(http.MethodPost, "/api/restore", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid file: %d", rec.Code)
	}
}

func TestDiscoveryControllerValidatesInput(t *testing.T) {
	e := newEnv(t)
	var d map[string]string
	if rec := e.call(http.MethodGet, "/api/discovery/defaults", ""); rec.Code != 200 {
		t.Fatalf("defaults: %d", rec.Code)
	} else {
		decode(t, rec, &d)
		if d["subnet"] == "" {
			t.Error("defaults without a subnet")
		}
	}
	if rec := e.call(http.MethodPost, "/api/discovery/streams", `{"ip":"not-an-ip"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid ip: %d", rec.Code)
	}
	if rec := e.call(http.MethodPost, "/api/discovery/streams", `{"ip":"192.168.1.5","onvif":"ftp://x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid onvif scheme: %d", rec.Code)
	}
	if rec := e.call(http.MethodPost, "/api/discovery/scan", `{"subnet":"bogus"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid subnet: %d", rec.Code)
	}
}
