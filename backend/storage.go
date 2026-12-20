package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var segRe = regexp.MustCompile(`^(\d{8}-\d{6})\.mp4$`)

type Segment struct {
	File      string    `json:"file"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Size      int64     `json:"size"`
	Recording bool      `json:"recording"`
	Motion    bool      `json:"motion"`
}

// listSegments reads a camera's recorded segments, in chronological order.
func listSegments(dir string) []Segment {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var segs []Segment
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
		segs = append(segs, Segment{File: e.Name(), Start: start, End: fi.ModTime(), Size: fi.Size()})
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].Start.Before(segs[j].Start) })
	if n := len(segs); n > 0 && time.Since(segs[n-1].End) < 30*time.Second {
		segs[n-1].Recording = true // still being written
		segs[n-1].End = time.Now()
	}
	return segs
}

func overlaps(s Segment, evs []Event, pre, post time.Duration, kind string) bool {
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

func runCleaner(ctx context.Context, cfg *Config, reg *Registry) {
	first := time.NewTimer(30 * time.Second)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return
	case <-first.C:
	}
	t := time.NewTicker(time.Duration(cfg.CleanupSeconds) * time.Second)
	defer t.Stop()
	for {
		cleanOnce(cfg, reg.All())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type fileRef struct {
	path  string
	start time.Time
	size  int64
}

func cleanOnce(cfg *Config, cams []*Camera) {
	now := time.Now()
	cutoff := now.AddDate(0, 0, -cfg.RetentionDays)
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
		motionMode := c.cfg.RecordMode == "motion"
		var evs []Event
		if motionMode {
			evs = c.Events(cutoff, now)
		}
		for _, s := range listSegments(c.dir) {
			if s.Recording {
				continue
			}
			p := filepath.Join(c.dir, s.File)
			switch {
			case s.Start.Before(cutoff):
				del(p, s.Size)
			case motionMode && now.Sub(s.End) > grace && !overlaps(s, evs, pre, post, ""):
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
