// Package router wires the HTTP routes to the controllers and applies the
// authentication and JSON content-type middleware.
package router

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"litenvr/internal/config"
	"litenvr/internal/controllers"
	"litenvr/internal/models"
	"litenvr/internal/services"
	"litenvr/internal/views"
)

// Options is everything the routes need. Static assets are passed in because
// go:embed must live next to web/, in package main.
type Options struct {
	Config   *config.Config
	Registry *services.Registry
	Alarm    *services.Alarm
	Store    *models.Store
	Cleaner  *services.Cleaner
	Version  string
	Commit   string
	Dist     http.FileSystem // compiled frontend (web/dist)
	DocsHTML []byte
	OpenAPI  []byte
}

func page(ctype string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ctype)
		w.Write(body)
	}
}

// New builds the HTTP handler: middleware first, then one group of routes per controller.
func New(o Options) http.Handler {
	cfg := o.Config
	auth := services.NewAuthenticator(cfg.Auth, o.Store)
	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.Use(func(c *gin.Context) {
		r := c.Request
		viaCookie := false
		if auth.NeedsLogin(r.URL.Path) {
			p, cookie, ok := auth.Authenticate(r)
			if !ok {
				// No "WWW-Authenticate": a Basic challenge makes the browser cache the password and hide "Sign out".
				views.HTTPError(c.Writer, http.StatusUnauthorized, "acesso negado")
				c.Abort()
				return
			}
			viaCookie = cookie
			c.Request = services.WithPrincipal(r, p)
			r = c.Request
		} else if p, cookie, ok := auth.Authenticate(r); ok && cfg.Auth != nil {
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
				views.HTTPError(c.Writer, http.StatusUnsupportedMediaType, "use Content-Type: application/json")
				c.Abort()
				return
			}
		}
		c.Next()
	})

	var google *services.GoogleAuth
	if cfg.Auth != nil && cfg.Auth.Google != nil {
		google = services.NewGoogleAuth(cfg.Auth.Google)
	}
	status := controllers.NewStatusController(o.Registry, o.Alarm)
	authc := controllers.NewAuthController(cfg, auth, google)
	tokens := controllers.NewTokenController(cfg, o.Store)
	info := controllers.NewInfoController(cfg, o.Store, o.Registry, o.Version, o.Commit)
	cameras := controllers.NewCameraController(o.Registry, o.Store)
	backup := controllers.NewBackupController(o.Store)
	restore := controllers.NewRestoreController(o.Registry, o.Cleaner)
	discovery := controllers.NewDiscoveryController(cfg, o.Registry)
	alarm := controllers.NewAlarmController(o.Alarm)
	media := controllers.NewMediaController(o.Registry)
	settings := controllers.NewSettingsController(cfg, o.Store, o.Cleaner)

	handle := func(method, path string, h http.HandlerFunc) {
		engine.Handle(method, path, ginHandler(h))
	}
	handle(http.MethodGet, "/healthz", status.Health)
	handle(http.MethodGet, "/docs", page("text/html; charset=utf-8", o.DocsHTML))
	if google != nil {
		handle(http.MethodGet, "/auth/google/login", authc.GoogleLogin)
		handle(http.MethodGet, "/login/oauth2/code/google", authc.GoogleCallback)
	}
	handle(http.MethodGet, "/auth/methods", authc.Methods)
	handle(http.MethodGet, "/api/auth/me", authc.Me)
	handle(http.MethodPost, "/auth/admin", authc.AdminLogin)
	handle(http.MethodPost, "/auth/logout", authc.Logout)
	handle(http.MethodGet, "/api/tokens", tokens.List)
	handle(http.MethodPost, "/api/tokens", tokens.Create)
	handle(http.MethodDelete, "/api/tokens/:id", tokens.Delete)
	handle(http.MethodGet, "/api/info", info.Show)
	handle(http.MethodPost, "/api/info/check", info.Check)
	handle(http.MethodGet, "/api/settings", settings.Show)
	handle(http.MethodPut, "/api/settings", settings.Update)
	handle(http.MethodGet, "/api/cameras", cameras.List)
	handle(http.MethodGet, "/api/cameras/:name/config", cameras.Config)
	handle(http.MethodPut, "/api/cameras/:name", cameras.Update)
	handle(http.MethodGet, "/api/backup", backup.Export)
	handle(http.MethodGet, "/api/backup.db", backup.ExportDB)
	handle(http.MethodPost, "/api/restore", restore.Restore)
	handle(http.MethodGet, "/openapi.yaml", page("application/yaml; charset=utf-8", o.OpenAPI))
	handle(http.MethodGet, "/api/discovery/defaults", discovery.Defaults)
	handle(http.MethodPost, "/api/discovery/scan", discovery.Scan)
	handle(http.MethodPost, "/api/discovery/streams", discovery.Streams)
	handle(http.MethodPost, "/api/discovery/test", discovery.Test)
	handle(http.MethodPost, "/api/cameras", cameras.Create)
	handle(http.MethodDelete, "/api/cameras/:name", cameras.Delete)
	handle(http.MethodGet, "/api/status", status.Show)
	handle(http.MethodPost, "/api/alarm", alarm.Set)
	handle(http.MethodGet, "/api/cameras/:name/live.mjpg", cameras.Live)
	handle(http.MethodGet, "/api/cameras/:name/snapshot.jpg", cameras.Snapshot)
	handle(http.MethodPost, "/api/cameras/:name/snapshot", cameras.SaveSnapshot)
	handle(http.MethodPost, "/api/cameras/:name/:flag", cameras.SetFlag)
	handle(http.MethodGet, "/api/cameras/:name/recordings", cameras.Recordings)
	handle(http.MethodDelete, "/api/cameras/:name/recordings/:file", cameras.DeleteRecording)
	handle(http.MethodGet, "/api/cameras/:name/events", cameras.Events)
	handle(http.MethodGet, "/api/cameras/:name/snapshots", cameras.Snapshots)
	handle(http.MethodGet, "/media/:name/:file", media.Serve)
	handle(http.MethodGet, "/media/:name/snapshots/:file", media.Serve)

	static := http.FileServer(o.Dist)
	engine.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/assets/") {
			c.Header("Cache-Control", "public, max-age=31536000, immutable") // hashed names
		}
		static.ServeHTTP(c.Writer, c.Request)
	})
	return engine
}

func ginHandler(h http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, param := range c.Params {
			c.Request.SetPathValue(param.Key, param.Value)
		}
		h(c.Writer, c.Request)
	}
}
