package services

// The camera registry, backed by the SQLite database. Cameras from the config
// file (source=config) are synchronized on every start; the ones created in
// the UI or through the API (source=ui) live only in the database.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"litenvr/internal/config"
	"litenvr/internal/models"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Registry struct {
	cfg   *config.Config
	hooks Hooks
	ctx   context.Context
	store *models.Store
	wg    sync.WaitGroup

	detector Detector // nil = not configured

	mu     sync.RWMutex
	list   []*Camera
	byName map[string]*Camera

	OnAdd    func(c *Camera)
	OnRemove func(name string)
}

func NewRegistry(ctx context.Context, cfg *config.Config, store *models.Store, hooks Hooks) *Registry {
	r := &Registry{cfg: cfg, hooks: hooks, ctx: ctx, store: store, byName: map[string]*Camera{}}
	if d := cfg.Detector; d != nil && d.URL != "" {
		r.detector = NewHTTPDetector(d.URL, time.Duration(d.TimeoutSeconds)*time.Second)
	}
	return r
}

func (r *Registry) All() []*Camera {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]*Camera(nil), r.list...)
}

func (r *Registry) Get(name string) *Camera {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byName[name]
}

func (r *Registry) DirFor(rec models.CameraRecord) string {
	if rec.StoragePath != "" {
		return rec.StoragePath
	}
	return filepath.Join(r.cfg.RecordingsDir, rec.Name)
}

// start creates and starts a camera object from the database record.
func (r *Registry) start(rec models.CameraRecord) *Camera {
	c := newCamera(rec, r.DirFor(rec), r.cfg.FFmpeg, r.cfg.SegmentSeconds, r.hooks)
	c.persist = func(flag string, on bool) {
		if err := r.store.SetFlag(rec.Name, flag, on); err != nil {
			log.Printf("[%s] não consegui salvar %s no banco: %v", rec.Name, flag, err)
		}
	}
	c.detector = r.detector
	// read at every use, so a change applies without restarting the camera
	c.detectCfg = func() models.DetectSettings {
		def, cameras, err := r.store.Detection()
		if err != nil {
			log.Printf("[%s] não consegui ler a detecção: %v", rec.Name, err)
			return models.DefaultDetect() // off: nothing gets filtered out
		}
		if d, ok := cameras[rec.Name]; ok {
			return d
		}
		return def
	}
	r.mu.Lock()
	r.list = append(r.list, c)
	r.byName[rec.Name] = c
	r.mu.Unlock()

	cctx, cancel := context.WithCancel(r.ctx)
	c.stop = cancel
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		c.Start(cctx, &c.wg)
		c.wg.Wait()
	}()
	return c
}

// halt stops a camera and waits for FFmpeg to close the MP4.
func (r *Registry) halt(name string) {
	r.mu.Lock()
	c := r.byName[name]
	if c != nil {
		delete(r.byName, name)
		for i, x := range r.list {
			if x == c {
				r.list = append(r.list[:i], r.list[i+1:]...)
				break
			}
		}
	}
	r.mu.Unlock()
	if c != nil {
		c.stop()
		c.wg.Wait()
	}
}

// Load synchronizes the config file with the database and starts every camera.
func (r *Registry) Load() error {
	r.migrateJSON()
	inConfig := map[string]bool{}
	for _, cc := range r.cfg.Cameras {
		inConfig[cc.Name] = true
		rec := models.CameraRecord{CameraConfig: cc, Source: "config"}
		if old, err := r.store.GetCamera(cc.Name); err == nil { // already exists: keep its controls
			if old.Source == "ui" {
				log.Printf("câmera %s existe no banco e no arquivo de configuração; vale a do arquivo", cc.Name)
			}
			rec.Enabled, rec.RecordEnabled, rec.MotionEnabled, rec.AlertsEnabled =
				old.Enabled, old.RecordEnabled, old.MotionEnabled, old.AlertsEnabled
		} else {
			rec.Enabled, rec.RecordEnabled = true, r.cfg.RecordDefault
			rec.MotionEnabled, rec.AlertsEnabled = *cc.Motion.Enabled, *cc.Alerts
		}
		if err := r.store.SaveCamera(rec); err != nil {
			return err
		}
	}
	all, err := r.store.ListCameras()
	if err != nil {
		return err
	}
	for _, rec := range all {
		if rec.Source == "config" && !inConfig[rec.Name] {
			log.Printf("câmera %s saiu do arquivo de configuração; removida do banco", rec.Name)
			r.store.DeleteCamera(rec.Name)
			continue
		}
		if err := models.NormalizeCamera(&rec.CameraConfig); err != nil {
			log.Printf("câmera %s ignorada: %v", rec.Name, err)
			continue
		}
		r.start(rec)
	}
	return nil
}

// migrateJSON imports the previous version's cameras.json (once).
func (r *Registry) migrateJSON() {
	path := filepath.Join(r.cfg.DataDir, "cameras.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var list []models.CameraConfig
	if json.Unmarshal(raw, &list) == nil {
		for _, cc := range list {
			if models.NormalizeCamera(&cc) != nil {
				continue
			}
			if _, err := r.store.GetCamera(cc.Name); err == nil {
				continue
			}
			r.store.SaveCamera(models.CameraRecord{CameraConfig: cc, Source: "ui", Enabled: true,
				RecordEnabled: r.cfg.RecordDefault, MotionEnabled: *cc.Motion.Enabled, AlertsEnabled: *cc.Alerts})
		}
		log.Printf("cameras.json importado para o banco (%d câmera(s))", len(list))
	}
	os.Rename(path, path+".importado")
}

// prepare validates the camera and the recording folder.
func (r *Registry) prepare(cc *models.CameraConfig) error {
	if err := models.NormalizeCamera(cc); err != nil {
		return err
	}
	dir := r.DirFor(models.CameraRecord{CameraConfig: *cc})
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("não consegui criar a pasta de gravação %s: %v", dir, err)
	}
	probe := filepath.Join(dir, ".teste-escrita")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		return fmt.Errorf("sem permissão de escrita em %s", dir)
	}
	os.Remove(probe)
	return nil
}

// Add creates a camera from the UI or the API.
func (r *Registry) Add(cc models.CameraConfig) (*Camera, error) {
	if err := r.prepare(&cc); err != nil {
		return nil, err
	}
	if _, err := r.store.GetCamera(cc.Name); err == nil || r.Get(cc.Name) != nil {
		return nil, fmt.Errorf("já existe uma câmera chamada %s", cc.Name)
	}
	rec := models.CameraRecord{CameraConfig: cc, Source: "ui", Enabled: true, RecordEnabled: r.cfg.RecordDefault,
		MotionEnabled: *cc.Motion.Enabled, AlertsEnabled: *cc.Alerts}
	if err := r.store.SaveCamera(rec); err != nil {
		return nil, err
	}
	c := r.start(rec)
	log.Printf("câmera adicionada: %s", cc.Name)
	if r.OnAdd != nil {
		r.OnAdd(c)
	}
	return c, nil
}

// Update replaces a camera's definition (address, username, password, folder...).
// An empty password keeps the current one. The controls (record, alerts...) are kept.
func (r *Registry) Update(name string, cc models.CameraConfig) (*Camera, error) {
	old, err := r.store.GetCamera(name)
	if err != nil {
		return nil, err
	}
	if old.Source == "config" {
		return nil, errors.New("esta câmera vem do arquivo de configuração; altere-a lá")
	}
	cc.Name = name
	if cc.Password == "" {
		cc.Password = old.Password
	}
	if err := r.prepare(&cc); err != nil {
		return nil, err
	}
	rec := models.CameraRecord{CameraConfig: cc, Source: old.Source, Enabled: old.Enabled, RecordEnabled: old.RecordEnabled,
		MotionEnabled: old.MotionEnabled, AlertsEnabled: old.AlertsEnabled}
	if err := r.store.SaveCamera(rec); err != nil {
		return nil, err
	}
	r.halt(name)
	c := r.start(rec)
	log.Printf("câmera atualizada: %s", name)
	if r.OnAdd != nil {
		r.OnAdd(c)
	}
	return c, nil
}

// Remove stops and deletes a camera. Recordings stay on disk (see RemoveWithRecordings).
func (r *Registry) Remove(name string) error {
	rec, err := r.store.GetCamera(name)
	if err != nil {
		return err
	}
	if rec.Source == "config" {
		return errors.New("esta câmera está no arquivo de configuração; remova-a de lá")
	}
	r.halt(name)
	if err := r.store.DeleteCamera(name); err != nil {
		return err
	}
	log.Printf("câmera removida: %s", name)
	if r.OnRemove != nil {
		r.OnRemove(name)
	}
	return nil
}

// RemoveWithRecordings removes a camera and deletes what it recorded. A folder that
// another camera also records to is left alone.
func (r *Registry) RemoveWithRecordings(name string) error {
	rec, err := r.store.GetCamera(name)
	if err != nil {
		return err
	}
	if err := r.Remove(name); err != nil { // stops FFmpeg first
		return err
	}
	dir := filepath.Clean(r.DirFor(rec))
	others, err := r.store.ListCameras()
	if err != nil {
		log.Printf("[%s] gravações mantidas em %s: %v", name, dir, err)
		return nil
	}
	for _, o := range others {
		if filepath.Clean(r.DirFor(o)) == dir {
			log.Printf("[%s] gravações mantidas: a câmera %s usa a mesma pasta", name, o.Name)
			return nil
		}
	}
	if deleteRecordings(name, dir) {
		// the folder is gone: a camera added there later starts over
		if err := r.store.ForgetVolume(r.DirFor(rec)); err != nil {
			log.Printf("[%s] não consegui esquecer a pasta %s: %v", name, dir, err)
		}
	}
	return nil
}

// Restore applies a backup: "merge" creates/updates; "replace" also removes the ones that are not in it.
func (r *Registry) Restore(b models.Backup, mode string) (map[string]int, error) {
	stats := map[string]int{"criadas": 0, "atualizadas": 0, "removidas": 0, "ignoradas": 0}
	keep := map[string]bool{}
	for _, rec := range b.Cameras {
		keep[rec.Name] = true
		cur, err := r.store.GetCamera(rec.Name)
		exists := err == nil
		if exists && cur.Source == "config" {
			stats["ignoradas"]++
			continue
		}
		if rec.Password == "" && exists { // backup without passwords: keep the current one
			rec.Password = cur.Password
			if rec.Username == "" {
				rec.Username = cur.Username
			}
		}
		rec.Source = "ui"
		cc := rec.CameraConfig
		if err := r.prepare(&cc); err != nil {
			log.Printf("restauração: %s ignorada: %v", rec.Name, err)
			stats["ignoradas"]++
			continue
		}
		rec.CameraConfig = cc
		if err := r.store.SaveCamera(rec); err != nil {
			return stats, err
		}
		r.halt(rec.Name)
		c := r.start(rec)
		if r.OnAdd != nil {
			r.OnAdd(c)
		}
		if exists {
			stats["atualizadas"]++
		} else {
			stats["criadas"]++
		}
	}
	if mode == "replace" {
		all, _ := r.store.ListCameras()
		for _, rec := range all {
			if rec.Source == "ui" && !keep[rec.Name] {
				if r.Remove(rec.Name) == nil {
					stats["removidas"]++
				}
			}
		}
	}
	if err := r.restoreRetention(b.Settings, mode); err != nil {
		return stats, err
	}
	if err := r.restoreDetection(b.Settings, mode); err != nil {
		return stats, err
	}
	log.Printf("restauração (%s): %v", mode, stats)
	return stats, nil
}

// restoreRetention applies the backup's retention and schedule: "merge" adds them to
// the current ones, "replace" swaps them. A backup without any leaves them alone.
func (r *Registry) restoreRetention(saved map[string]string, mode string) error {
	from, present := models.RetentionFromSettings(saved)
	if !present {
		return nil
	}
	rs, err := r.store.Retention()
	if err != nil {
		return err
	}
	if mode == "replace" {
		rs = models.RetentionSettings{Cameras: map[string]int{}}
	}
	if from.DefaultDays > 0 {
		rs.DefaultDays = from.DefaultDays
	}
	if from.CleanupCron != "" {
		rs.CleanupCron = from.CleanupCron
	}
	for name, days := range from.Cameras {
		if _, err := r.store.GetCamera(name); err == nil {
			rs.Cameras[name] = days
		}
	}
	if err := rs.Validate(); err != nil {
		log.Printf("restauração: retenção ignorada: %v", err)
		return nil
	}
	return r.store.SaveRetention(rs)
}

func (r *Registry) restoreDetection(saved map[string]string, mode string) error {
	def, from, present := models.DetectionFromSettings(saved)
	if !present {
		return nil
	}
	current, cameras, err := r.store.Detection()
	if err != nil {
		return err
	}
	if _, ok := saved["detect"]; !ok {
		def = current // only per-camera values in the backup
	}
	if mode == "replace" || cameras == nil {
		cameras = map[string]models.DetectSettings{}
	}
	for name, d := range from {
		if _, err := r.store.GetCamera(name); err == nil {
			cameras[name] = d
		}
	}
	return r.store.SaveDetection(def, cameras)
}

func (r *Registry) Wait() { r.wg.Wait() }
