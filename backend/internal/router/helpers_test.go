package router

import (
	"encoding/json"
	"litenvr/internal/config"
	"litenvr/internal/services"
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"litenvr/internal/models"
)

func tokenStore(t *testing.T) *models.Store {
	t.Helper()
	s, err := models.OpenStore(filepath.Join(t.TempDir(), "litenvr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var testKey = []byte("0123456789abcdef0123456789abcdef")

const (
	testVersion = "9.9.9"
	testCommit  = "abc1234"
)

// newServer builds the handler with empty static assets.
func newServer(cfg *config.Config, reg *services.Registry, alarm *services.Alarm, store *models.Store) http.Handler {
	return New(Options{
		Config: cfg, Registry: reg, Alarm: alarm, Store: store,
		Version: testVersion, Commit: testCommit,
		Dist: http.FS(fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}), DocsHTML: []byte("docs"), OpenAPI: []byte("openapi"),
	})
}

func TestInfoReportsVersionAndCommit(t *testing.T) {
	h, _, _ := testServer(t, false)
	rec := do(h, http.MethodGet, "/api/info", basicAdmin)
	if rec.Code != http.StatusOK {
		t.Fatalf("info got %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["version"] != testVersion || got["commit"] != testCommit {
		t.Fatalf("version/commit = %v/%v, want %s/%s", got["version"], got["commit"], testVersion, testCommit)
	}
}
