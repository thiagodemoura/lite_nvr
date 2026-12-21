package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"litenvr/internal/models"
	"log"
	"os"
	"path/filepath"
)

type Config struct {
	Listen         string                `json:"listen"`
	DataDir        string                `json:"data_dir"`       // database, photos and events
	RecordingsDir  string                `json:"recordings_dir"` // recordings (default: data_dir)
	DBPath         string                `json:"db_path"`        // default: data_dir/litenvr.db
	FFmpeg         string                `json:"ffmpeg"`
	RetentionDays  int                   `json:"retention_days"`
	MaxDiskGB      float64               `json:"max_disk_gb"`
	SegmentSeconds int                   `json:"segment_seconds"`
	CleanupSeconds int                   `json:"cleanup_seconds"`
	Auth           *AuthConfig           `json:"auth"`
	MQTT           *MQTTConfig           `json:"mqtt"`
	Cameras        []models.CameraConfig `json:"cameras"`
	Detector       *DetectorConfig       `json:"detector"` // people/animal detection (optional)

	RecordDefault bool `json:"-"` // comes from the -record flag
}

type DetectorConfig struct {
	URL            string `json:"url"`             // e.g. http://litenvr-detector:8000
	TimeoutSeconds int    `json:"timeout_seconds"` // default 10
}

type AuthConfig struct {
	User       string        `json:"user"`
	Password   string        `json:"password"`
	SessionKey string        `json:"session_key"` // signs the session cookie; empty = a random key on every start
	Google     *GoogleConfig `json:"google"`      // Google sign-in (optional)
}

// GoogleConfig turns on Google sign-in. Only e-mails on the list get in.
type GoogleConfig struct {
	ClientID      string   `json:"client_id"`
	ClientSecret  string   `json:"client_secret"`
	RedirectURL   string   `json:"redirect_url"` // <public address>/login/oauth2/code/google
	AllowedEmails []string `json:"allowed_emails"`
	Issuer        string   `json:"issuer"` // empty = https://accounts.google.com (exists for tests)
}

type MQTTConfig struct {
	Host            string `json:"host"` // e.g. mosquitto:1883
	User            string `json:"user"`
	Password        string `json:"password"`
	Prefix          string `json:"prefix"`           // default: litenvr
	DiscoveryPrefix string `json:"discovery_prefix"` // default: homeassistant
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("config inválida: %w", err)
	}
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.DataDir == "" {
		c.DataDir = "/data"
	}
	if c.FFmpeg == "" {
		c.FFmpeg = "ffmpeg"
	}
	if c.RecordingsDir == "" {
		c.RecordingsDir = c.DataDir
	}
	if c.DBPath == "" {
		c.DBPath = filepath.Join(c.DataDir, "litenvr.db")
	}
	def(&c.RetentionDays, 7)
	def(&c.SegmentSeconds, 300)
	def(&c.CleanupSeconds, 120)
	if c.Detector != nil {
		def(&c.Detector.TimeoutSeconds, 10)
		if c.Detector.URL == "" {
			c.Detector = nil
		}
	}
	// Passwords and URLs accept ${VARIABLE}, so they can come from a Kubernetes Secret.
	if c.Auth != nil {
		c.Auth.User = os.ExpandEnv(c.Auth.User)
		c.Auth.Password = os.ExpandEnv(c.Auth.Password)
		if c.Auth.User == "" || c.Auth.Password == "" {
			// sign-in configured but without a password (e.g. an undefined variable): better to stop than to open without a password
			return nil, errors.New("auth: usuário ou senha vazios (a variável de ambiente da senha está definida?); remova o bloco auth para rodar sem login")
		}
		c.Auth.SessionKey = os.ExpandEnv(c.Auth.SessionKey)
		if g := c.Auth.Google; g != nil {
			g.ClientID = os.ExpandEnv(g.ClientID)
			g.ClientSecret = os.ExpandEnv(g.ClientSecret)
			// A misconfigured Google turns off only Google: the administrator login is never left out.
			switch {
			case g.ClientID == "" || g.ClientSecret == "" || g.RedirectURL == "" || len(g.AllowedEmails) == 0:
				log.Print("auth.google IGNORADO: client_id, client_secret, redirect_url e allowed_emails são obrigatórios (as variáveis estão definidas?); só o login do administrador está ativo")
				c.Auth.Google = nil
			case len(c.Auth.SessionKey) < 16:
				log.Print("auth.google IGNORADO: session_key precisa ter pelo menos 16 caracteres; só o login do administrador está ativo")
				c.Auth.Google = nil
			}
		}
		if len(c.Auth.SessionKey) < 16 {
			raw := make([]byte, 32)
			if _, err := rand.Read(raw); err != nil {
				return nil, err
			}
			c.Auth.SessionKey = hex.EncodeToString(raw)
			log.Print("auth: session_key não definida; usando uma chave aleatória (as sessões acabam ao reiniciar)")
		}
	}
	if c.MQTT != nil {
		c.MQTT.User = os.ExpandEnv(c.MQTT.User)
		c.MQTT.Password = os.ExpandEnv(c.MQTT.Password)
		if c.MQTT.Prefix == "" {
			c.MQTT.Prefix = "litenvr"
		}
		if c.MQTT.DiscoveryPrefix == "" {
			c.MQTT.DiscoveryPrefix = "homeassistant"
		}
		if c.MQTT.Host == "" {
			c.MQTT = nil
		}
	}
	seen := map[string]bool{}
	for i := range c.Cameras {
		if err := models.NormalizeCamera(&c.Cameras[i]); err != nil {
			return nil, err
		}
		if seen[c.Cameras[i].Name] {
			return nil, fmt.Errorf("câmera repetida: %s", c.Cameras[i].Name)
		}
		seen[c.Cameras[i].Name] = true
	}
	return c, nil
}
