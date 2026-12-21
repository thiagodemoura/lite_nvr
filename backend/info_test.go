package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"litenvr/internal/config"
)

// The UI footer shows the version and commit; the commit comes from the build (-ldflags -X main.commit=...),
// so this test guards the wiring between the variables in main and the info route.
func TestInfoReportsVersionAndBuildCommit(t *testing.T) {
	old := commit
	commit = "abc1234"
	defer func() { commit = old }()

	rec := httptest.NewRecorder()
	handler(&config.Config{}, nil, nil, nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/info", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("info got %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["version"] != version || got["commit"] != "abc1234" {
		t.Fatalf("version/commit = %v/%v, want %s/abc1234", got["version"], got["commit"], version)
	}
}
