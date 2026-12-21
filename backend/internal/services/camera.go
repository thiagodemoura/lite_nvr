package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"litenvr/internal/models"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Size of the frame used to detect motion (grayscale, 1 byte per pixel).
const motionW, motionH = 80, 45

type Hooks struct {
	Motion  func(c *Camera, on bool) // motion start/end
	Changed func(c *Camera)          // any other state change
}

type Camera struct {
	cfg    models.CameraConfig
	dir    string
	ffmpeg string
	segSec int
	hooks  Hooks

	mu sync.Mutex
	// controls (equivalent to Agent DVR's)
	enabled  bool // camera on (off = nothing runs: privacy)
	recordOn bool // recording on
	motionOn bool // motion detection on
	alertsOn bool // motion triggers the alarm when armed
	// state
	recOnline   bool
	recErr      string
	anaOnline   bool
	anaErr      string
	motion      bool
	motionStart time.Time
	motionPeak  float64
	lastMotion  time.Time
	lastSeen    time.Time
	hits        int
	blindSince  time.Time // no detection since (video from this period is not deleted)
	jpeg        []byte
	jpegAt      time.Time
	subs        map[chan []byte]struct{}
	recCancel   context.CancelFunc
	anaCancel   context.CancelFunc
	recWake     chan struct{}
	anaWake     chan struct{}
	evMu        sync.Mutex

	// people and animal detection (nil detector = not configured)
	detector    Detector
	detectCfg   func() models.DetectSettings
	detectEvery time.Duration
	frameMaxAge time.Duration
	current     *detection      // of the ongoing motion
	pending     []*models.Event // ended, waiting for the verdict
	ctx         context.Context

	source  string                     // ui | config
	persist func(flag string, on bool) // saves the control in the database
	stop    context.CancelFunc         // stops this camera
	wg      sync.WaitGroup
}

func newCamera(rec models.CameraRecord, dir, ffmpeg string, segSec int, hooks Hooks) *Camera {
	return &Camera{cfg: rec.CameraConfig, dir: dir, ffmpeg: ffmpeg, segSec: segSec, hooks: hooks,
		enabled: rec.Enabled, recordOn: rec.RecordEnabled, motionOn: rec.MotionEnabled, alertsOn: rec.AlertsEnabled,
		source: rec.Source, subs: map[chan []byte]struct{}{}, blindSince: time.Now(),
		detectEvery: detectInterval, frameMaxAge: detectMaxAge,
		recWake: make(chan struct{}, 1), anaWake: make(chan struct{}, 1)}
}

// effectiveURL builds the URL with the username and password. For cameras from the
// config file, ${VARIABLE} is replaced by the value of the environment variable.
func (c *Camera) effectiveURL(raw string) string {
	user, pass := c.cfg.Username, c.cfg.Password
	if c.source == "config" {
		raw, user, pass = os.ExpandEnv(raw), os.ExpandEnv(user), os.ExpandEnv(pass)
	}
	return withCreds(raw, user, pass)
}

func (c *Camera) recordURL() string { return c.effectiveURL(c.cfg.RecordURL) }
func (c *Camera) subURL() string    { return c.effectiveURL(c.cfg.SubURL) }

func (c *Camera) Name() string { return c.cfg.Name }

// Dir is the folder with the camera's recordings, events and snapshots.
func (c *Camera) Dir() string { return c.dir }

// Config returns the camera definition (with the stream URLs, without credentials applied).
func (c *Camera) Config() models.CameraConfig { return c.cfg }

func (c *Camera) Start(ctx context.Context, wg *sync.WaitGroup) {
	c.mu.Lock()
	c.ctx = ctx
	c.mu.Unlock()
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		log.Printf("[%s] não consegui criar %s: %v", c.cfg.Name, c.dir, err)
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		c.controlLoop(ctx, c.cfg.Name+"/gravação", c.recWake,
			func() bool { return c.enabled && c.recordOn },
			func(f context.CancelFunc) { c.recCancel = f }, c.recordOnce)
	}()
	go func() {
		defer wg.Done()
		c.controlLoop(ctx, c.cfg.Name+"/análise", c.anaWake,
			func() bool { return c.enabled },
			func(f context.CancelFunc) { c.anaCancel = f }, c.analyzeOnce)
	}()
}

// controlLoop runs the process while it is switched on, restarting it with a
// growing wait (2 s up to 1 min) if it dies. wantLocked and setCancel run with c.mu held.
func (c *Camera) controlLoop(ctx context.Context, label string, wake chan struct{},
	wantLocked func() bool, setCancel func(context.CancelFunc), once func(context.Context) error) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		c.mu.Lock()
		if !wantLocked() {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
			backoff = 2 * time.Second
			continue
		}
		rctx, cancel := context.WithCancel(ctx)
		setCancel(cancel)
		c.mu.Unlock()

		start := time.Now()
		err := once(rctx)
		c.mu.Lock()
		setCancel(nil)
		want := wantLocked()
		c.mu.Unlock()
		cancel()
		if ctx.Err() != nil {
			return
		}
		if !want {
			log.Printf("[%s] parado pelo usuário", label)
			continue
		}
		if time.Since(start) > time.Minute {
			backoff = 2 * time.Second
		}
		log.Printf("[%s] parou (%v); tentando de novo em %s", label, err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		case <-wake:
		}
		if backoff *= 2; backoff > time.Minute {
			backoff = time.Minute
		}
	}
}

// SetFlag turns a control on or off: enabled, record, motion_detection or alerts.
func (c *Camera) SetFlag(name string, on bool) error {
	c.mu.Lock()
	switch name {
	case "enabled":
		c.enabled = on
	case "record":
		c.recordOn = on
	case "motion_detection":
		c.motionOn = on
	case "alerts":
		c.alertsOn = on
	default:
		c.mu.Unlock()
		return fmt.Errorf("controle desconhecido: %s", name)
	}
	if !(c.enabled && c.recordOn) && c.recCancel != nil {
		c.recCancel()
	}
	if !c.enabled && c.anaCancel != nil {
		c.anaCancel()
	}
	anaUp := c.anaOnline
	c.mu.Unlock()
	for _, w := range []chan struct{}{c.recWake, c.anaWake} {
		select {
		case w <- struct{}{}:
		default:
		}
	}
	if name == "motion_detection" {
		if on {
			if anaUp {
				c.endBlind()
			}
		} else {
			c.forceEndMotion()
			c.startBlind()
		}
	}
	log.Printf("[%s] %s = %v", c.cfg.Name, name, on)
	if c.persist != nil {
		c.persist(name, on)
	}
	if c.hooks.Changed != nil {
		c.hooks.Changed(c)
	}
	return nil
}

func inputArgs(url string) []string {
	a := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	if strings.HasPrefix(url, "rtsp") {
		a = append(a, "-rtsp_transport", "tcp", "-timeout", "10000000")
	}
	return append(a, "-i", url)
}

func (c *Camera) command(ctx context.Context, args []string, stderr io.Writer) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.ffmpeg, args...)
	// SIGINT makes FFmpeg close the MP4 properly before exiting.
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill() // Windows does not accept SIGINT for child processes
		}
		return nil
	}
	cmd.WaitDelay = 8 * time.Second
	cmd.Stderr = stderr
	setParentDeath(cmd)
	return cmd
}

// ---------- recording ----------

func (c *Camera) recordOnce(ctx context.Context) error {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return err
	}
	args := inputArgs(c.recordURL())
	args = append(args, "-map", "0:v:0", "-c:v", "copy")
	if c.cfg.Audio {
		args = append(args, "-map", "0:a:0?", "-c:a", "aac", "-b:a", "64k")
	} else {
		args = append(args, "-an")
	}
	args = append(args,
		"-f", "segment", "-segment_time", strconv.Itoa(c.segSec), "-segment_atclocktime", "1",
		"-reset_timestamps", "1", "-strftime", "1",
		"-segment_format", "mp4",
		filepath.Join(c.dir, "%Y%m%d-%H%M%S.mp4"))

	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	tail := &tailWriter{label: c.cfg.Name + "/gravação"}
	cmd := c.command(rctx, args, tail)
	if err := cmd.Start(); err != nil {
		return err
	}
	started := time.Now()
	c.setRec(true, "")
	done := make(chan struct{})
	go func() { // watchdog: restarts if the file stops growing
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if time.Since(started) < 90*time.Second {
					continue
				}
				if m := newestMtime(c.dir); time.Since(m) > 90*time.Second {
					log.Printf("[%s/gravação] sem dados há 90 s, reiniciando", c.cfg.Name)
					cancel()
					return
				}
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	c.setRec(false, tail.reason(err))
	return err
}

func newestMtime(dir string) time.Time {
	var newest time.Time
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".mp4") {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	return newest
}

// ---------- analysis: motion + live image, in a single FFmpeg ----------

func (c *Camera) analyzeOnce(ctx context.Context) error {
	args := inputArgs(c.subURL())
	args = append(args,
		"-map", "0:v:0", "-vf", fmt.Sprintf("fps=2,scale=%d:%d:flags=area,format=gray", motionW, motionH),
		"-f", "rawvideo", "pipe:1",
		"-map", "0:v:0", "-vf", fmt.Sprintf("fps=%d,scale=%d:-2", c.cfg.LiveFPS, c.cfg.LiveWidth),
		"-q:v", "7", "-f", "mjpeg", "pipe:3")

	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	tail := &tailWriter{label: c.cfg.Name + "/análise"}
	cmd := c.command(rctx, args, tail)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	defer pr.Close()
	cmd.ExtraFiles = []*os.File{pw} // becomes descriptor 3 (pipe:3) in FFmpeg
	if err := cmd.Start(); err != nil {
		pw.Close()
		return err
	}
	pw.Close()
	go readJPEGs(pr, c.setFrame)

	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if time.Since(time.Unix(0, last.Load())) > 20*time.Second {
					log.Printf("[%s/análise] sem imagem há 20 s, reiniciando", c.cfg.Name)
					cancel()
					return
				}
			}
		}
	}()

	md := &motionDetector{pixDiff: float32(c.cfg.Motion.PixelDiff)}
	frame := make([]byte, motionW*motionH)
	n := 0
	for {
		if _, err := io.ReadFull(stdout, frame); err != nil {
			break
		}
		last.Store(time.Now().UnixNano())
		n++
		if n == 1 {
			c.setAna(true, "")
			if c.MotionEnabled() {
				c.endBlind()
			}
		}
		ratio, lighting := md.feed(frame)
		if n > 4 && c.MotionEnabled() { // ignores the first frames (camera settling)
			c.onRatio(ratio, lighting)
		}
	}
	err = cmd.Wait()
	c.setAna(false, tail.reason(err))
	c.mu.Lock()
	userOff := !c.enabled
	c.mu.Unlock()
	if !userOff { // switched off on purpose does not count as "not analyzed"
		c.startBlind()
	}
	c.forceEndMotion()
	return err
}

// readJPEGs splits the MJPEG stream into JPEG images (markers FFD8 ... FFD9).
func readJPEGs(r io.Reader, fn func([]byte)) {
	soi, eoi := []byte{0xFF, 0xD8}, []byte{0xFF, 0xD9}
	buf := make([]byte, 0, 512<<10)
	tmp := make([]byte, 64<<10)
	for {
		n, err := r.Read(tmp)
		buf = append(buf, tmp[:n]...)
		for {
			s := bytes.Index(buf, soi)
			if s < 0 {
				buf = buf[:0]
				break
			}
			e := bytes.Index(buf[s+2:], eoi)
			if e < 0 {
				if s > 0 {
					buf = append(buf[:0], buf[s:]...)
				}
				break
			}
			end := s + 2 + e + 2
			fn(append([]byte(nil), buf[s:end]...))
			buf = append(buf[:0], buf[end:]...)
		}
		if len(buf) > 8<<20 {
			buf = buf[:0]
		}
		if err != nil {
			return
		}
	}
}

// motionDetector compares each frame with a background that adapts slowly.
type motionDetector struct {
	bg      []float32
	pixDiff float32
}

func (m *motionDetector) feed(f []byte) (ratio float64, lighting bool) {
	if m.bg == nil {
		m.bg = make([]float32, len(f))
		for i, v := range f {
			m.bg[i] = float32(v)
		}
		return 0, false
	}
	changed := 0
	for i, v := range f {
		d := float32(v) - m.bg[i]
		if d > m.pixDiff || d < -m.pixDiff {
			changed++
		}
		m.bg[i] += 0.05 * d
	}
	ratio = float64(changed) * 100 / float64(len(f))
	if ratio > 50 { // almost everything changed: light switched on/off or infrared turning on
		for i, v := range f {
			m.bg[i] = float32(v)
		}
		return ratio, true
	}
	return ratio, false
}

func (c *Camera) onRatio(r float64, lighting bool) {
	now := time.Now()
	hold := time.Duration(c.cfg.Motion.HoldSeconds) * time.Second
	var fire, end bool
	var ev models.Event
	c.mu.Lock()
	if r >= c.cfg.Motion.ThresholdPct && !lighting {
		c.hits++
	} else {
		c.hits = 0
	}
	if c.hits >= 2 { // two frames in a row, to avoid alarms from noise
		c.lastSeen, c.lastMotion = now, now
		if !c.motion {
			c.motion, c.motionStart, c.motionPeak, fire = true, now.Add(-time.Second), r, true
		} else if r > c.motionPeak {
			c.motionPeak = r
		}
	}
	if c.motion && now.Sub(c.lastSeen) > hold {
		ev, end = c.closeMotionLocked(now), true
	}
	c.mu.Unlock()
	if fire {
		log.Printf("[%s] movimento detectado (%.1f%%)", c.cfg.Name, r)
		if d := c.newDetection(); d != nil {
			c.mu.Lock()
			c.current = d
			c.mu.Unlock()
			c.wg.Add(1)
			go func() { defer c.wg.Done(); c.classify(d) }()
		}
		if c.hooks.Motion != nil {
			c.hooks.Motion(c, true)
		}
	}
	if end {
		c.finishMotion(ev)
	}
}

func (c *Camera) closeMotionLocked(now time.Time) models.Event {
	c.motion = false
	c.hits = 0
	return models.Event{Start: c.motionStart, End: now, Kind: models.EventMotion, Peak: float64(int(c.motionPeak*10)) / 10}
}

func (c *Camera) finishMotion(ev models.Event) {
	log.Printf("[%s] movimento encerrado (%s)", c.cfg.Name, ev.End.Sub(ev.Start).Round(time.Second))
	c.storeEvent(ev)
	if c.hooks.Motion != nil {
		c.hooks.Motion(c, false)
	}
}

// storeEvent writes the event, after its detection verdict when there is one. Until
// then it stays visible in Events, so the cleaner does not delete its video.
func (c *Camera) storeEvent(ev models.Event) {
	c.mu.Lock()
	d := c.current
	c.current = nil
	if d == nil {
		c.mu.Unlock()
		c.appendEvent(ev)
		return
	}
	waiting := ev
	waiting.Detection = models.Pending
	c.pending = append(c.pending, &waiting)
	c.mu.Unlock()
	close(d.stop)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		<-d.done
		c.mu.Lock()
		ev.Detection, ev.Labels = d.verdict()
		c.mu.Unlock()
		c.appendEvent(ev)
		c.mu.Lock()
		c.pending = slices.DeleteFunc(c.pending, func(e *models.Event) bool { return e == &waiting })
		c.mu.Unlock()
	}()
}

func (c *Camera) context() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

func (c *Camera) forceEndMotion() {
	c.mu.Lock()
	if !c.motion {
		c.mu.Unlock()
		return
	}
	ev := c.closeMotionLocked(time.Now())
	c.mu.Unlock()
	c.finishMotion(ev)
}

func (c *Camera) startBlind() {
	c.mu.Lock()
	if c.blindSince.IsZero() {
		c.blindSince = time.Now()
	}
	c.mu.Unlock()
}

func (c *Camera) endBlind() {
	c.mu.Lock()
	since := c.blindSince
	c.blindSince = time.Time{}
	c.mu.Unlock()
	if !since.IsZero() && time.Since(since) > 15*time.Second {
		c.appendEvent(models.Event{Start: since, End: time.Now(), Kind: models.EventNoAnalysis})
	}
}

// ---------- state ----------

func (c *Camera) setRec(on bool, errMsg string) {
	c.mu.Lock()
	c.recOnline = on
	if errMsg != "" || on {
		c.recErr = errMsg
	}
	c.mu.Unlock()
	if c.hooks.Changed != nil {
		c.hooks.Changed(c)
	}
}

func (c *Camera) setAna(on bool, errMsg string) {
	c.mu.Lock()
	c.anaOnline = on
	if errMsg != "" || on {
		c.anaErr = errMsg
	}
	c.mu.Unlock()
	if c.hooks.Changed != nil {
		c.hooks.Changed(c)
	}
}

func (c *Camera) Status() models.CameraStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := models.CameraStatus{Name: c.cfg.Name, Title: c.cfg.Title, RecordMode: c.cfg.RecordMode,
		Enabled: c.enabled, RecordEnabled: c.recordOn, MotionEnabled: c.motionOn, AlertsEnabled: c.alertsOn,
		Online: c.anaOnline || c.recOnline, Recording: c.recOnline, Motion: c.motion, Removable: c.source == "ui"}
	if !c.lastMotion.IsZero() {
		t := c.lastMotion
		s.LastMotion = &t
	}
	if c.enabled && !c.anaOnline && c.anaErr != "" {
		s.Error = c.anaErr
	} else if c.enabled && c.recordOn && !c.recOnline && c.recErr != "" {
		s.Error = c.recErr
	}
	return s
}

func (c *Camera) MotionEnabled() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.motionOn }

// Alerting: the camera is on, with alerts active and seeing motion right now.
func (c *Camera) Alerting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabled || !c.alertsOn || !c.motion {
		return false
	}
	d := c.current
	// without a detector answer the alarm behaves as usual
	return d == nil || !d.settings.AlarmOnlyOnMatch || len(d.labels) > 0 || d.failed
}

// ---------- live image and photos ----------

func (c *Camera) setFrame(b []byte) {
	c.mu.Lock()
	c.jpeg, c.jpegAt = b, time.Now()
	for ch := range c.subs {
		select {
		case ch <- b:
		default: // slow client: skip the frame
		}
	}
	c.mu.Unlock()
}

func (c *Camera) Snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabled || time.Since(c.jpegAt) > 30*time.Second {
		return nil
	}
	return c.jpeg
}

// SaveSnapshot writes the current image to <camera>/snapshots/.
func (c *Camera) SaveSnapshot() (string, error) {
	img := c.Snapshot()
	if img == nil {
		return "", fmt.Errorf("câmera %s sem imagem no momento", c.cfg.Name)
	}
	dir := filepath.Join(c.dir, "snapshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := time.Now().Format("20060102-150405") + ".jpg"
	if err := os.WriteFile(filepath.Join(dir, name), img, 0o644); err != nil {
		return "", err
	}
	log.Printf("[%s] foto salva: %s", c.cfg.Name, name)
	return name, nil
}

func (c *Camera) Subscribe() chan []byte {
	ch := make(chan []byte, 2)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch
}

func (c *Camera) Unsubscribe(ch chan []byte) {
	c.mu.Lock()
	delete(c.subs, ch)
	c.mu.Unlock()
}

// ---------- events (one JSON Lines file per day) ----------

func (c *Camera) eventFile(day time.Time) string {
	return filepath.Join(c.dir, "events-"+day.Format("20060102")+".jsonl")
}

func (c *Camera) appendEvent(e models.Event) {
	c.evMu.Lock()
	defer c.evMu.Unlock()
	f, err := os.OpenFile(c.eventFile(e.Start), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("[%s] erro ao salvar evento: %v", c.cfg.Name, err)
		return
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	f.Write(append(b, '\n'))
}

// Events returns the events that overlap [from, to], including ongoing ones.
func (c *Camera) Events(from, to time.Time) []models.Event {
	var out []models.Event
	now := time.Now()
	c.mu.Lock()
	if c.motion {
		e := models.Event{Start: c.motionStart, End: now, Kind: models.EventMotion, Peak: c.motionPeak}
		if c.current != nil {
			e.Detection, e.Labels = models.Pending, c.current.labels
		}
		out = append(out, e)
	}
	for _, e := range c.pending {
		if e.End.After(from) && e.Start.Before(to) {
			out = append(out, *e)
		}
	}
	if !c.blindSince.IsZero() && now.Sub(c.blindSince) > 15*time.Second {
		out = append(out, models.Event{Start: c.blindSince, End: now, Kind: models.EventNoAnalysis})
	}
	c.mu.Unlock()
	c.evMu.Lock()
	for d := DayStart(from).AddDate(0, 0, -1); !d.After(to); d = d.AddDate(0, 0, 1) {
		raw, err := os.ReadFile(c.eventFile(d))
		if err != nil {
			continue
		}
		for _, line := range bytes.Split(raw, []byte{'\n'}) {
			var e models.Event
			if json.Unmarshal(line, &e) == nil && e.End.After(from) && e.Start.Before(to) {
				if e.Kind == models.LegacyEventNoAnalysis {
					e.Kind = models.EventNoAnalysis // written by versions that used the Portuguese name
				}
				out = append(out, e)
			}
		}
	}
	c.evMu.Unlock()
	return out
}

func DayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// ---------- utilities ----------

// tailWriter keeps FFmpeg's last error line and writes it to the log.
type tailWriter struct {
	label string
	mu    sync.Mutex
	last  string
}

// Normal decoder warnings when the connection starts in the middle of the video.
var noisy = []string{"non-existing PPS", "decode_slice_header", "no frame!", "Last message repeated",
	"Missing reference picture", "error while decoding MB", "concealing", "corrupt decoded frame", "co located POCs"}

func isNoise(line string) bool {
	if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") { // stray prefix, e.g. "[h264 @ 0x...]"
		return true
	}
	for _, n := range noisy {
		if strings.Contains(line, n) {
			return true
		}
	}
	return false
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, line := range strings.Split(strings.TrimSpace(string(p)), "\n") {
		if line = redact(strings.TrimSpace(line)); line != "" && !isNoise(line) {
			t.last = line
			log.Printf("[%s] ffmpeg: %s", t.label, line)
		}
	}
	return len(p), nil
}

func (t *tailWriter) reason(err error) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last != "" {
		return t.last
	}
	if err != nil {
		return redact(err.Error())
	}
	return "conexão encerrada"
}

// redact hides the username and password in URLs before they go to the log or the API.
var credRe = regexp.MustCompile(`([a-z]+://)[^/@\s]+@`)

func redact(s string) string { return credRe.ReplaceAllString(s, "${1}***@") }
