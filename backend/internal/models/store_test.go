package models

import (
	"path/filepath"
	"testing"
)

func TestNormalizeCamera(t *testing.T) {
	cc := CameraConfig{Name: "sala", RecordURL: "rtsp://u:p@10.0.0.2/live"}
	if err := NormalizeCamera(&cc); err != nil {
		t.Fatal(err)
	}
	if cc.RecordURL != "rtsp://10.0.0.2/live" || cc.SubURL != cc.RecordURL || cc.Username != "u" || cc.Password != "p" {
		t.Fatalf("normalize: %+v", cc)
	}
	if cc.RecordMode != "motion" || !*cc.Motion.Enabled || !*cc.Alerts {
		t.Fatalf("padrões: %+v", cc)
	}
	for _, bad := range []CameraConfig{
		{Name: "Sala!", RecordURL: "rtsp://x"},
		{Name: "a", RecordURL: "file:///etc/passwd"},
		{Name: "a", RecordURL: "rtsp://x", StoragePath: "/etc/cam"},
		{Name: "a", RecordURL: "rtsp://x", StoragePath: "relativo/cam"},
		{Name: "a", RecordURL: "rtsp://x", RecordMode: "sempre"},
	} {
		if NormalizeCamera(&bad) == nil {
			t.Fatalf("deveria recusar: %+v", bad)
		}
	}
}

func TestStore(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cc := CameraConfig{Name: "sala", Title: "Sala", RecordURL: "rtsp://10.0.0.2/live", Username: "admin", Password: "x"}
	if err := NormalizeCamera(&cc); err != nil {
		t.Fatal(err)
	}
	cc.Motion.ThresholdPct = 2.5
	if err := s.SaveCamera(CameraRecord{CameraConfig: cc, Source: "ui", Enabled: true, MotionEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFlag("sala", "record", true); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetCamera("sala")
	if err != nil {
		t.Fatal(err)
	}
	if !got.RecordEnabled || got.AlertsEnabled || got.Password != "x" || got.Motion.ThresholdPct != 2.5 {
		t.Fatalf("leitura: %+v", got)
	}
	if _, err := s.GetCamera("nada"); err != ErrNotFound {
		t.Fatalf("esperava errNotFound, veio %v", err)
	}
	s.SetSetting("alarm", "armed_away")
	if s.Setting("alarm") != "armed_away" {
		t.Fatal("setting")
	}
	if err := s.Snapshot(filepath.Join(t.TempDir(), "copia.db")); err != nil {
		t.Fatal(err)
	}
}
