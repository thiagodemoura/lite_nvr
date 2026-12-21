package services

import (
	"litenvr/internal/models"
	"os"
	"testing"
	"time"
)

// Events written by older versions used the Portuguese kind "sem_analise".
// They must be reported with the English kind, and new events are stored with it.
func TestEventsNormalizeLegacyKind(t *testing.T) {
	dir := t.TempDir()
	c := newCamera(models.CameraRecord{}, dir, "", 60, Hooks{})
	c.blindSince = time.Time{} // no live "no analysis" event
	now := time.Now()
	start := now.Add(-time.Hour)

	legacy := `{"start":"` + start.Format(time.RFC3339Nano) + `","end":"` + start.Add(time.Minute).Format(time.RFC3339Nano) + `","kind":"sem_analise"}` + "\n"
	if err := os.WriteFile(c.eventFile(start), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	c.appendEvent(models.Event{Start: start.Add(2 * time.Minute), End: start.Add(3 * time.Minute), Kind: models.EventNoAnalysis})

	evs := c.Events(start.Add(-time.Minute), now)
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(evs), evs)
	}
	for _, e := range evs {
		if e.Kind != "no_analysis" {
			t.Errorf("kind = %q, want no_analysis", e.Kind)
		}
	}
}
