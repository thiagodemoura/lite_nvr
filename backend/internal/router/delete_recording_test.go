package router

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeleteRecording(t *testing.T) {
	e := newEnv(t)
	if w := e.call(http.MethodPost, "/api/cameras", `{"name":"door","record_url":"rtsp://10.0.0.1/a"}`); w.Code != http.StatusCreated {
		t.Fatalf("create got %d %s", w.Code, w.Body)
	}
	dir := filepath.Join(e.cfg.RecordingsDir, "door")
	put := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	old := put("20260101-100000.mp4", time.Hour)
	other := put("notes.txt", time.Hour)
	live := put("20260101-110000.mp4", time.Second)

	for path, want := range map[string]int{
		"/api/cameras/door/recordings/20260101-110000.mp4": http.StatusConflict, // being written
		"/api/cameras/door/recordings/notes.txt":           http.StatusNotFound,
		"/api/cameras/door/recordings/20250101-000000.mp4": http.StatusNotFound,
		"/api/cameras/ghost/recordings/20260101-100000.mp4": http.StatusNotFound,
	} {
		if w := e.call(http.MethodDelete, path, ""); w.Code != want {
			t.Errorf("%s got %d, want %d", path, w.Code, want)
		}
	}
	if w := e.call(http.MethodDelete, "/api/cameras/door/recordings/20260101-100000.mp4", ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete got %d %s", w.Code, w.Body)
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if exists(old) || !exists(other) || !exists(live) {
		t.Errorf("old=%v other=%v live=%v", exists(old), exists(other), exists(live))
	}
}
