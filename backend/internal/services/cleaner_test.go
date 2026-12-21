package services

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"litenvr/internal/config"
	"litenvr/internal/models"
)

func TestCleanOnceUsesEachCamerasRetention(t *testing.T) {
	def, long := testCamera(t, "continuous", 5, 10), testCamera(t, "continuous", 5, 10)
	long.cfg.Name = "door"
	then := time.Now().AddDate(0, 0, -10)
	gone := putSegment(t, def, then, then.Add(time.Minute), 10)
	kept := putSegment(t, long, then, then.Add(time.Minute), 10)
	cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{Cameras: map[string]int{"door": 30}}, []*Camera{def, long})
	if exists(gone) {
		t.Error("camera on the default kept a 10-day-old segment")
	}
	if !exists(kept) {
		t.Error("camera with 30 days lost a 10-day-old segment")
	}
}

func TestCleanerAppliesANewScheduleWithoutWaitingForTheOldOne(t *testing.T) {
	store, err := models.OpenStore(filepath.Join(t.TempDir(), "litenvr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cfg := &config.Config{RetentionDays: 7, CleanupSeconds: 120}
	store.SaveRetention(models.RetentionSettings{CleanupCron: "0 0 1 1 *"}) // once a year
	cl := NewCleaner(cfg, store, NewRegistry(context.Background(), cfg, store, Hooks{}))
	cl.startDelay = 0
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { cl.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	waitFor := func(what string, ok func(time.Time) bool) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if ok(cl.NextRun()) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s: next run %v", what, cl.NextRun())
	}
	waitFor("yearly", func(n time.Time) bool { return n.Month() == time.January && n.Day() == 1 && n.Hour() == 0 })
	store.SaveRetention(models.RetentionSettings{CleanupCron: "* * * * *"})
	cl.Reload()
	waitFor("every minute", func(n time.Time) bool { return !n.IsZero() && time.Until(n) <= time.Minute })
}
