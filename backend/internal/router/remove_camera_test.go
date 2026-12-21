package router

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func writeFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

var recorded = []string{"20260101-100000.mp4", "snapshots/20260101-100000.jpg", "events-20260101.jsonl"}

func addCamera(t *testing.T, e *env, name, storage string) {
	t.Helper()
	body := `{"name":"` + name + `","record_url":"rtsp://10.0.0.1/a","storage_path":"` + filepath.ToSlash(storage) + `"}`
	if w := e.call(http.MethodPost, "/api/cameras", body); w.Code != http.StatusCreated {
		t.Fatalf("create got %d %s", w.Code, w.Body)
	}
}

func remove(t *testing.T, e *env, name string) {
	t.Helper()
	if w := e.call(http.MethodDelete, "/api/cameras/"+name, ""); w.Code != http.StatusNoContent {
		t.Fatalf("remove got %d %s", w.Code, w.Body)
	}
}

func TestRemovingACameraDeletesItsRecordings(t *testing.T) {
	e := newEnv(t)
	addCamera(t, e, "door", "")
	addCamera(t, e, "sala", "")
	door, sala := filepath.Join(e.cfg.RecordingsDir, "door"), filepath.Join(e.cfg.RecordingsDir, "sala")
	writeFiles(t, door, recorded...)
	writeFiles(t, sala, recorded...)
	remove(t, e, "door")
	if fileExists(door) {
		t.Error("the removed camera's folder is still there")
	}
	for _, n := range recorded {
		if !fileExists(filepath.Join(sala, n)) {
			t.Errorf("another camera lost %s", n)
		}
	}
}

func TestRemovingACameraKeepsFilesItDidNotRecord(t *testing.T) {
	e := newEnv(t)
	own := t.TempDir()
	addCamera(t, e, "door", own)
	others := []string{"holiday.mp4", "snapshots/family.jpg", "events-notes.jsonl", "sub/20260101-100000.mp4"}
	writeFiles(t, own, append(others, recorded...)...)
	remove(t, e, "door")
	for _, n := range recorded {
		if fileExists(filepath.Join(own, n)) {
			t.Errorf("%s was kept", n)
		}
	}
	for _, n := range others {
		if !fileExists(filepath.Join(own, n)) {
			t.Errorf("%s was deleted", n)
		}
	}
}

func TestRemovingACameraKeepsAFolderAnotherCameraUses(t *testing.T) {
	e := newEnv(t)
	shared := t.TempDir()
	addCamera(t, e, "door", shared)
	addCamera(t, e, "sala", shared)
	writeFiles(t, shared, recorded...)
	remove(t, e, "door")
	for _, n := range recorded {
		if !fileExists(filepath.Join(shared, n)) {
			t.Errorf("shared folder lost %s", n)
		}
	}
}

func TestRestoreReplaceKeepsRecordings(t *testing.T) {
	e := newEnv(t)
	addCamera(t, e, "door", "")
	door := filepath.Join(e.cfg.RecordingsDir, "door")
	writeFiles(t, door, recorded...)
	if w := e.call(http.MethodPost, "/api/restore?mode=replace", `{"app":"litenvr","cameras":[]}`); w.Code != http.StatusOK {
		t.Fatalf("restore got %d %s", w.Code, w.Body)
	}
	if !fileExists(filepath.Join(door, recorded[0])) {
		t.Error("restoring a backup deleted recordings")
	}
}
