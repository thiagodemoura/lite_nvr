package controllers

import (
	"context"
	"encoding/json"
	"litenvr/internal/config"
	"litenvr/internal/services"
	"litenvr/internal/views"
	"net"
	"net/http"
	"strings"
	"time"
)

// DiscoveryController serves the routes under its prefix (see docs/superpowers/specs/2026-12-20-mvc-backend-design.md).
type DiscoveryController struct {
	cfg *config.Config
	reg *services.Registry
}

func NewDiscoveryController(cfg *config.Config, reg *services.Registry) *DiscoveryController {
	return &DiscoveryController{
		cfg: cfg,
		reg: reg,
	}
}

func (ctl *DiscoveryController) Defaults(w http.ResponseWriter, r *http.Request) {
	views.WriteJSON(w, map[string]string{"subnet": services.DefaultSubnet()})
}

func (ctl *DiscoveryController) Scan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Subnet string `json:"subnet"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if body.Subnet == "" {
		body.Subnet = services.DefaultSubnet()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	devs, err := services.Discover(ctx, body.Subnet)
	if err != nil {
		views.HTTPError(w, http.StatusBadRequest, err.Error())
		return
	}
	used := map[string]string{}
	for _, c := range ctl.reg.All() {
		used[services.HostOf(c.Config().RecordURL)] = c.Name()
		used[services.HostOf(c.Config().SubURL)] = c.Name()
	}
	for i := range devs {
		devs[i].Configured = used[devs[i].IP]
	}
	views.WriteJSON(w, map[string]any{"subnet": body.Subnet, "devices": devs})
}

func (ctl *DiscoveryController) Streams(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP       string `json:"ip"`
		ONVIF    string `json:"onvif"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	if net.ParseIP(body.IP) == nil {
		views.HTTPError(w, http.StatusBadRequest, "ip inválido")
		return
	}
	if body.ONVIF != "" && !strings.HasPrefix(body.ONVIF, "http://") && !strings.HasPrefix(body.ONVIF, "https://") {
		views.HTTPError(w, http.StatusBadRequest, "endereço ONVIF deve começar com http://")
		return
	}
	views.WriteJSON(w, services.FindStreams(r.Context(), body.IP, body.ONVIF, body.User, body.Password))
}

func (ctl *DiscoveryController) Test(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	views.WriteJSON(w, services.TestStream(r.Context(), ctl.cfg.FFmpeg, body.URL))
}
