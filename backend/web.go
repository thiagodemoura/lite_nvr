package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// The compiled React frontend (npm run build produces web/dist).
//
//go:embed all:web/dist
var distFS embed.FS

//go:embed web/docs.html
var docsHTML []byte

//go:embed openapi.yaml
var openapiYAML []byte

var mediaRe = regexp.MustCompile(`^\d{8}-\d{6}\.(mp4|jpg)$`)

type server struct {
	cfg    *config.Config
	reg    *services.Registry
	alarm  *services.Alarm
	store  *models.Store
	auth   *services.Authenticator
	google *services.GoogleAuth
}

func page(ctype string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ctype)
		w.Write(body)
	}
}

func newServer(cfg *config.Config, reg *services.Registry, alarm *services.Alarm, store *models.Store) http.Handler {
	s := &server{cfg: cfg, reg: reg, alarm: alarm, store: store, auth: services.NewAuthenticator(cfg.Auth, store)}
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(func(c *gin.Context) {
		r := c.Request
		viaCookie := false
		if s.auth.NeedsLogin(r.URL.Path) {
			p, cookie, ok := s.auth.Authenticate(r)
			if !ok {
				if !s.auth.GoogleEnabled() {
					c.Header("WWW-Authenticate", `Basic realm="LiteNVR"`)
				}
				httpError(c.Writer, http.StatusUnauthorized, "acesso negado")
				c.Abort()
				return
			}
			viaCookie = cookie
			c.Request = services.WithPrincipal(r, p)
			r = c.Request
		} else if p, cookie, ok := s.auth.Authenticate(r); ok && cfg.Auth != nil {
			// open path, but if there is a valid credential the identity is made available (e.g. /auth/logout)
			viaCookie = cookie
			c.Request = services.WithPrincipal(r, p)
			r = c.Request
		}
		if r.URL.Path != "/healthz" {
			// Commands accept JSON only: stops another site from triggering actions through the browser.
			// DELETE has no body; it requires the header only when the session comes from the cookie.
			cmd := r.Method == http.MethodPost || r.Method == http.MethodPut || (r.Method == http.MethodDelete && viaCookie)
			if cmd && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				httpError(c.Writer, http.StatusUnsupportedMediaType, "use Content-Type: application/json")
				c.Abort()
				return
			}
		}
		c.Next()
	})

	dist, _ := fs.Sub(distFS, "web/dist")
	static := http.FileServerFS(dist)
	router.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	handle := func(method, path string, h http.HandlerFunc) {
		router.Handle(method, path, ginHandler(h))
	}
	handle(http.MethodGet, "/docs", page("text/html; charset=utf-8", docsHTML))
	if cfg.Auth != nil && cfg.Auth.Google != nil {
		s.google = services.NewGoogleAuth(cfg.Auth.Google)
		handle(http.MethodGet, "/auth/google/login", s.googleLogin)
		handle(http.MethodGet, "/login/oauth2/code/google", s.googleCallback)
	}
	handle(http.MethodGet, "/auth/methods", s.authMethods)
	handle(http.MethodGet, "/api/auth/me", s.authMe)
	handle(http.MethodPost, "/auth/admin", s.adminLogin)
	handle(http.MethodPost, "/auth/logout", s.logout)
	handle(http.MethodGet, "/api/tokens", s.listTokens)
	handle(http.MethodPost, "/api/tokens", s.createToken)
	handle(http.MethodDelete, "/api/tokens/:id", s.deleteToken)
	handle(http.MethodGet, "/api/info", s.info)
	handle(http.MethodGet, "/api/cameras", s.listCameras)
	handle(http.MethodGet, "/api/cameras/:name/config", s.cam(s.cameraConfig))
	handle(http.MethodPut, "/api/cameras/:name", s.cam(s.updateCamera))
	handle(http.MethodGet, "/api/backup", s.backup)
	handle(http.MethodGet, "/api/backup.db", s.backupDB)
	handle(http.MethodPost, "/api/restore", s.restore)
	handle(http.MethodGet, "/openapi.yaml", page("application/yaml; charset=utf-8", openapiYAML))
	handle(http.MethodGet, "/api/discovery/defaults", s.discoveryDefaults)
	handle(http.MethodPost, "/api/discovery/scan", s.discoveryScan)
	handle(http.MethodPost, "/api/discovery/streams", s.discoveryStreams)
	handle(http.MethodPost, "/api/discovery/test", s.discoveryTest)
	handle(http.MethodPost, "/api/cameras", s.addCamera)
	handle(http.MethodDelete, "/api/cameras/:name", s.cam(s.removeCamera))
	handle(http.MethodGet, "/api/status", s.status)
	handle(http.MethodPost, "/api/alarm", s.setAlarm)
	handle(http.MethodGet, "/api/cameras/:name/live.mjpg", s.cam(s.live))
	handle(http.MethodGet, "/api/cameras/:name/snapshot.jpg", s.cam(s.snapshot))
	handle(http.MethodPost, "/api/cameras/:name/snapshot", s.cam(s.saveSnapshot))
	handle(http.MethodPost, "/api/cameras/:name/:flag", s.cam(s.setFlag))
	handle(http.MethodGet, "/api/cameras/:name/recordings", s.cam(s.recordings))
	handle(http.MethodGet, "/api/cameras/:name/events", s.cam(s.events))
	handle(http.MethodGet, "/api/cameras/:name/snapshots", s.cam(s.snapshots))
	handle(http.MethodGet, "/media/:name/:file", s.cam(s.media))
	handle(http.MethodGet, "/media/:name/snapshots/:file", s.cam(s.media))
	router.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/assets/") {
			c.Header("Cache-Control", "public, max-age=31536000, immutable") // hashed names
		}
		static.ServeHTTP(c.Writer, c.Request)
	})

	return router
}

func ginHandler(h http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, param := range c.Params {
			c.Request.SetPathValue(param.Key, param.Value)
		}
		h(c.Writer, c.Request)
	}
}

func (s *server) cam(h func(http.ResponseWriter, *http.Request, *services.Camera)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := s.reg.Get(r.PathValue("name"))
		if c == nil {
			httpError(w, http.StatusNotFound, "câmera não encontrada")
			return
		}
		h(w, r, c)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	cams := s.reg.All()
	list := make([]models.CameraStatus, 0, len(cams))
	for _, c := range cams {
		list = append(list, c.Status())
	}
	writeJSON(w, map[string]any{"alarm": s.alarm.State(), "cameras": list})
}

func (s *server) setAlarm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string `json:"command"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if err := s.alarm.Command(body.Command); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]string{"alarm": s.alarm.State()})
}

// setFlag: POST /api/cameras/sala/record  {"on": true}
func (s *server) setFlag(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	var body struct {
		On *bool `json:"on"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.On == nil {
		httpError(w, http.StatusBadRequest, `envie {"on": true} ou {"on": false}`)
		return
	}
	if err := c.SetFlag(r.PathValue("flag"), *body.On); err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, c.Status())
}

func (s *server) saveSnapshot(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	name, err := c.SaveSnapshot()
	if err != nil {
		httpError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, map[string]string{"file": name, "url": "media/" + c.Name() + "/snapshots/" + name})
}

func (s *server) snapshot(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	img := c.Snapshot()
	if img == nil {
		httpError(w, http.StatusServiceUnavailable, "sem imagem no momento")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}

// live delivers MJPEG (multipart), accepted by browsers and by Home Assistant's MJPEG integration.
func (s *server) live(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	ch := c.Subscribe()
	defer c.Unsubscribe(ch)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store")
	fl, _ := w.(http.Flusher)
	send := func(img []byte) error {
		if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(img)); err != nil {
			return err
		}
		if _, err := w.Write(append(img, '\r', '\n')); err != nil {
			return err
		}
		if fl != nil {
			fl.Flush()
		}
		return nil
	}
	if img := c.Snapshot(); img != nil {
		if send(img) != nil {
			return
		}
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case img := <-ch:
			if send(img) != nil {
				return
			}
		}
	}
}

func dayRange(r *http.Request) (time.Time, time.Time) {
	d, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("date"), time.Local)
	if err != nil {
		d = services.DayStart(time.Now())
	}
	return d, d.AddDate(0, 0, 1)
}

func (s *server) recordings(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	from, to := dayRange(r)
	evs := c.Events(from, to)
	out := []models.Segment{}
	for _, seg := range services.ListSegments(c.Dir()) {
		if seg.Start.Before(from) || !seg.Start.Before(to) {
			continue
		}
		seg.Motion = services.Overlaps(seg, evs, 0, 0, "motion")
		out = append(out, seg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	writeJSON(w, out)
}

func (s *server) events(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	from, to := dayRange(r)
	evs := c.Events(from, to)
	if evs == nil {
		evs = []models.Event{}
	}
	sort.Slice(evs, func(i, j int) bool { return evs[i].Start.After(evs[j].Start) })
	writeJSON(w, evs)
}

func (s *server) snapshots(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	from, to := dayRange(r)
	ents, _ := filepathGlob(filepath.Join(c.Dir(), "snapshots", "*.jpg"))
	out := []string{}
	for _, p := range ents {
		name := filepath.Base(p)
		t, err := time.ParseInLocation("20060102-150405", strings.TrimSuffix(name, ".jpg"), time.Local)
		if err == nil && !t.Before(from) && t.Before(to) {
			out = append(out, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	writeJSON(w, out)
}

func (s *server) media(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	file := r.PathValue("file")
	if !mediaRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	dir := c.Dir()
	if strings.HasSuffix(file, ".jpg") {
		dir = filepath.Join(dir, "snapshots")
	}
	if r.URL.Query().Has("download") {
		w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(c.Name()+"-"+file))
	}
	http.ServeFile(w, r, filepath.Join(dir, file)) // accepts Range: the video can be seeked
}

var filepathGlob = filepath.Glob

// ---------- discovery and registration ----------

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *server) discoveryDefaults(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"subnet": services.DefaultSubnet()})
}

func (s *server) discoveryScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Subnet string `json:"subnet"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.Subnet == "" {
		body.Subnet = services.DefaultSubnet()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	devs, err := services.Discover(ctx, body.Subnet)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	used := map[string]string{}
	for _, c := range s.reg.All() {
		used[services.HostOf(c.Config().RecordURL)] = c.Name()
		used[services.HostOf(c.Config().SubURL)] = c.Name()
	}
	for i := range devs {
		devs[i].Configured = used[devs[i].IP]
	}
	writeJSON(w, map[string]any{"subnet": body.Subnet, "devices": devs})
}

func (s *server) discoveryStreams(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP       string `json:"ip"`
		ONVIF    string `json:"onvif"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if net.ParseIP(body.IP) == nil {
		httpError(w, http.StatusBadRequest, "ip inválido")
		return
	}
	if body.ONVIF != "" && !strings.HasPrefix(body.ONVIF, "http://") && !strings.HasPrefix(body.ONVIF, "https://") {
		httpError(w, http.StatusBadRequest, "endereço ONVIF deve começar com http://")
		return
	}
	writeJSON(w, services.FindStreams(r.Context(), body.IP, body.ONVIF, body.User, body.Password))
}

func (s *server) discoveryTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	writeJSON(w, services.TestStream(r.Context(), s.cfg.FFmpeg, body.URL))
}

func (s *server) addCamera(w http.ResponseWriter, r *http.Request) {
	var cc models.CameraConfig
	if err := json.NewDecoder(r.Body).Decode(&cc); err != nil {
		httpError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	c, err := s.reg.Add(cc)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(c.Status())
}

func (s *server) removeCamera(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	if err := s.reg.Remove(c.Name()); err != nil {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- camera management ----------

// CameraView is the camera as the API shows it: without the password, with the current status.
type CameraView struct {
	models.CameraRecord
	Password    *string              `json:"password,omitempty"` // never sent
	HasPassword bool                 `json:"has_password"`
	Dir         string               `json:"dir"`
	Status      *models.CameraStatus `json:"status,omitempty"`
}

func (s *server) view(rec models.CameraRecord) CameraView {
	v := CameraView{CameraRecord: rec, HasPassword: rec.Password != "", Dir: s.reg.DirFor(rec)}
	if c := s.reg.Get(rec.Name); c != nil {
		st := c.Status()
		v.Status = &st
	}
	return v
}

func (s *server) info(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"version": version, "commit": commit, "data_dir": s.cfg.DataDir, "recordings_dir": s.cfg.RecordingsDir,
		"db_path": s.cfg.DBPath, "record_default": s.cfg.RecordDefault, "retention_days": s.cfg.RetentionDays,
		"max_disk_gb": s.cfg.MaxDiskGB, "mqtt": s.cfg.MQTT != nil, "auth": s.cfg.Auth != nil,
	})
}

func (s *server) listCameras(w http.ResponseWriter, r *http.Request) {
	recs, err := s.store.ListCameras()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]CameraView, 0, len(recs))
	for _, rec := range recs {
		out = append(out, s.view(rec))
	}
	writeJSON(w, out)
}

func (s *server) cameraConfig(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	rec, err := s.store.GetCamera(c.Name())
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, s.view(rec))
}

func (s *server) updateCamera(w http.ResponseWriter, r *http.Request, c *services.Camera) {
	var cc models.CameraConfig
	if err := json.NewDecoder(r.Body).Decode(&cc); err != nil {
		httpError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	nc, err := s.reg.Update(c.Name(), cc)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, _ := s.store.GetCamera(nc.Name())
	writeJSON(w, s.view(rec))
}

// ---------- backup ----------

func (s *server) backup(w http.ResponseWriter, r *http.Request) {
	recs, err := s.store.ListCameras()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	secrets := r.URL.Query().Get("secrets") == "1" || r.URL.Query().Get("secrets") == "true"
	b := models.Backup{App: "litenvr", Version: 1, ExportedAt: time.Now(), IncludesSecrets: secrets,
		Cameras: []models.CameraRecord{}, Settings: s.store.Settings()}
	for _, rec := range recs {
		if !secrets {
			rec.Password = ""
		}
		b.Cameras = append(b.Cameras, rec)
	}
	name := "litenvr-backup-" + time.Now().Format("20060102-150405") + ".json"
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(b)
}

func (s *server) backupDB(w http.ResponseWriter, r *http.Request) {
	tmp := filepath.Join(os.TempDir(), "litenvr-backup-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".db")
	defer os.Remove(tmp)
	if err := s.store.Snapshot(tmp); err != nil {
		httpError(w, http.StatusInternalServerError, "não consegui copiar o banco: "+err.Error())
		return
	}
	name := "litenvr-" + time.Now().Format("20060102-150405") + ".db"
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	http.ServeFile(w, r, tmp)
}

func (s *server) restore(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "merge"
	}
	if mode != "merge" && mode != "replace" {
		httpError(w, http.StatusBadRequest, "mode deve ser merge ou replace")
		return
	}
	var b models.Backup
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&b); err != nil || b.App != "litenvr" {
		httpError(w, http.StatusBadRequest, "arquivo de backup inválido")
		return
	}
	stats, err := s.reg.Restore(b, mode)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, stats)
}
