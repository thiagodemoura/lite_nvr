package models

import (
	"path/filepath"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "litenvr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRetentionDaysPrecedence(t *testing.T) {
	r := RetentionSettings{Cameras: map[string]int{"door": 30}}
	if got := r.Days("sala", 7); got != 7 {
		t.Errorf("nothing saved: got %d, want the configuration's 7", got)
	}
	r.DefaultDays = 10
	if got := r.Days("sala", 7); got != 10 {
		t.Errorf("saved default: got %d, want 10", got)
	}
	if got := r.Days("door", 7); got != 30 {
		t.Errorf("camera value: got %d, want 30", got)
	}
}

func TestSaveRetentionRoundTripAndReset(t *testing.T) {
	s := testStore(t)
	s.SetSetting("other", "kept")
	want := RetentionSettings{DefaultDays: 14, Cameras: map[string]int{"door": 30, "sala": 0}, CleanupCron: "0 3 * * *"}
	if err := s.SaveRetention(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Retention()
	if err != nil {
		t.Fatal(err)
	}
	if got.DefaultDays != 14 || got.CleanupCron != "0 3 * * *" || len(got.Cameras) != 1 || got.Cameras["door"] != 30 {
		t.Fatalf("got %+v", got)
	}
	if err := s.SaveRetention(RetentionSettings{}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Retention()
	if got.DefaultDays != 0 || got.CleanupCron != "" || len(got.Cameras) != 0 || s.Setting("other") != "kept" {
		t.Fatalf("after reset: %+v other=%q", got, s.Setting("other"))
	}
}

func TestRetentionValidate(t *testing.T) {
	ok := []RetentionSettings{{}, {DefaultDays: 3650, CleanupCron: "@daily"}, {CleanupCron: "*/15 2-4 * * 1"}}
	bad := []RetentionSettings{{DefaultDays: -1}, {DefaultDays: 3651}, {Cameras: map[string]int{"a": -2}},
		{CleanupCron: "every day"}, {CleanupCron: "0 0 30 2 *"}, {CleanupCron: "* * * * * *"}, {CleanupCron: "@every 1s"}}
	for _, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	for _, r := range bad {
		if r.Validate() == nil {
			t.Errorf("%+v was accepted", r)
		}
	}
}

func TestDeleteCameraForgetsItsRetention(t *testing.T) {
	s := testStore(t)
	s.SaveRetention(RetentionSettings{Cameras: map[string]int{"door": 30, "sala": 3}})
	if err := s.DeleteCamera("door"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Retention()
	if _, ok := got.Cameras["door"]; ok || got.Cameras["sala"] != 3 {
		t.Fatalf("got %+v", got.Cameras)
	}
}
