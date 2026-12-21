package services

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"litenvr/internal/config"
	"litenvr/internal/models"
)

// testCamera builds a camera whose files live in a temp folder.
func testCamera(t *testing.T, mode string, pre, post int) *Camera {
	t.Helper()
	rec := models.CameraRecord{CameraConfig: models.CameraConfig{
		Name: "cam", RecordMode: mode, Motion: models.MotionConfig{PreSeconds: pre, PostSeconds: post},
	}}
	return newCamera(rec, t.TempDir(), "", 60, Hooks{})
}

// putSegment writes a recording that started at start and ended at end.
func putSegment(t *testing.T, c *Camera, start, end time.Time, size int) string {
	t.Helper()
	p := filepath.Join(c.dir, start.Format("20060102-150405")+".mp4")
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, end, end); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestCleanOnceDeletesSegmentsPastRetention(t *testing.T) {
	c := testCamera(t, "continuous", 5, 10)
	now := time.Now()
	old := putSegment(t, c, now.AddDate(0, 0, -8), now.AddDate(0, 0, -8).Add(5*time.Minute), 10)
	recent := putSegment(t, c, now.Add(-time.Hour), now.Add(-55*time.Minute), 10)
	cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{}, []*Camera{c})
	if exists(old) {
		t.Error("segment older than the retention was kept")
	}
	if !exists(recent) {
		t.Error("recent segment was deleted")
	}
}

func TestCleanOnceNeverDeletesTheSegmentBeingWritten(t *testing.T) {
	c := testCamera(t, "continuous", 5, 10)
	now := time.Now()
	// still growing: modified a few seconds ago, so Recording is true even though it started before the cutoff
	live := putSegment(t, c, now.AddDate(0, 0, -8), now.Add(-2*time.Second), 10)
	cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{}, []*Camera{c})
	if !exists(live) {
		t.Error("the segment still being written was deleted")
	}
}

func TestCleanOnceMotionModeKeepsOnlySegmentsWithEvents(t *testing.T) {
	c := testCamera(t, "motion", 5, 10)
	now := time.Now()
	withEvent := putSegment(t, c, now.Add(-3*time.Hour), now.Add(-3*time.Hour+5*time.Minute), 10)
	without := putSegment(t, c, now.Add(-2*time.Hour), now.Add(-2*time.Hour+5*time.Minute), 10)
	tooRecent := putSegment(t, c, now.Add(-2*time.Minute), now.Add(-time.Minute), 10) // inside the grace period
	c.appendEvent(models.Event{Start: now.Add(-3*time.Hour + time.Minute), End: now.Add(-3*time.Hour + 2*time.Minute), Kind: models.EventMotion})
	cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{}, []*Camera{c})
	if !exists(withEvent) {
		t.Error("segment with motion was deleted")
	}
	if exists(without) {
		t.Error("segment without motion was kept in motion mode")
	}
	if !exists(tooRecent) {
		t.Error("segment inside the grace period was deleted (an event right after could still save it)")
	}
}

func TestCleanOnceContinuousModeKeepsSegmentsWithoutEvents(t *testing.T) {
	c := testCamera(t, "continuous", 5, 10)
	now := time.Now()
	p := putSegment(t, c, now.Add(-2*time.Hour), now.Add(-2*time.Hour+5*time.Minute), 10)
	cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{}, []*Camera{c})
	if !exists(p) {
		t.Error("continuous recording was deleted for having no motion")
	}
}

func TestCleanOnceDiskLimitDeletesOldestFirstAcrossCameras(t *testing.T) {
	a, b := testCamera(t, "continuous", 5, 10), testCamera(t, "continuous", 5, 10)
	now := time.Now()
	oldest := putSegment(t, a, now.Add(-5*time.Hour), now.Add(-5*time.Hour+time.Minute), 1000)
	middle := putSegment(t, b, now.Add(-4*time.Hour), now.Add(-4*time.Hour+time.Minute), 1000)
	newest := putSegment(t, a, now.Add(-3*time.Hour), now.Add(-3*time.Hour+time.Minute), 1000)
	// limit of ~2000 bytes with 3000 on disk: only the oldest has to go
	cleanOnce(&config.Config{RetentionDays: 7, MaxDiskGB: 2000.0 / (1 << 30)}, models.RetentionSettings{}, []*Camera{a, b})
	if exists(oldest) {
		t.Error("the oldest segment survived the disk limit")
	}
	if !exists(middle) || !exists(newest) {
		t.Error("newer segments were deleted although the limit was already met")
	}
}

func TestCleanOnceRemovesOldSnapshotsAndEventFiles(t *testing.T) {
	c := testCamera(t, "continuous", 5, 10)
	now := time.Now()
	snapDir := filepath.Join(c.dir, "snapshots")
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldSnap, newSnap := filepath.Join(snapDir, "old.jpg"), filepath.Join(snapDir, "new.jpg")
	for _, p := range []string{oldSnap, newSnap} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	oldT := now.AddDate(0, 0, -9)
	os.Chtimes(oldSnap, oldT, oldT)
	oldEvents, newEvents := c.eventFile(oldT), c.eventFile(now)
	os.WriteFile(oldEvents, []byte("{}\n"), 0o644)
	os.WriteFile(newEvents, []byte("{}\n"), 0o644)

	cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{}, []*Camera{c})
	if exists(oldSnap) || !exists(newSnap) {
		t.Errorf("snapshots: old kept=%v new kept=%v", exists(oldSnap), exists(newSnap))
	}
	if exists(oldEvents) || !exists(newEvents) {
		t.Errorf("event files: old kept=%v new kept=%v", exists(oldEvents), exists(newEvents))
	}
}
