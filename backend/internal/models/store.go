package models

// The SQLite database: cameras (address, username, password, whether it records...),
// the alarm state and other settings. A single file, at <data_dir>/litenvr.db.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// CameraRecord is a camera as it is saved in the database (definition + controls).
type CameraRecord struct {
	CameraConfig
	Enabled       bool   `json:"enabled"`
	RecordEnabled bool   `json:"record_enabled"`
	MotionEnabled bool   `json:"motion_enabled"`
	AlertsEnabled bool   `json:"alerts_enabled"`
	Source        string `json:"source"` // ui | config
}

type Store struct{ db *sql.DB }

var ErrNotFound = errors.New("câmera não encontrada")

const schema = `
CREATE TABLE IF NOT EXISTS cameras (
  name           TEXT PRIMARY KEY,
  title          TEXT NOT NULL DEFAULT '',
  record_url     TEXT NOT NULL,
  sub_url        TEXT NOT NULL DEFAULT '',
  username       TEXT NOT NULL DEFAULT '',
  password       TEXT NOT NULL DEFAULT '',
  record_mode    TEXT NOT NULL DEFAULT 'motion',
  storage_path   TEXT NOT NULL DEFAULT '',
  enabled        INTEGER NOT NULL DEFAULT 1,
  record_enabled INTEGER NOT NULL DEFAULT 0,
  motion_enabled INTEGER NOT NULL DEFAULT 1,
  alerts_enabled INTEGER NOT NULL DEFAULT 1,
  options        TEXT NOT NULL DEFAULT '{}',
  source         TEXT NOT NULL DEFAULT 'ui',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS tokens (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT NOT NULL,
  prefix       TEXT NOT NULL,
  hash         TEXT NOT NULL UNIQUE,
  created_by   TEXT NOT NULL,
  created_at   TEXT NOT NULL,
  expires_at   TEXT,
  last_used_at TEXT
);
PRAGMA user_version = 2;
`

func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// WAL: reads do not block writes; busy_timeout avoids "database is locked".
	db, err := sql.Open("sqlite3", "file:"+path+"?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer at a time; the usage volume here is small
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("banco %s: %w", path, err)
	}
	os.Chmod(path, 0o600) // holds the cameras' passwords
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// less-used options live in a JSON column, so the table does not change with every tweak
type cameraOptions struct {
	Audio     bool         `json:"audio,omitempty"`
	LiveFPS   int          `json:"live_fps,omitempty"`
	LiveWidth int          `json:"live_width,omitempty"`
	Motion    MotionConfig `json:"motion"`
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func now() string { return time.Now().Format(time.RFC3339) }

const camCols = `name, title, record_url, sub_url, username, password, record_mode, storage_path,
  enabled, record_enabled, motion_enabled, alerts_enabled, options, source`

func scanCamera(sc interface{ Scan(...any) error }) (CameraRecord, error) {
	var r CameraRecord
	var en, rec, mot, al int
	var opts string
	err := sc.Scan(&r.Name, &r.Title, &r.RecordURL, &r.SubURL, &r.Username, &r.Password, &r.RecordMode,
		&r.StoragePath, &en, &rec, &mot, &al, &opts, &r.Source)
	if err != nil {
		return r, err
	}
	r.Enabled, r.RecordEnabled, r.MotionEnabled, r.AlertsEnabled = en == 1, rec == 1, mot == 1, al == 1
	var o cameraOptions
	json.Unmarshal([]byte(opts), &o)
	r.Audio, r.LiveFPS, r.LiveWidth, r.Motion = o.Audio, o.LiveFPS, o.LiveWidth, o.Motion
	r.Motion.Enabled = boolPtr(r.MotionEnabled)
	r.Alerts = boolPtr(r.AlertsEnabled)
	return r, nil
}

func (s *Store) ListCameras() ([]CameraRecord, error) {
	rows, err := s.db.Query(`SELECT ` + camCols + ` FROM cameras ORDER BY created_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CameraRecord
	for rows.Next() {
		r, err := scanCamera(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetCamera(name string) (CameraRecord, error) {
	r, err := scanCamera(s.db.QueryRow(`SELECT `+camCols+` FROM cameras WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// SaveCamera inserts or updates the whole camera (definition and controls).
func (s *Store) SaveCamera(r CameraRecord) error {
	o := cameraOptions{Audio: r.Audio, LiveFPS: r.LiveFPS, LiveWidth: r.LiveWidth, Motion: r.Motion}
	o.Motion.Enabled = nil
	opts, _ := json.Marshal(o)
	ts := now()
	_, err := s.db.Exec(`INSERT INTO cameras (`+camCols+`, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET title=excluded.title, record_url=excluded.record_url,
		  sub_url=excluded.sub_url, username=excluded.username, password=excluded.password,
		  record_mode=excluded.record_mode, storage_path=excluded.storage_path, enabled=excluded.enabled,
		  record_enabled=excluded.record_enabled, motion_enabled=excluded.motion_enabled,
		  alerts_enabled=excluded.alerts_enabled, options=excluded.options, source=excluded.source,
		  updated_at=excluded.updated_at`,
		r.Name, r.Title, r.RecordURL, r.SubURL, r.Username, r.Password, r.RecordMode, r.StoragePath,
		b2i(r.Enabled), b2i(r.RecordEnabled), b2i(r.MotionEnabled), b2i(r.AlertsEnabled), string(opts), r.Source, ts, ts)
	return err
}

var flagColumns = map[string]string{"enabled": "enabled", "record": "record_enabled",
	"motion_detection": "motion_enabled", "alerts": "alerts_enabled"}

func (s *Store) SetFlag(name, flag string, on bool) error {
	col, ok := flagColumns[flag]
	if !ok {
		return fmt.Errorf("controle desconhecido: %s", flag)
	}
	_, err := s.db.Exec(`UPDATE cameras SET `+col+` = ?, updated_at = ? WHERE name = ?`, b2i(on), now(), name)
	return err
}

func (s *Store) DeleteCamera(name string) error {
	if _, err := s.db.Exec(`DELETE FROM cameras WHERE name = ?`, name); err != nil {
		return err
	}
	// a new camera with the same name must not inherit this one's retention
	_, err := s.db.Exec(`DELETE FROM settings WHERE key IN (?, ?)`, keyCameraDays+name, keyCameraDetect+name)
	return err
}

func (s *Store) Setting(key string) string {
	var v string
	s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) Settings() map[string]string {
	out := map[string]string{}
	rows, err := s.db.Query(`SELECT key, value FROM settings ORDER BY key`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

// Snapshot writes a consistent copy of the database (for backup), even while it is in use.
func (s *Store) Snapshot(dest string) error {
	os.Remove(dest)
	_, err := s.db.Exec(`VACUUM INTO ?`, dest)
	return err
}

// ---------- credentials ----------

// splitCreds takes the username and password out of the URL (rtsp://user:pass@host/...).
func SplitCreds(raw string) (clean, user, pass string) {
	i := strings.Index(raw, "://")
	if i < 0 {
		return raw, "", ""
	}
	rest := raw[i+3:]
	slash := strings.IndexAny(rest, "/?#")
	hostPart := rest
	if slash >= 0 {
		hostPart = rest[:slash]
	}
	at := strings.LastIndex(hostPart, "@")
	if at < 0 {
		return raw, "", ""
	}
	cred := hostPart[:at]
	clean = raw[:i+3] + rest[at+1:]
	user, pass, _ = strings.Cut(cred, ":")
	if u, err := url.PathUnescape(user); err == nil {
		user = u
	}
	if p, err := url.PathUnescape(pass); err == nil {
		pass = p
	}
	return clean, user, pass
}

// Check runs SQLite's integrity check and rewrites the schema version, so a database
// that can be read but not written is reported too.
func (s *Store) Check(ctx context.Context) error {
	var result string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New(result)
	}
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version))
	return err
}

// VolumeSeen tells whether the folder's volume marker was written before.
func (s *Store) VolumeSeen(dir string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key = ?`, "volume:"+dir).Scan(&n)
	return n > 0, err
}

func (s *Store) SetVolumeSeen(dir string) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, '1')`, "volume:"+dir)
	return err
}

func (s *Store) ForgetVolume(dir string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE key = ?`, "volume:"+dir)
	return err
}
