package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The UI footer shows the version and commit; the commit comes from the build (-ldflags -X main.commit=...).
func TestInfoReportsVersionAndBuildCommit(t *testing.T) {
	old := commit
	commit = "abc1234"
	defer func() { commit = old }()

	h, _, _ := testServer(t, false)
	rec := do(h, http.MethodGet, "/api/info", basicAdmin)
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
