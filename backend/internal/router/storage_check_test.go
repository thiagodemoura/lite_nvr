package router

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type checkResult struct {
	Recordings, Database struct {
		Path  string
		OK    bool
		Error string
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

func TestStorageCheckHealthyLeavesNoProbeFiles(t *testing.T) {
	e := checkEnv(t)
	r := e.check(t)
	if !r.Recordings.OK || !r.Database.OK || r.Recordings.Path != e.cfg.RecordingsDir {
		t.Fatalf("%+v", r)
	}
	for dir, want := range map[string]int{e.cfg.RecordingsDir: 0, filepath.Dir(e.cfg.DBPath): 1} {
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
