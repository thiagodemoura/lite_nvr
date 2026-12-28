package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"litenvr/internal/config"
	"litenvr/internal/models"
)

// volumeMarker stays in a recordings folder. With the disk unmounted the folder is usually
// still there and writable, but it is another disk, without the marker.
const volumeMarker = ".litenvr-volume"

// checkTimeout bounds each check: a dead network or USB disk blocks instead of failing.
const checkTimeout = 5 * time.Second

type PathHealth struct {
	Path  string `json:"path"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// probeDir writes a throwaway file in dir. It never creates dir: a missing folder is a finding.
func probeDir(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New(dir + " is not a directory")
	}
	f, err := os.CreateTemp(dir, ".litenvr-check-*")
	if err != nil {
		return err
	}
	_, werr := f.WriteString("ok")
	err = errors.Join(werr, f.Sync(), f.Close()) // close before remove (Windows)
	return errors.Join(err, os.Remove(f.Name()))
}

func runCheck(path string, check func(context.Context) error) PathHealth {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- check(ctx) }() // a stuck syscall cannot be cancelled, only abandoned
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		err = errors.New("timed out")
	}
	if err != nil {
		return PathHealth{Path: path, Error: err.Error()}
	}
	return PathHealth{Path: path, OK: true}
}

// checkMarker marks dir the first time it is seen, and from then on expects the marker there.
func checkMarker(dir string, store *models.Store) error {
	if store == nil {
		return nil
	}
	marker := filepath.Join(dir, volumeMarker)
	_, err := os.Stat(marker)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	seen, err := store.VolumeSeen(dir)
	if err != nil {
		return err
	}
	if missing {
		if seen {
			return fmt.Errorf("disk not mounted? %s is missing (if the disk was replaced on purpose, create that file)", marker)
		}
		if err := os.WriteFile(marker, nil, 0o644); err != nil {
			return err
		}
	}
	if seen {
		return nil
	}
	return store.SetVolumeSeen(dir)
}

func checkFolder(dir string, store *models.Store) PathHealth {
	return runCheck(dir, func(context.Context) error {
		if err := probeDir(dir); err != nil {
			return err
		}
		return checkMarker(dir, store)
	})
}

func checkDatabase(path string, store *models.Store) PathHealth {
	return runCheck(path, func(ctx context.Context) error {
		// an open handle outlives a deleted file, so look at the path itself first
		if _, err := os.Stat(path); err != nil {
			return err
		}
		if err := probeDir(filepath.Dir(path)); err != nil { // SQLite writes its WAL there
			return err
		}
		if store == nil {
			return errors.New("database is not open")
		}
		return store.Check(ctx)
	})
}

type CameraHealth struct {
	Camera string `json:"camera"`
	PathHealth
}

type StorageHealth struct {
	Recordings PathHealth     `json:"recordings"`
	Database   PathHealth     `json:"database"`
	Cameras    []CameraHealth `json:"cameras"` // only those with a folder of their own
}

// CheckStorage checks the recordings folder, the database and the cameras' own folders.
func CheckStorage(cfg *config.Config, store *models.Store, cams []*Camera) StorageHealth {
	h := StorageHealth{Cameras: []CameraHealth{}}
	for _, c := range cams {
		name := c.Status().Name
		if c.Dir() != filepath.Join(cfg.RecordingsDir, name) {
			h.Cameras = append(h.Cameras, CameraHealth{Camera: name, PathHealth: PathHealth{Path: c.Dir()}})
		}
	}
	var wg sync.WaitGroup // in parallel: several dead disks still answer within one timeout
	wg.Add(2 + len(h.Cameras))
	go func() { defer wg.Done(); h.Recordings = checkFolder(cfg.RecordingsDir, store) }()
	go func() { defer wg.Done(); h.Database = checkDatabase(cfg.DBPath, store) }()
	for i := range h.Cameras {
		go func() { defer wg.Done(); h.Cameras[i].PathHealth = checkFolder(h.Cameras[i].Path, store) }()
	}
	wg.Wait()
	return h
}
