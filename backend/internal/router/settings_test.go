package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func putJSON(h http.Handler, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	basicAdmin(r)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestSettingsSaveAndReadBack(t *testing.T) {
	h, _, store := testServer(t, false)
	if rec := putJSON(h, "/api/settings", `{"default_days": 14, "cleanup_cron": "0 3 * * *"}`); rec.Code != http.StatusOK {
		t.Fatalf("put got %d %s", rec.Code, rec.Body)
	}
	var got map[string]any
	json.Unmarshal(do(h, http.MethodGet, "/api/settings", basicAdmin).Body.Bytes(), &got)
	if got["default_days"] != 14.0 || got["cleanup_cron"] != "0 3 * * *" {
		t.Fatalf("got %v", got)
	}
	// an absent field stays as it was
	putJSON(h, "/api/settings", `{"cleanup_cron": ""}`)
	if r, _ := store.Retention(); r.DefaultDays != 14 || r.CleanupCron != "" {
		t.Fatalf("partial update: %+v", r)
	}
	var info map[string]any
	json.Unmarshal(do(h, http.MethodGet, "/api/info", basicAdmin).Body.Bytes(), &info)
	if info["retention_days"] != 14.0 {
		t.Fatalf("info reports %v days", info["retention_days"])
	}
}

func TestSettingsRejectsInvalidValues(t *testing.T) {
	h, _, store := testServer(t, false)
	for _, body := range []string{`{"cleanup_cron": "tomorrow"}`, `{"default_days": -1}`,
		`{"default_days": 4000}`, `{"cameras": {"ghost": 3}}`, `{`} {
		if rec := putJSON(h, "/api/settings", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s got %d", body, rec.Code)
		}
	}
	if r, _ := store.Retention(); r.DefaultDays != 0 || r.CleanupCron != "" || len(r.Cameras) != 0 {
		t.Fatalf("something was saved: %+v", r)
	}
}

func TestSettingsNeedsLogin(t *testing.T) {
	h, _, _ := testServer(t, false)
	if rec := do(h, http.MethodGet, "/api/settings", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestRestoreBringsBackRetention(t *testing.T) {
	e := newEnv(t)
	body := `{"app":"litenvr","cameras":[],"settings":{"retention_days":"21","cleanup_cron":"0 4 * * *","retention_days:ghost":"3"}}`
	if w := e.call(http.MethodPost, "/api/restore", body); w.Code != http.StatusOK {
		t.Fatalf("restore got %d %s", w.Code, w.Body)
	}
	var got struct {
		DefaultDays int    `json:"default_days"`
		CleanupCron string `json:"cleanup_cron"`
		Cameras     []any  `json:"cameras"`
	}
	json.Unmarshal(e.call(http.MethodGet, "/api/settings", "").Body.Bytes(), &got)
	if got.DefaultDays != 21 || got.CleanupCron != "0 4 * * *" || len(got.Cameras) != 0 {
		t.Fatalf("got %+v", got)
	}
}
