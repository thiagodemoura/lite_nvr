package services

import (
	"path/filepath"
	"testing"

	"litenvr/internal/models"
)

func alarmStore(t *testing.T) *models.Store {
	t.Helper()
	s, err := models.OpenStore(filepath.Join(t.TempDir(), "litenvr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// alarmWithCamera returns an alarm watching one camera with alerts on; set cam.motion to simulate movement.
func alarmWithCamera(t *testing.T) (*Alarm, *Camera, *models.Store) {
	t.Helper()
	store := alarmStore(t)
	cam := newCamera(models.CameraRecord{
		CameraConfig: models.CameraConfig{Name: "cam", Title: "Cam"}, Enabled: true, AlertsEnabled: true,
	}, t.TempDir(), "", 60, Hooks{})
	reg := &Registry{byName: map[string]*Camera{"cam": cam}, list: []*Camera{cam}}
	a := NewAlarm(store, filepath.Join(t.TempDir(), "state.json"))
	a.SetRegistry(reg)
	return a, cam, store
}

func TestAlarmCommandAcceptsHomeAssistantPayloads(t *testing.T) {
	a, _, _ := alarmWithCamera(t)
	for cmd, want := range map[string]string{
		"ARM_AWAY": "armed_away", " arm_home ": "armed_home", "DISARM": "disarmed",
	} {
		if err := a.Command(cmd); err != nil {
			t.Fatalf("%q: %v", cmd, err)
		}
		if got := a.State(); got != want {
			t.Errorf("after %q state = %s, want %s", cmd, got, want)
		}
	}
}

func TestAlarmCommandRejectsUnknown(t *testing.T) {
	a, _, _ := alarmWithCamera(t)
	if err := a.Command("EXPLODE"); err == nil {
		t.Fatal("unknown command accepted")
	}
	if a.Mode() != "disarmed" {
		t.Errorf("mode changed to %s after a rejected command", a.Mode())
	}
}

func TestAlarmTriggersOnlyWhenArmed(t *testing.T) {
	a, cam, _ := alarmWithCamera(t)
	cam.motion = true
	if got := a.State(); got != "disarmed" {
		t.Errorf("disarmed alarm with motion = %s, want disarmed", got)
	}
	a.Command("ARM_AWAY")
	if got := a.State(); got != "triggered" {
		t.Errorf("armed alarm with motion = %s, want triggered", got)
	}
	cam.motion = false
	if got := a.State(); got != "armed_away" {
		t.Errorf("armed alarm without motion = %s, want armed_away", got)
	}
}

func TestAlarmIgnoresCamerasWithAlertsOff(t *testing.T) {
	a, cam, _ := alarmWithCamera(t)
	cam.alertsOn = false
	cam.motion = true
	a.Command("ARM_HOME")
	if got := a.State(); got != "armed_home" {
		t.Errorf("state = %s, want armed_home (alerts are off for the camera)", got)
	}
}

func TestAlarmArmedStateSurvivesRestart(t *testing.T) {
	a, _, store := alarmWithCamera(t)
	a.Command("ARM_AWAY")
	if got := NewAlarm(store, filepath.Join(t.TempDir(), "state.json")).Mode(); got != "armed_away" {
		t.Errorf("restored mode = %s, want armed_away", got)
	}
	a.Command("DISARM")
	if got := NewAlarm(store, filepath.Join(t.TempDir(), "state.json")).Mode(); got != "disarmed" {
		t.Errorf("restored mode = %s, want disarmed", got)
	}
}

func TestAlarmPublishesOnlyChanges(t *testing.T) {
	a, cam, _ := alarmWithCamera(t)
	var seen []string
	a.onChange = func(s string) { seen = append(seen, s) }
	a.Command("ARM_AWAY") // armed_away
	a.Refresh()           // no change
	cam.motion = true
	a.Refresh() // triggered
	a.Refresh() // no change
	want := []string{"armed_away", "triggered"}
	if len(seen) != len(want) || seen[0] != want[0] || seen[1] != want[1] {
		t.Fatalf("published %v, want %v", seen, want)
	}
}
