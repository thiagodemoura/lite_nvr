package router

import (
	"net/http"
	"strings"
	"testing"
)

func TestDetectionSettingsAPI(t *testing.T) {
	e := newEnv(t)
	addCamera(t, e, "door", "")
	body := `{"detect":{"mode":"label","objects":["person"],"min_confidence":60,"alarm_only_on_match":false},
	  "camera_detect":{"door":{"mode":"filter","objects":["animal"],"min_confidence":40,"alarm_only_on_match":true}}}`
	if w := e.call(http.MethodPut, "/api/settings", body); w.Code != http.StatusOK {
		t.Fatalf("put got %d %s", w.Code, w.Body)
	}
	got := e.call(http.MethodGet, "/api/settings", "").Body.String()
	for _, want := range []string{`"detector_available":false`, `"mode":"label"`, `"mode":"filter"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	// null puts the camera back on the default
	if w := e.call(http.MethodPut, "/api/settings", `{"camera_detect":{"door":null}}`); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"mode":"filter"`) {
		t.Errorf("reset: %d %s", w.Code, w.Body)
	}
	for _, bad := range []string{`{"detect":{"mode":"x","objects":["person"],"min_confidence":50}}`,
		`{"camera_detect":{"ghost":null}}`} {
		if w := e.call(http.MethodPut, "/api/settings", bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s got %d", bad, w.Code)
		}
	}
}
