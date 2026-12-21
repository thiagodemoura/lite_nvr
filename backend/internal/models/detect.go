package models

// People and animal detection: what to look for and what to do with the answer.

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	DetectOff    = "off"
	DetectLabel  = "label"  // keep every motion clip, add labels
	DetectFilter = "filter" // keep only matches

	// Verdict stored on a motion event. Only NothingFound allows deleting.
	Matched      = "matched"
	NothingFound = "none"
	Unchecked    = "unchecked" // error, timeout or not enough looked at
	Pending      = "pending"   // still waiting for the answer

	keyDetect       = "detect"
	keyCameraDetect = "detect:" // + camera name
)

var animals = []string{"bird", "cat", "dog", "horse", "sheep", "cow", "elephant", "bear", "zebra", "giraffe"}

type DetectSettings struct {
	Mode             string   `json:"mode"`
	Objects          []string `json:"objects"`        // person, animal
	MinConfidence    int      `json:"min_confidence"` // percent
	AlarmOnlyOnMatch bool     `json:"alarm_only_on_match"`
}

// Prediction is one object the detector saw.
type Prediction struct {
	Label      string  `json:"label"`
	Confidence float64 `json:"confidence"` // 0-1
}

func DefaultDetect() DetectSettings {
	return DetectSettings{Mode: DetectOff, Objects: []string{"person", "animal"}, MinConfidence: 50}
}

func (d DetectSettings) Validate() error {
	if d.Mode != DetectOff && d.Mode != DetectLabel && d.Mode != DetectFilter {
		return errors.New("detecção: o modo deve ser off, label ou filter")
	}
	if len(d.Objects) == 0 {
		return errors.New("detecção: escolha pelo menos um objeto")
	}
	for _, o := range d.Objects {
		if o != "person" && o != "animal" {
			return errors.New("detecção: os objetos são person e animal")
		}
	}
	if d.MinConfidence < 1 || d.MinConfidence > 100 {
		return errors.New("detecção: a confiança mínima deve ficar entre 1 e 100")
	}
	return nil
}

// Matches returns the wanted labels among the predictions, without repeats.
func (d DetectSettings) Matches(preds []Prediction) []string {
	var out []string
	for _, p := range preds {
		kind := p.Label
		if slices.Contains(animals, kind) {
			kind = "animal"
		}
		if p.Confidence*100 >= float64(d.MinConfidence) && slices.Contains(d.Objects, kind) && !slices.Contains(out, p.Label) {
			out = append(out, p.Label)
		}
	}
	return out
}

// DetectionFromSettings reads the detection keys of the settings table (or a backup).
func DetectionFromSettings(all map[string]string) (def DetectSettings, cameras map[string]DetectSettings, present bool) {
	def, cameras = DefaultDetect(), map[string]DetectSettings{}
	for k, v := range all {
		var d DetectSettings
		name, isCamera := strings.CutPrefix(k, keyCameraDetect)
		if !isCamera && k != keyDetect {
			continue
		}
		if json.Unmarshal([]byte(v), &d) != nil || d.Validate() != nil {
			continue
		}
		present = true
		if isCamera {
			cameras[name] = d
		} else {
			def = d
		}
	}
	return def, cameras, present
}

func (s *Store) Detection() (DetectSettings, map[string]DetectSettings, error) {
	all, err := s.allSettings()
	if err != nil {
		return DefaultDetect(), nil, err
	}
	def, cameras, _ := DetectionFromSettings(all)
	return def, cameras, nil
}

// SaveDetection replaces the default and all the per-camera values.
func (s *Store) SaveDetection(def DetectSettings, cameras map[string]DetectSettings) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM settings WHERE key = ? OR substr(key, 1, ?) = ?`,
		keyDetect, len(keyCameraDetect), keyCameraDetect); err != nil {
		return err
	}
	values := map[string]DetectSettings{keyDetect: def}
	for name, d := range cameras {
		values[keyCameraDetect+name] = d
	}
	for k, d := range values {
		b, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)`, k, string(b)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
