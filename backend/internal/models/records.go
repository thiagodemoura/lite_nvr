package models

import (
	"time"
)

type Event struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Kind  string    `json:"kind"` // EventMotion | EventNoAnalysis
	Peak  float64   `json:"peak,omitempty"`
	// people and animal detection; empty = it was off
	Detection string   `json:"detection,omitempty"`
	Labels    []string `json:"labels,omitempty"`
}

type CameraStatus struct {
	Name          string     `json:"name"`
	Title         string     `json:"title"`
	RecordMode    string     `json:"record_mode"`
	Enabled       bool       `json:"enabled"`
	RecordEnabled bool       `json:"record_enabled"`
	MotionEnabled bool       `json:"motion_enabled"`
	AlertsEnabled bool       `json:"alerts_enabled"`
	Online        bool       `json:"online"`
	Recording     bool       `json:"recording"`
	Motion        bool       `json:"motion"`
	LastMotion    *time.Time `json:"last_motion,omitempty"`
	Error         string     `json:"error,omitempty"`
	Removable     bool       `json:"removable"`
}

// Event kinds. Event files written by older versions may still hold the
// Portuguese name of EventNoAnalysis; Events normalizes it on read.
const (
	EventMotion           = "motion"
	EventNoAnalysis       = "no_analysis"
	LegacyEventNoAnalysis = "sem_analise"
)

type Segment struct {
	File      string    `json:"file"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Size      int64     `json:"size"`
	Recording bool      `json:"recording"`
	Motion    bool      `json:"motion"`
}

type Backup struct {
	App             string            `json:"app"`
	Version         int               `json:"version"`
	ExportedAt      time.Time         `json:"exported_at"`
	IncludesSecrets bool              `json:"includes_secrets"`
	Cameras         []CameraRecord    `json:"cameras"`
	Settings        map[string]string `json:"settings"`
}
