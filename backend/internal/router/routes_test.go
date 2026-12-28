package router

import (
	"litenvr/internal/config"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func routeList(t *testing.T, cfg *config.Config) []string {
	t.Helper()
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	defer gin.SetMode(oldMode)
	engine, ok := newServer(cfg, nil, nil, nil).(*gin.Engine)
	if !ok {
		t.Fatal("newServer must return a *gin.Engine")
	}
	var out []string
	for _, r := range engine.Routes() {
		out = append(out, r.Method+" "+r.Path)
	}
	sort.Strings(out)
	return out
}

// The route table is frozen so that moving code between packages cannot drop or rename a route.
var wantRoutes = []string{
	"DELETE /api/cameras/:name",
	"DELETE /api/cameras/:name/recordings/:file",
	"DELETE /api/tokens/:id",
	"GET /api/auth/me",
	"GET /api/backup",
	"GET /api/backup.db",
	"GET /api/cameras",
	"GET /api/cameras/:name/config",
	"GET /api/cameras/:name/events",
	"GET /api/cameras/:name/live.mjpg",
	"GET /api/cameras/:name/recordings",
	"GET /api/cameras/:name/snapshot.jpg",
	"GET /api/cameras/:name/snapshots",
	"GET /api/discovery/defaults",
	"GET /api/info",
	"GET /api/settings",
	"GET /api/status",
	"GET /api/tokens",
	"GET /auth/methods",
	"GET /docs",
	"GET /healthz",
	"GET /media/:name/:file",
	"GET /media/:name/snapshots/:file",
	"GET /openapi.yaml",
	"POST /api/alarm",
	"POST /api/cameras",
	"POST /api/cameras/:name/:flag",
	"POST /api/cameras/:name/snapshot",
	"POST /api/discovery/scan",
	"POST /api/discovery/streams",
	"POST /api/discovery/test",
	"POST /api/info/check",
	"POST /api/restore",
	"POST /api/tokens",
	"POST /auth/admin",
	"POST /auth/logout",
	"PUT /api/cameras/:name",
	"PUT /api/settings",
}

var wantGoogleRoutes = []string{
	"GET /auth/google/login",
	"GET /login/oauth2/code/google",
}

func googleConfig() *config.Config {
	return &config.Config{Auth: &config.AuthConfig{Google: &config.GoogleConfig{ClientID: "id", ClientSecret: "s", RedirectURL: "https://x/login/oauth2/code/google", AllowedEmails: []string{"a@b.c"}}}}
}

func TestRouteTableIsFrozen(t *testing.T) {
	got := routeList(t, &config.Config{})
	if strings.Join(got, "\n") != strings.Join(wantRoutes, "\n") {
		t.Fatalf("route table changed.\n got: %v\nwant: %v", got, wantRoutes)
	}
}

func TestGoogleRoutesOnlyWhenConfigured(t *testing.T) {
	withGoogle := routeList(t, googleConfig())
	have := map[string]bool{}
	for _, r := range withGoogle {
		have[r] = true
	}
	for _, r := range wantGoogleRoutes {
		if !have[r] {
			t.Errorf("missing %s with Google configured", r)
		}
	}
	for _, r := range routeList(t, &config.Config{}) {
		for _, g := range wantGoogleRoutes {
			if r == g {
				t.Errorf("%s registered without Google", g)
			}
		}
	}
}

func TestOpenAPIPathsAreRouted(t *testing.T) {
	raw, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^  (/\S+):\s*$`)
	braces := regexp.MustCompile(`\{([^}]+)\}`)
	routed := map[string]bool{}
	for _, r := range routeList(t, googleConfig()) {
		routed[strings.SplitN(r, " ", 2)[1]] = true
	}
	for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
		path := braces.ReplaceAllString(m[1], ":$1")
		if !routed[path] {
			t.Errorf("openapi.yaml documents %s but no route serves it", path)
		}
	}
}
