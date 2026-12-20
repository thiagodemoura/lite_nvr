package main

import (
	"path/filepath"
	"testing"
)

func TestSplitAndJoinCreds(t *testing.T) {
	clean, user, pass := splitCreds("rtsp://admin:s3nh%40%3Ax@192.168.1.5:554/cam/realmonitor?channel=1&subtype=0")
	if clean != "rtsp://192.168.1.5:554/cam/realmonitor?channel=1&subtype=0" || user != "admin" || pass != "s3nh@:x" {
		t.Fatalf("splitCreds: %q %q %q", clean, user, pass)
	}
	back := withCreds(clean, user, pass)
	if c2, u2, p2 := splitCreds(back); c2 != clean || u2 != user || p2 != pass {
		t.Fatalf("ida e volta falhou: %s", back)
	}
	if got, _, _ := splitCreds("rtsp://192.168.1.5/live"); got != "rtsp://192.168.1.5/live" {
		t.Fatalf("URL sem credenciais mudou: %s", got)
	}
	if withCreds("rtsp://h/x", "", "") != "rtsp://h/x" {
		t.Fatal("sem usuário não deve alterar a URL")
	}
}

func TestEffectiveURLExpandsOnlyConfigCameras(t *testing.T) {
	t.Setenv("SALA_KEY", "segredo")
	cfg := CameraConfig{Name: "sala", RecordURL: "rtsp://10.0.0.2/live", Username: "admin", Password: "${SALA_KEY}"}
	c := &Camera{cfg: cfg, source: "config"}
	if got := c.recordURL(); got != "rtsp://admin:segredo@10.0.0.2/live" {
		t.Fatalf("config: %s", got)
	}
	c.source = "ui" // a password typed in the UI may contain "$": do not expand it
	if _, _, pass := splitCreds(c.recordURL()); pass != "${SALA_KEY}" {
		t.Fatalf("ui: senha alterada: %q", pass)
	}
}

func TestNormalizeCamera(t *testing.T) {
	cc := CameraConfig{Name: "sala", RecordURL: "rtsp://u:p@10.0.0.2/live"}
	if err := normalizeCamera(&cc); err != nil {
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
		if normalizeCamera(&bad) == nil {
			t.Fatalf("deveria recusar: %+v", bad)
		}
	}
}

func TestMotionDetector(t *testing.T) {
	md := &motionDetector{pixDiff: 25}
	frame := make([]byte, motionW*motionH)
	for i := range frame {
		frame[i] = 100
	}
	md.feed(frame)
	if r, _ := md.feed(frame); r != 0 {
		t.Fatalf("imagem parada deu %.1f%%", r)
	}
	moved := append([]byte(nil), frame...)
	for y := 10; y < 20; y++ { // a 10x10 square changes
		for x := 10; x < 20; x++ {
			moved[y*motionW+x] = 250
		}
	}
	if r, light := md.feed(moved); r < 2 || light {
		t.Fatalf("movimento não detectado: %.1f%% luz=%v", r, light)
	}
	bright := make([]byte, len(frame))
	for i := range bright {
		bright[i] = 230
	}
	if _, light := md.feed(bright); !light {
		t.Fatal("mudança de luz geral deveria ser ignorada")
	}
}

func TestStore(t *testing.T) {
	s, err := openStore(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cc := CameraConfig{Name: "sala", Title: "Sala", RecordURL: "rtsp://10.0.0.2/live", Username: "admin", Password: "x"}
	if err := normalizeCamera(&cc); err != nil {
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
	if _, err := s.GetCamera("nada"); err != errNotFound {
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
