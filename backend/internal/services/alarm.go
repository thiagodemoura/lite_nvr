package services

// The alarm panel, in the style of Agent DVR: when armed, motion on a camera
// with alerts on changes the state to "triggered" and saves a photo.

import (
	"encoding/json"
	"fmt"
	"litenvr/internal/models"
	"log"
	"os"
	"strings"
	"sync"
)

const (
	alarmDisarmed  = "disarmed"
	alarmArmedAway = "armed_away"
	alarmArmedHome = "armed_home"
	alarmTriggered = "triggered"
)

type Alarm struct {
	store    *models.Store
	reg      *Registry
	onChange func(state string)

	mu        sync.Mutex
	mode      string
	published string
	alerting  map[string]bool
}

// SetRegistry gives the alarm the cameras it watches.
func (a *Alarm) SetRegistry(reg *Registry) { a.reg = reg }

func NewAlarm(store *models.Store, legacyFile string) *Alarm {
	a := &Alarm{store: store, mode: alarmDisarmed, alerting: map[string]bool{}}
	// migrates the previous version's state.json
	if raw, err := os.ReadFile(legacyFile); err == nil {
		var st struct {
			Alarm string `json:"alarm"`
		}
		if json.Unmarshal(raw, &st) == nil && store.Setting("alarm") == "" {
			store.SetSetting("alarm", st.Alarm)
		}
		os.Rename(legacyFile, legacyFile+".importado")
	}
	// The armed state survives restarts (an alarm must not disarm by itself).
	if m := store.Setting("alarm"); m == alarmArmedAway || m == alarmArmedHome {
		a.mode = m
		log.Printf("alarme restaurado: %s", a.mode)
	}
	return a
}

// Command accepts ARM_AWAY, ARM_HOME or DISARM (the same payloads as Home Assistant).
func (a *Alarm) Command(cmd string) error {
	var mode string
	switch strings.ToUpper(strings.TrimSpace(cmd)) {
	case "ARM_AWAY":
		mode = alarmArmedAway
	case "ARM_HOME":
		mode = alarmArmedHome
	case "DISARM":
		mode = alarmDisarmed
	default:
		return fmt.Errorf("comando de alarme desconhecido: %q", cmd)
	}
	a.mu.Lock()
	a.mode = mode
	a.alerting = map[string]bool{}
	a.mu.Unlock()
	if err := a.store.SetSetting("alarm", mode); err != nil {
		log.Printf("alarme: não consegui salvar o estado: %v", err)
	}
	log.Printf("alarme: %s", mode)
	a.Refresh()
	return nil
}

func (a *Alarm) Mode() string { a.mu.Lock(); defer a.mu.Unlock(); return a.mode }

// State is the state shown in Home Assistant.
func (a *Alarm) State() string {
	a.mu.Lock()
	mode := a.mode
	a.mu.Unlock()
	if mode == alarmDisarmed {
		return mode
	}
	for _, c := range a.reg.All() {
		if c.Alerting() {
			return alarmTriggered
		}
	}
	return mode
}

// Refresh recomputes the state; it saves a photo when a camera starts alerting.
func (a *Alarm) Refresh() {
	if a.reg == nil {
		return
	}
	armed := a.Mode() != alarmDisarmed
	var newAlerts []*Camera
	a.mu.Lock()
	for _, c := range a.reg.All() {
		on := armed && c.Alerting()
		if on && !a.alerting[c.Name()] {
			newAlerts = append(newAlerts, c)
		}
		a.alerting[c.Name()] = on
	}
	a.mu.Unlock()
	for _, c := range newAlerts {
		log.Printf("ALARME: movimento em %s", c.cfg.Title)
		c.SaveSnapshot()
	}
	st := a.State()
	a.mu.Lock()
	changed := st != a.published
	a.published = st
	a.mu.Unlock()
	if changed && a.onChange != nil {
		a.onChange(st)
	}
}
