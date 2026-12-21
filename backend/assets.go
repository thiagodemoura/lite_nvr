package main

import (
	"embed"
	"io/fs"
	"net/http"

	"litenvr/internal/config"
	"litenvr/internal/models"
	"litenvr/internal/router"
	"litenvr/internal/services"
)

// The compiled React frontend (npm run build produces web/dist).
//
//go:embed all:web/dist
var distFS embed.FS

//go:embed web/docs.html
var docsHTML []byte

//go:embed openapi.yaml
var openapiYAML []byte

// handler wires the routes with the embedded assets and the build information.
func handler(cfg *config.Config, reg *services.Registry, alarm *services.Alarm, store *models.Store, cleaner *services.Cleaner) http.Handler {
	dist, _ := fs.Sub(distFS, "web/dist")
	return router.New(router.Options{
		Config: cfg, Registry: reg, Alarm: alarm, Store: store, Cleaner: cleaner,
		Version: version, Commit: commit,
		Dist: http.FS(dist), DocsHTML: docsHTML, OpenAPI: openapiYAML,
	})
}
