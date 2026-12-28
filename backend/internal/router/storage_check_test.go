package router

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

type checkResult struct {
	Recordings, Database struct {
		Path  string
		OK    bool
		Error string
	}
	Cameras []struct {
		Camera, Path, Error string
		OK                  bool
	}
}

func (e *env) check(t *testing.T) checkResult {
	t.Helper()
	rec := e.call(http.MethodPost, "/api/info/check", "{}")
	if rec.Code != http.StatusOK {
		t.Fatalf("check: %d %s", rec.Code, rec.Body.String())
	}
	var r checkResult
	decode(t, rec, &r)
	return r
}

// newEnv keeps its database elsewhere and leaves DBPath empty.
func checkEnv(t *testing.T) *env {
	e := newEnv(t)
	e.cfg.DBPath = filepath.Join(t.TempDir(), "litenvr.db")
	if err := os.WriteFile(e.cfg.DBPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestStorageCheckHealthyLeavesOnlyTheMarker(t *testing.T) {
	e := checkEnv(t)
	r := e.check(t)
	if !r.Recordings.OK || !r.Database.OK || r.Recordings.Path != e.cfg.RecordingsDir {
		t.Fatalf("%+v", r)
	}
	for dir, want := range map[string]int{e.cfg.RecordingsDir: 1, filepath.Dir(e.cfg.DBPath): 1} {
		if ents, _ := os.ReadDir(dir); len(ents) != want {
			t.Errorf("%s: %d entries, want %d", dir, len(ents), want)
		}
	}
}

func TestStorageCheckReportsBadPaths(t *testing.T) {
	e := checkEnv(t)
	missing := filepath.Join(t.TempDir(), "gone")
	e.cfg.RecordingsDir = missing
	e.cfg.DBPath = filepath.Join(t.TempDir(), "no.db")
	r := e.check(t)
	if r.Recordings.OK || r.Recordings.Error == "" || r.Database.OK || r.Database.Error == "" {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Error("the check must not create the missing folder")
	}

	file := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(file, nil, 0o600)
	e.cfg.RecordingsDir = file
	if r = e.check(t); r.Recordings.OK {
		t.Errorf("a regular file is not a recordings folder: %+v", r)
	}
}

func TestStorageCheckDetectsAnUnmountedDisk(t *testing.T) {
	e := checkEnv(t)
	e.check(t) // the first check marks the disk
	marker := filepath.Join(e.cfg.RecordingsDir, ".litenvr-volume")
	if err := os.Remove(marker); err != nil { // what an empty mount point looks like
		t.Fatal(err)
	}
	for range 2 { // checking must not mark the wrong disk
		if r := e.check(t); r.Recordings.OK || r.Recordings.Error == "" {
			t.Fatalf("%+v", r)
		}
	}
	os.WriteFile(marker, nil, 0o644) // the disk is back, or was replaced on purpose
	if r := e.check(t); !r.Recordings.OK {
		t.Fatalf("%+v", r)
	}
}

func TestStorageCheckIncludesCustomCameraFolders(t *testing.T) {
	e := checkEnv(t)
	e.addCamera(t, "sala") // default folder: covered by the recordings check
	own := filepath.Join(t.TempDir(), "door")
	body := `{"name":"door","record_url":"rtsp://192.168.1.10/door","storage_path":` + strconv.Quote(own) + `}`
	if rec := e.call(http.MethodPost, "/api/cameras", body); rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}
	r := e.check(t)
	if len(r.Cameras) != 1 || r.Cameras[0].Camera != "door" || r.Cameras[0].Path != own || !r.Cameras[0].OK {
		t.Fatalf("%+v", r)
	}
	if err := os.RemoveAll(own); err != nil {
		t.Fatal(err)
	}
	if r = e.check(t); r.Cameras[0].OK || !r.Recordings.OK {
		t.Fatalf("%+v", r)
	}
}

func TestStorageCheckStartsOverAfterACameraFolderIsRemoved(t *testing.T) {
	e := checkEnv(t)
	own := filepath.Join(t.TempDir(), "door")
	addCamera(t, e, "door", own)
	e.check(t)
	remove(t, e, "door")
	if fileExists(own) {
		t.Fatal("the marker alone must not keep the folder")
	}
	addCamera(t, e, "door", own)
	if r := e.check(t); len(r.Cameras) != 1 || !r.Cameras[0].OK {
		t.Fatalf("%+v", r)
	}
}
