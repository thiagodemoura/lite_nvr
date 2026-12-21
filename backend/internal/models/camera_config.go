package models

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

type CameraConfig struct {
	Name        string       `json:"name"`         // short id: sala, varanda...
	Title       string       `json:"title"`        // display name
	RecordURL   string       `json:"record_url"`   // main stream (recording), without username/password
	SubURL      string       `json:"sub_url"`      // secondary stream (live view and motion)
	Username    string       `json:"username"`     // camera username
	Password    string       `json:"password"`     // password / access key
	StoragePath string       `json:"storage_path"` // the recordings' own folder (optional)
	RecordMode  string       `json:"record_mode"`  // motion | continuous (when recording is on)
	Audio       bool         `json:"audio"`        // records audio (converts to AAC, uses CPU)
	Alerts      *bool        `json:"alerts"`       // motion triggers the alarm when armed (default: yes)
	LiveFPS     int          `json:"live_fps"`
	LiveWidth   int          `json:"live_width"`
	Motion      MotionConfig `json:"motion"`
}

type MotionConfig struct {
	Enabled      *bool   `json:"enabled"`
	ThresholdPct float64 `json:"threshold_pct"` // % of the image that must change
	PixelDiff    int     `json:"pixel_diff"`    // minimum difference per pixel (0-255)
	HoldSeconds  int     `json:"hold_seconds"`  // time without motion to end the event
	PreSeconds   int     `json:"pre_seconds"`   // margin kept before the event
	PostSeconds  int     `json:"post_seconds"`  // margin kept after the event
}

var nameRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

func boolPtr(b bool) *bool { return &b }

var allowedSchemes = []string{"rtsp://", "rtsps://", "http://", "https://", "rtmp://", "udp://", "srt://"}

func ValidURL(u string) bool {
	for _, p := range allowedSchemes {
		if strings.HasPrefix(strings.ToLower(u), p) {
			return true
		}
	}
	return false
}

// normalizeCamera validates the camera and fills in the defaults.
func NormalizeCamera(cam *CameraConfig) error {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	if !nameRe.MatchString(cam.Name) || cam.Name == "alarm" {
		return fmt.Errorf("nome de câmera inválido %q (use a-z, 0-9, _ ou -)", cam.Name)
	}
	cam.RecordURL, cam.SubURL = strings.TrimSpace(cam.RecordURL), strings.TrimSpace(cam.SubURL)
	// username and password live in their own fields, not inside the URL
	for _, u := range []*string{&cam.RecordURL, &cam.SubURL} {
		if clean, user, pass := SplitCreds(*u); user != "" || pass != "" {
			*u = clean
			if cam.Username == "" && cam.Password == "" {
				cam.Username, cam.Password = user, pass
			}
		}
	}
	if cam.StoragePath != "" {
		p := filepath.Clean(cam.StoragePath)
		if !filepath.IsAbs(p) {
			return fmt.Errorf("câmera %s: a pasta de gravação deve ser um caminho absoluto", cam.Name)
		}
		for _, bad := range []string{"/proc", "/sys", "/dev", "/etc", "/bin", "/sbin", "/usr", "/boot", "/lib", "/run"} {
			if p == "/" || p == bad || strings.HasPrefix(p, bad+"/") {
				return fmt.Errorf("câmera %s: pasta de gravação não permitida: %s", cam.Name, p)
			}
		}
		cam.StoragePath = p
	}
	if cam.SubURL == "" {
		cam.SubURL = cam.RecordURL
	}
	if cam.RecordURL == "" {
		cam.RecordURL = cam.SubURL
	}
	if cam.RecordURL == "" {
		return fmt.Errorf("câmera %s sem URL", cam.Name)
	}
	if !ValidURL(cam.RecordURL) || !ValidURL(cam.SubURL) {
		return fmt.Errorf("câmera %s: a URL deve começar com rtsp://, http:// ou similar", cam.Name)
	}
	if cam.Title == "" {
		cam.Title = cam.Name
	}
	switch cam.RecordMode {
	case "":
		cam.RecordMode = "motion"
	case "motion", "continuous":
	default:
		return fmt.Errorf("câmera %s: record_mode deve ser motion ou continuous", cam.Name)
	}
	if cam.Alerts == nil {
		cam.Alerts = boolPtr(true)
	}
	def(&cam.LiveFPS, 5)
	def(&cam.LiveWidth, 640)
	m := &cam.Motion
	if m.Enabled == nil {
		m.Enabled = boolPtr(true)
	}
	if m.ThresholdPct <= 0 {
		m.ThresholdPct = 1.0
	}
	def(&m.PixelDiff, 25)
	def(&m.HoldSeconds, 15)
	def(&m.PreSeconds, 10)
	def(&m.PostSeconds, 15)
	return nil
}
