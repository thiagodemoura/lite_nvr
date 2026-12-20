// LiteNVR: a lightweight camera recorder in a single binary.
// It uses Gin for HTTP, SQLite for persistence and FFmpeg to copy video
// (without re-encoding) and to produce small frames for analysis.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Config struct {
	Listen         string         `json:"listen"`
	DataDir        string         `json:"data_dir"`       // database, photos and events
	RecordingsDir  string         `json:"recordings_dir"` // recordings (default: data_dir)
	DBPath         string         `json:"db_path"`        // default: data_dir/litenvr.db
	FFmpeg         string         `json:"ffmpeg"`
	RetentionDays  int            `json:"retention_days"`
	MaxDiskGB      float64        `json:"max_disk_gb"`
	SegmentSeconds int            `json:"segment_seconds"`
	CleanupSeconds int            `json:"cleanup_seconds"`
	Auth           *AuthConfig    `json:"auth"`
	MQTT           *MQTTConfig    `json:"mqtt"`
	Cameras        []CameraConfig `json:"cameras"`

	RecordDefault bool `json:"-"` // comes from the -record flag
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

const version = "0.2.0"

// commit is filled in at build time (-ldflags "-X main.commit=<sha>"); empty in local builds.
var commit = ""

var nameRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

func boolPtr(b bool) *bool { return &b }

func loadConfig(path string) (*Config, error) {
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
		if err := normalizeCamera(&c.Cameras[i]); err != nil {
			return nil, err
		}
		if seen[c.Cameras[i].Name] {
			return nil, fmt.Errorf("câmera repetida: %s", c.Cameras[i].Name)
		}
		seen[c.Cameras[i].Name] = true
	}
	return c, nil
}

var allowedSchemes = []string{"rtsp://", "rtsps://", "http://", "https://", "rtmp://", "udp://", "srt://"}

func validURL(u string) bool {
	for _, p := range allowedSchemes {
		if strings.HasPrefix(strings.ToLower(u), p) {
			return true
		}
	}
	return false
}

// normalizeCamera validates the camera and fills in the defaults.
func normalizeCamera(cam *CameraConfig) error {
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
		if clean, user, pass := splitCreds(*u); user != "" || pass != "" {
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
	if !validURL(cam.RecordURL) || !validURL(cam.SubURL) {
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

func main() {
	cfgPath := flag.String("config", envOr("LITENVR_CONFIG", "config.json"), "arquivo de configuração")
	recDef, _ := strconv.ParseBool(os.Getenv("LITENVR_RECORD"))
	record := flag.Bool("record", recDef, "câmeras novas começam gravando (padrão: não grava; também LITENVR_RECORD=true)")
	recDir := flag.String("recordings", os.Getenv("LITENVR_RECORDINGS"), "pasta das gravações (padrão: data_dir da configuração)")
	check := flag.Bool("check", false, "só valida a configuração e sai")
	flag.Parse()

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if *recDir != "" {
		cfg.RecordingsDir = filepath.Clean(*recDir)
	}
	if *check {
		fmt.Printf("configuração ok: %d câmera(s), MQTT %v, login %v, gravações em %s\n",
			len(cfg.Cameras), cfg.MQTT != nil, cfg.Auth != nil, cfg.RecordingsDir)
		return
	}
	cfg.RecordDefault = *record
	for _, d := range []string{cfg.DataDir, cfg.RecordingsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	store, err := openStore(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	log.Printf("banco: %s · gravações: %s", cfg.DBPath, cfg.RecordingsDir)
	if cfg.RecordDefault {
		log.Print("câmeras novas começam gravando (flag -record)")
	} else {
		log.Print("câmeras novas começam sem gravar; ligue por câmera na tela ou no Home Assistant")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	alarm := newAlarm(store, filepath.Join(cfg.DataDir, "state.json"))
	var ha *HA
	if cfg.MQTT != nil {
		ha = &HA{cfg: cfg.MQTT, alarm: alarm, lastSnap: map[string]time.Time{}}
	}
	hooks := Hooks{
		Motion: func(c *Camera, on bool) {
			if ha != nil {
				ha.onChanged(c)
			}
			alarm.Refresh()
		},
		Changed: func(c *Camera) {
			if ha != nil {
				ha.onChanged(c)
			}
			alarm.Refresh()
		},
	}

	reg := newRegistry(ctx, cfg, store, hooks)
	alarm.reg = reg
	alarm.onChange = func(state string) {
		if ha != nil {
			ha.publishAlarm(state)
		}
	}
	if ha != nil {
		ha.reg = reg
		reg.OnAdd = func(c *Camera) { ha.announceCamera(c) }
		reg.OnRemove = ha.removeCamera
	}
	if err := reg.Load(); err != nil {
		log.Fatal(err)
	}
	if len(reg.All()) == 0 {
		log.Print("nenhuma câmera ainda: abra a tela web e use \"Procurar câmeras\"")
	}

	var wg sync.WaitGroup
	if ha != nil {
		wg.Add(1)
		go func() { defer wg.Done(); ha.Run(ctx) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); runCleaner(ctx, cfg, reg) }()

	srv := &http.Server{Addr: cfg.Listen, Handler: newServer(cfg, reg, alarm, store), ReadHeaderTimeout: 10 * time.Second}
	var exitCode atomic.Int32
	go func() {
		log.Printf("LiteNVR ouvindo em %s com %d câmera(s)", cfg.Listen, len(reg.All()))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("erro no servidor web: %v", err)
			exitCode.Store(1)
			stop() // shuts everything down gracefully (closes the MP4 files) instead of exiting at once
		}
	}()

	<-ctx.Done()
	log.Print("encerrando: finalizando gravações...")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	reg.Wait()
	wg.Wait()
	store.Close()
	log.Print("encerrado")
	os.Exit(int(exitCode.Load()))
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
