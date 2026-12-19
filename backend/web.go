package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Frontend React já compilado (npm run build gera web/dist).
//
//go:embed all:web/dist
var distFS embed.FS

//go:embed web/docs.html
var docsHTML []byte

//go:embed openapi.yaml
var openapiYAML []byte

var mediaRe = regexp.MustCompile(`^\d{8}-\d{6}\.(mp4|jpg)$`)

type server struct {
	cfg   *Config
	reg   *Registry
	alarm *Alarm
	store *Store
}

func page(ctype string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ctype)
		w.Write(body)
	}
}

func newServer(cfg *Config, reg *Registry, alarm *Alarm, store *Store) http.Handler {
	s := &server{cfg: cfg, reg: reg, alarm: alarm, store: store}
	mux := http.NewServeMux()
	dist, _ := fs.Sub(distFS, "web/dist")
	static := http.FileServerFS(dist)
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // nomes com hash
		}
		static.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /docs", page("text/html; charset=utf-8", docsHTML))
	mux.HandleFunc("GET /api/info", s.info)
	mux.HandleFunc("GET /api/cameras", s.listCameras)
	mux.HandleFunc("GET /api/cameras/{name}/config", s.cam(s.cameraConfig))
	mux.HandleFunc("PUT /api/cameras/{name}", s.cam(s.updateCamera))
	mux.HandleFunc("GET /api/backup", s.backup)
	mux.HandleFunc("GET /api/backup.db", s.backupDB)
	mux.HandleFunc("POST /api/restore", s.restore)
	mux.HandleFunc("GET /openapi.yaml", page("application/yaml; charset=utf-8", openapiYAML))
	mux.HandleFunc("GET /api/discovery/defaults", s.discoveryDefaults)
	mux.HandleFunc("POST /api/discovery/scan", s.discoveryScan)
	mux.HandleFunc("POST /api/discovery/streams", s.discoveryStreams)
	mux.HandleFunc("POST /api/discovery/test", s.discoveryTest)
	mux.HandleFunc("POST /api/cameras", s.addCamera)
	mux.HandleFunc("DELETE /api/cameras/{name}", s.cam(s.removeCamera))
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/alarm", s.setAlarm)
	mux.HandleFunc("GET /api/cameras/{name}/live.mjpg", s.cam(s.live))
	mux.HandleFunc("GET /api/cameras/{name}/snapshot.jpg", s.cam(s.snapshot))
	mux.HandleFunc("POST /api/cameras/{name}/snapshot", s.cam(s.saveSnapshot))
	mux.HandleFunc("POST /api/cameras/{name}/{flag}", s.cam(s.setFlag))
	mux.HandleFunc("GET /api/cameras/{name}/recordings", s.cam(s.recordings))
	mux.HandleFunc("GET /api/cameras/{name}/events", s.cam(s.events))
	mux.HandleFunc("GET /api/cameras/{name}/snapshots", s.cam(s.snapshots))
	mux.HandleFunc("GET /media/{name}/{file}", s.cam(s.media))
	mux.HandleFunc("GET /media/{name}/snapshots/{file}", s.cam(s.media))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.Write([]byte("ok"))
			return
		}
		if a := cfg.Auth; a != nil {
			u, p, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(u), []byte(a.User)) != 1 ||
				subtle.ConstantTimeCompare([]byte(p), []byte(a.Password)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="LiteNVR"`)
				httpError(w, http.StatusUnauthorized, "acesso negado")
				return
			}
		}
		// Comandos só com JSON: impede que outro site dispare ações pelo navegador.
		if (r.Method == http.MethodPost || r.Method == http.MethodPut) && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			httpError(w, http.StatusUnsupportedMediaType, "use Content-Type: application/json")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *server) cam(h func(http.ResponseWriter, *http.Request, *Camera)) http.HandlerFunc {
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
	list := make([]CameraStatus, 0, len(cams))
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
func (s *server) setFlag(w http.ResponseWriter, r *http.Request, c *Camera) {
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

func (s *server) saveSnapshot(w http.ResponseWriter, r *http.Request, c *Camera) {
	name, err := c.SaveSnapshot()
	if err != nil {
		httpError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, map[string]string{"file": name, "url": "media/" + c.Name() + "/snapshots/" + name})
}

func (s *server) snapshot(w http.ResponseWriter, r *http.Request, c *Camera) {
	img := c.Snapshot()
	if img == nil {
		httpError(w, http.StatusServiceUnavailable, "sem imagem no momento")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}

// live entrega MJPEG (multipart), aceito por navegadores e pela integração MJPEG do Home Assistant.
func (s *server) live(w http.ResponseWriter, r *http.Request, c *Camera) {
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
		d = dayStart(time.Now())
	}
	return d, d.AddDate(0, 0, 1)
}

func (s *server) recordings(w http.ResponseWriter, r *http.Request, c *Camera) {
	from, to := dayRange(r)
	evs := c.Events(from, to)
	out := []Segment{}
	for _, seg := range listSegments(c.dir) {
		if seg.Start.Before(from) || !seg.Start.Before(to) {
			continue
		}
		seg.Motion = overlaps(seg, evs, 0, 0, "motion")
		out = append(out, seg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	writeJSON(w, out)
}

func (s *server) events(w http.ResponseWriter, r *http.Request, c *Camera) {
	from, to := dayRange(r)
	evs := c.Events(from, to)
	if evs == nil {
		evs = []Event{}
	}
	sort.Slice(evs, func(i, j int) bool { return evs[i].Start.After(evs[j].Start) })
	writeJSON(w, evs)
}

func (s *server) snapshots(w http.ResponseWriter, r *http.Request, c *Camera) {
	from, to := dayRange(r)
	ents, _ := filepathGlob(filepath.Join(c.dir, "snapshots", "*.jpg"))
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

func (s *server) media(w http.ResponseWriter, r *http.Request, c *Camera) {
	file := r.PathValue("file")
	if !mediaRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	dir := c.dir
	if strings.HasSuffix(file, ".jpg") {
		dir = filepath.Join(dir, "snapshots")
	}
	if r.URL.Query().Has("download") {
		w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(c.Name()+"-"+file))
	}
	http.ServeFile(w, r, filepath.Join(dir, file)) // aceita Range: o vídeo pode ser avançado
}

var filepathGlob = filepath.Glob

// ---------- descoberta e cadastro ----------

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *server) discoveryDefaults(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"subnet": defaultSubnet()})
}

func (s *server) discoveryScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Subnet string `json:"subnet"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.Subnet == "" {
		body.Subnet = defaultSubnet()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	devs, err := Discover(ctx, body.Subnet)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	used := map[string]string{}
	for _, c := range s.reg.All() {
		used[hostOf(c.cfg.RecordURL)] = c.Name()
		used[hostOf(c.cfg.SubURL)] = c.Name()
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
	writeJSON(w, FindStreams(r.Context(), body.IP, body.ONVIF, body.User, body.Password))
}

func (s *server) discoveryTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	writeJSON(w, TestStream(r.Context(), s.cfg.FFmpeg, body.URL))
}

func (s *server) addCamera(w http.ResponseWriter, r *http.Request) {
	var cc CameraConfig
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

func (s *server) removeCamera(w http.ResponseWriter, r *http.Request, c *Camera) {
	if err := s.reg.Remove(c.Name()); err != nil {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- gestão das câmeras ----------

// CameraView é a câmera como a API mostra: sem a senha, com o status atual.
type CameraView struct {
	CameraRecord
	Password    *string       `json:"password,omitempty"` // nunca é enviada
	HasPassword bool          `json:"has_password"`
	Dir         string        `json:"dir"`
	Status      *CameraStatus `json:"status,omitempty"`
}

func (s *server) view(rec CameraRecord) CameraView {
	v := CameraView{CameraRecord: rec, HasPassword: rec.Password != "", Dir: s.reg.dirFor(rec)}
	if c := s.reg.Get(rec.Name); c != nil {
		st := c.Status()
		v.Status = &st
	}
	return v
}

func (s *server) info(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"version": version, "data_dir": s.cfg.DataDir, "recordings_dir": s.cfg.RecordingsDir,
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

func (s *server) cameraConfig(w http.ResponseWriter, r *http.Request, c *Camera) {
	rec, err := s.store.GetCamera(c.Name())
	if err != nil {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, s.view(rec))
}

func (s *server) updateCamera(w http.ResponseWriter, r *http.Request, c *Camera) {
	var cc CameraConfig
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

type Backup struct {
	App             string            `json:"app"`
	Version         int               `json:"version"`
	ExportedAt      time.Time         `json:"exported_at"`
	IncludesSecrets bool              `json:"includes_secrets"`
	Cameras         []CameraRecord    `json:"cameras"`
	Settings        map[string]string `json:"settings"`
}

func (s *server) backup(w http.ResponseWriter, r *http.Request) {
	recs, err := s.store.ListCameras()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	secrets := r.URL.Query().Get("secrets") == "1" || r.URL.Query().Get("secrets") == "true"
	b := Backup{App: "litenvr", Version: 1, ExportedAt: time.Now(), IncludesSecrets: secrets,
		Cameras: []CameraRecord{}, Settings: s.store.Settings()}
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
	var b Backup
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
