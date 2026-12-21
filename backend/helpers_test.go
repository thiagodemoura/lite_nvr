package main

import (
	"path/filepath"
	"testing"

	"litenvr/internal/models"
)

func tokenStore(t *testing.T) *models.Store {
	t.Helper()
	s, err := models.OpenStore(filepath.Join(t.TempDir(), "litenvr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var testKey = []byte("0123456789abcdef0123456789abcdef")
