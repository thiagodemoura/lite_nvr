package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"litenvr/internal/models"
)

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

func CheckRecordings(dir string) PathHealth {
	return runCheck(dir, func(context.Context) error { return probeDir(dir) })
}

func CheckDatabase(path string, store *models.Store) PathHealth {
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
