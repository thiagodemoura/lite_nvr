package models

// How long recordings are kept and when the cleanup runs, as set on the Settings screen.
// Stored in the settings table, apart from the camera definition: changing a value does
// not restart a camera, and cameras from the configuration file can have one too.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	MaxRetentionDays = 3650

	keyRetention  = "retention_days"
	keyCameraDays = "retention_days:" // + camera name
	keyCron       = "cleanup_cron"
)

type RetentionSettings struct {
	DefaultDays int            // 0 = the value from the configuration
	Cameras     map[string]int // days per camera; absent or 0 = default
	CleanupCron string         // "" = every cleanup_seconds
}

// Days returns how long a camera's recordings are kept.
func (r RetentionSettings) Days(camera string, configDays int) int {
	if d := r.Cameras[camera]; d > 0 {
		return d
	}
	if r.DefaultDays > 0 {
		return r.DefaultDays
	}
	return configDays
}

// ParseCron reads a 5-field cron expression (or @daily, @hourly...) in local time.
func ParseCron(expr string) (cron.Schedule, error) {
	// @every takes any interval, down to seconds: a rescan of every folder that often is never wanted
	if strings.HasPrefix(expr, "@every") {
		return nil, fmt.Errorf("agendamento cron inválido %q: use 5 campos ou @daily, @hourly...", expr)
	}
	s, err := cron.ParseStandard(expr)
	if err != nil {
		return nil, fmt.Errorf("agendamento cron inválido %q: %v", expr, err)
	}
	if s.Next(time.Now()).IsZero() {
		return nil, fmt.Errorf("o agendamento cron %q nunca executa", expr)
	}
	return s, nil
}

func (r RetentionSettings) Validate() error {
	check := func(d int) error {
		if d < 0 || d > MaxRetentionDays {
			return fmt.Errorf("a retenção deve ficar entre 1 e %d dias", MaxRetentionDays)
		}
		return nil
	}
	if err := check(r.DefaultDays); err != nil {
		return err
	}
	for _, d := range r.Cameras {
		if err := check(d); err != nil {
			return err
		}
	}
	if r.CleanupCron == "" {
		return nil
	}
	_, err := ParseCron(r.CleanupCron)
	return err
}

// RetentionFromSettings reads the retention keys out of the settings table (or a backup).
// present reports whether any of them was there.
func RetentionFromSettings(all map[string]string) (r RetentionSettings, present bool) {
	r.Cameras = map[string]int{}
	for k, v := range all {
		n, _ := strconv.Atoi(v)
		switch {
		case k == keyRetention:
			r.DefaultDays = n
		case k == keyCron:
			r.CleanupCron = v
		case strings.HasPrefix(k, keyCameraDays):
			r.Cameras[strings.TrimPrefix(k, keyCameraDays)] = n
		default:
			continue
		}
		present = true
	}
	return r, present
}

// Retention reads the saved values. The error matters: a cleanup that took a failed
// read for "nothing saved" could delete recordings that should be kept.
func (s *Store) Retention() (RetentionSettings, error) {
	all, err := s.allSettings()
	if err != nil {
		return RetentionSettings{}, err
	}
	r, _ := RetentionFromSettings(all)
	return r, nil
}

// allSettings is Settings with the read error, for who must not mistake it for "nothing saved".
func (s *Store) allSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		all[k] = v
	}
	return all, rows.Err()
}

// SaveRetention replaces all the retention values.
func (s *Store) SaveRetention(r RetentionSettings) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM settings WHERE key IN (?, ?) OR substr(key, 1, ?) = ?`,
		keyRetention, keyCron, len(keyCameraDays), keyCameraDays); err != nil {
		return err
	}
	values := map[string]string{keyCron: r.CleanupCron}
	if r.DefaultDays > 0 {
		values[keyRetention] = strconv.Itoa(r.DefaultDays)
	}
	for name, d := range r.Cameras {
		if d > 0 {
			values[keyCameraDays+name] = strconv.Itoa(d)
		}
	}
	for k, v := range values {
		if v == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}
