package services

import (
	"context"
	"testing"

	"litenvr/internal/config"
	"litenvr/internal/models"
)

// newTestRegistry builds a registry on a temp database and folders. FFmpeg does not exist,
// so cameras start and fail quietly, which is enough to test the bookkeeping.
func newTestRegistry(t *testing.T, cams ...models.CameraConfig) (*Registry, *models.Store) {
	t.Helper()
	store := alarmStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cfg := &config.Config{RecordingsDir: t.TempDir(), FFmpeg: "ffmpeg-does-not-exist", SegmentSeconds: 60, Cameras: cams}
	reg := NewRegistry(ctx, cfg, store, Hooks{})
	t.Cleanup(func() { cancel(); reg.Wait() })
	return reg, store
}

func cam(name string) models.CameraConfig {
	return models.CameraConfig{Name: name, RecordURL: "rtsp://192.168.1.10/" + name, Username: "u", Password: "secret"}
}

func TestRegistryAddStoresStartsAndAnnounces(t *testing.T) {
	reg, store := newTestRegistry(t)
	var announced []string
	reg.OnAdd = func(c *Camera) { announced = append(announced, c.Name()) }

	c, err := reg.Add(cam("sala"))
	if err != nil {
		t.Fatal(err)
	}
	if reg.Get("sala") != c || len(reg.All()) != 1 {
		t.Fatal("camera not registered")
	}
	rec, err := store.GetCamera("sala")
	if err != nil || rec.Source != "ui" || !rec.Enabled {
		t.Fatalf("stored record = %+v, %v", rec, err)
	}
	if len(announced) != 1 || announced[0] != "sala" {
		t.Errorf("OnAdd calls = %v", announced)
	}
}

func TestRegistryAddRejectsDuplicatesAndInvalidCameras(t *testing.T) {
	reg, _ := newTestRegistry(t)
	if _, err := reg.Add(cam("sala")); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Add(cam("sala")); err == nil {
		t.Error("duplicate name accepted")
	}
	if _, err := reg.Add(models.CameraConfig{Name: "Bad Name", RecordURL: "rtsp://x/y"}); err == nil {
		t.Error("invalid name accepted")
	}
	if _, err := reg.Add(models.CameraConfig{Name: "nourl"}); err == nil {
		t.Error("camera without URL accepted")
	}
	if len(reg.All()) != 1 {
		t.Errorf("registry has %d cameras, want 1", len(reg.All()))
	}
}

func TestRegistryUpdateKeepsPasswordAndControls(t *testing.T) {
	reg, store := newTestRegistry(t)
	reg.Add(cam("sala"))
	reg.Get("sala").SetFlag("record", true)

	edited := cam("sala")
	edited.Title, edited.Password = "Living room", "" // empty password = keep the current one
	if _, err := reg.Update("sala", edited); err != nil {
		t.Fatal(err)
	}
	rec, _ := store.GetCamera("sala")
	if rec.Password != "secret" || rec.Title != "Living room" || !rec.RecordEnabled {
		t.Errorf("after update: password=%q title=%q record=%v", rec.Password, rec.Title, rec.RecordEnabled)
	}
	if len(reg.All()) != 1 {
		t.Errorf("update left %d cameras running, want 1", len(reg.All()))
	}
}

func TestRegistryRefusesToChangeOrRemoveConfigCameras(t *testing.T) {
	cfgCam := cam("fixa")
	if err := models.NormalizeCamera(&cfgCam); err != nil {
		t.Fatal(err)
	}
	reg, _ := newTestRegistry(t, cfgCam)
	if err := reg.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Update("fixa", cam("fixa")); err == nil {
		t.Error("camera from the config file was updated")
	}
	if err := reg.Remove("fixa"); err == nil {
		t.Error("camera from the config file was removed")
	}
	if reg.Get("fixa") == nil {
		t.Error("camera from the config file disappeared")
	}
}

func TestRegistryRemoveStopsAndForgets(t *testing.T) {
	reg, store := newTestRegistry(t)
	var removed []string
	reg.OnRemove = func(n string) { removed = append(removed, n) }
	reg.Add(cam("sala"))
	if err := reg.Remove("sala"); err != nil {
		t.Fatal(err)
	}
	if reg.Get("sala") != nil || len(reg.All()) != 0 {
		t.Error("camera still registered")
	}
	if _, err := store.GetCamera("sala"); err == nil {
		t.Error("camera still in the database")
	}
	if len(removed) != 1 || removed[0] != "sala" {
		t.Errorf("OnRemove calls = %v", removed)
	}
	if err := reg.Remove("sala"); err == nil {
		t.Error("removing an unknown camera succeeded")
	}
}

func TestRegistryLoadSyncsConfigFileWithDatabase(t *testing.T) {
	a, b := cam("a"), cam("b")
	models.NormalizeCamera(&a)
	models.NormalizeCamera(&b)
	reg, store := newTestRegistry(t, a, b)
	// a camera from a previous config file that is no longer there
	old := models.CameraRecord{CameraConfig: cam("antiga"), Source: "config", Enabled: true}
	models.NormalizeCamera(&old.CameraConfig)
	if err := store.SaveCamera(old); err != nil {
		t.Fatal(err)
	}
	if err := reg.Load(); err != nil {
		t.Fatal(err)
	}
	if len(reg.All()) != 2 || reg.Get("a") == nil || reg.Get("b") == nil {
		t.Errorf("running cameras = %d, want a and b", len(reg.All()))
	}
	if _, err := store.GetCamera("antiga"); err == nil {
		t.Error("camera that left the config file stayed in the database")
	}
}

func TestRegistryRestoreMergeAndReplace(t *testing.T) {
	reg, store := newTestRegistry(t)
	reg.Add(cam("fica"))
	reg.Add(cam("sai"))

	backup := models.Backup{App: "litenvr", Cameras: []models.CameraRecord{
		{CameraConfig: models.CameraConfig{Name: "fica", RecordURL: "rtsp://192.168.1.10/novo", Title: "Renamed"}}, // no password in the backup
		{CameraConfig: cam("nova")},
	}}
	stats, err := reg.Restore(backup, "merge")
	if err != nil {
		t.Fatal(err)
	}
	if stats["criadas"] != 1 || stats["atualizadas"] != 1 || stats["removidas"] != 0 {
		t.Errorf("merge stats = %v", stats)
	}
	rec, _ := store.GetCamera("fica")
	if rec.Password != "secret" || rec.Title != "Renamed" {
		t.Errorf("merge: password=%q title=%q (blank password must keep the current one)", rec.Password, rec.Title)
	}
	if reg.Get("sai") == nil {
		t.Error("merge removed a camera that is not in the backup")
	}

	stats, err = reg.Restore(backup, "replace")
	if err != nil {
		t.Fatal(err)
	}
	if stats["removidas"] != 1 || reg.Get("sai") != nil {
		t.Errorf("replace stats = %v, sai still running = %v", stats, reg.Get("sai") != nil)
	}
}
