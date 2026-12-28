package services

import (
	"litenvr/internal/config"
	"litenvr/internal/models"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

var segRe = regexp.MustCompile(`^(\d{8}-\d{6})\.mp4$`)

// listSegments reads a camera's recorded segments, in chronological order.
func ListSegments(dir string) []models.Segment {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var segs []models.Segment
	for _, e := range ents {
		m := segRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		start, err := time.ParseInLocation("20060102-150405", m[1], time.Local)
		if err != nil {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		segs = append(segs, models.Segment{File: e.Name(), Start: start, End: fi.ModTime(), Size: fi.Size()})
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].Start.Before(segs[j].Start) })
	if n := len(segs); n > 0 && time.Since(segs[n-1].End) < 30*time.Second {
		segs[n-1].Recording = true // still being written
		segs[n-1].End = time.Now()
	}
	return segs
}

func Overlaps(s models.Segment, evs []models.Event, pre, post time.Duration, kind string) bool {
	for _, e := range evs {
		if kind != "" && e.Kind != kind {
			continue
		}
		if s.Start.Before(e.End.Add(post)) && s.End.After(e.Start.Add(-pre)) {
			return true
		}
	}
	return false
}

var (
	snapshotRe  = regexp.MustCompile(`^\d{8}-\d{6}\.jpg$`)
	eventFileRe = regexp.MustCompile(`^events-\d{8}\.jsonl$`)
)

// deleteRecordings deletes the files LiteNVR wrote in a camera's folder, and the folder
// if nothing else is left. Anything else stays: the folder may be one the user chose.
func deleteRecordings(camera, dir string) (markerRemoved bool) {
	removed := 0
	purge := func(d string, re *regexp.Regexp) {
		ents, err := os.ReadDir(d)
		if err != nil {
			if !os.IsNotExist(err) {
				log.Printf("[%s] não consegui ler %s: %v", camera, d, err)
			}
			return
		}
		for _, e := range ents {
			if e.IsDir() || !re.MatchString(e.Name()) {
				continue
			}
			if err := os.Remove(filepath.Join(d, e.Name())); err != nil {
				log.Printf("[%s] não consegui apagar %s: %v", camera, e.Name(), err)
				continue
			}
			removed++
		}
	}
	snapshots := filepath.Join(dir, "snapshots")
	purge(snapshots, snapshotRe)
	purge(dir, segRe)
	purge(dir, eventFileRe)
	os.Remove(snapshots) // both only succeed when empty
	if ents, _ := os.ReadDir(dir); len(ents) == 1 && ents[0].Name() == volumeMarker {
		markerRemoved = os.Remove(filepath.Join(dir, volumeMarker)) == nil
	}
	os.Remove(dir)
	log.Printf("[%s] %d arquivo(s) da câmera removida apagado(s)", camera, removed)
	return markerRemoved
}

type fileRef struct {
	path  string
	start time.Time
	size  int64
}

func cleanOnce(cfg *config.Config, rs models.RetentionSettings, cams []*Camera) {
	now := time.Now()
	var keep []fileRef
	removed, freed := 0, int64(0)
	del := func(p string, size int64) {
		if err := os.Remove(p); err == nil {
			removed++
			freed += size
		} else if !os.IsNotExist(err) {
			log.Printf("limpeza: não consegui apagar %s: %v", p, err)
		}
	}

	for _, c := range cams {
		mc := c.cfg.Motion
		pre := time.Duration(mc.PreSeconds) * time.Second
		post := time.Duration(mc.PostSeconds) * time.Second
		// Waits long enough for an event right afterwards to still be able to "save" the segment.
		grace := pre + post + 60*time.Second
		cutoff := now.AddDate(0, 0, -rs.Days(c.cfg.Name, cfg.RetentionDays))
		motionMode := c.cfg.RecordMode == "motion"
		var evs []models.Event
		if motionMode {
			evs = c.Events(cutoff, now)
			// "only matches": an event where nothing was found does not save its video
			if c.detectCfg != nil && c.detectCfg().Mode == models.DetectFilter {
				evs = slices.DeleteFunc(evs, func(e models.Event) bool { return e.Detection == models.NothingFound })
			}
		}
		for _, s := range ListSegments(c.dir) {
			if s.Recording {
				continue
			}
			p := filepath.Join(c.dir, s.File)
			switch {
			case s.Start.Before(cutoff):
				del(p, s.Size)
			case motionMode && now.Sub(s.End) > grace && !Overlaps(s, evs, pre, post, ""):
				del(p, s.Size)
			default:
				keep = append(keep, fileRef{p, s.Start, s.Size})
			}
		}
		// photos older than the retention period
		snapDir := filepath.Join(c.dir, "snapshots")
		snaps, _ := os.ReadDir(snapDir)
		for _, e := range snaps {
			if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
				del(filepath.Join(snapDir, e.Name()), fi.Size())
			}
		}
		// events older than the retention period
		ents, _ := os.ReadDir(c.dir)
		for _, e := range ents {
			n := e.Name()
			if !strings.HasPrefix(n, "events-") || !strings.HasSuffix(n, ".jsonl") {
				continue
			}
			d, err := time.ParseInLocation("20060102", strings.TrimSuffix(strings.TrimPrefix(n, "events-"), ".jsonl"), time.Local)
			if err == nil && d.AddDate(0, 0, 1).Before(cutoff) {
				os.Remove(filepath.Join(c.dir, n))
			}
		}
	}

	// disk limit: deletes the oldest segments of all cameras
	if cfg.MaxDiskGB > 0 {
		limit := int64(cfg.MaxDiskGB * (1 << 30))
		var total int64
		for _, f := range keep {
			total += f.size
		}
		sort.Slice(keep, func(i, j int) bool { return keep[i].start.Before(keep[j].start) })
		for i := 0; total > limit && i < len(keep); i++ {
			del(keep[i].path, keep[i].size)
			total -= keep[i].size
		}
	}
	if removed > 0 {
		log.Printf("limpeza: %d trecho(s) apagado(s), %.1f MB liberados", removed, float64(freed)/(1<<20))
	}
}
