package main

// Painel de alarme, no estilo do Agent DVR: armado, um movimento numa câmera
// com alertas ligados muda o estado para "triggered" e salva uma foto.

import (
	"encoding/json"
	"fmt"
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
	store    *Store
	reg      *Registry
	onChange func(state string)

	mu        sync.Mutex
	mode      string
	published string
	alerting  map[string]bool
}

func newAlarm(store *Store, legacyFile string) *Alarm {
	a := &Alarm{store: store, mode: alarmDisarmed, alerting: map[string]bool{}}
	// migra o state.json da versão anterior
	if raw, err := os.ReadFile(legacyFile); err == nil {
		var st struct {
			Alarm string `json:"alarm"`
		}
		if json.Unmarshal(raw, &st) == nil && store.Setting("alarm") == "" {
			store.SetSetting("alarm", st.Alarm)
		}
		os.Rename(legacyFile, legacyFile+".importado")
	}
	// O estado armado sobrevive a reinícios (um alarme não deve desarmar sozinho).
	if m := store.Setting("alarm"); m == alarmArmedAway || m == alarmArmedHome {
		a.mode = m
		log.Printf("alarme restaurado: %s", a.mode)
	}
	return a
}

// Command aceita ARM_AWAY, ARM_HOME ou DISARM (os mesmos payloads do Home Assistant).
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

// State é o estado mostrado no Home Assistant.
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

// Refresh recalcula o estado; salva uma foto quando uma câmera começa a alertar.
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
