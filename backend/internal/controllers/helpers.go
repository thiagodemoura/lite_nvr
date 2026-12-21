package controllers

import (
	"net/http"

	"litenvr/internal/services"
	"litenvr/internal/views"
)

// camera finds the camera named in the route (:name); it answers 404 and returns nil when there is none.
func camera(reg *services.Registry, w http.ResponseWriter, r *http.Request) *services.Camera {
	c := reg.Get(r.PathValue("name"))
	if c == nil {
		views.HTTPError(w, http.StatusNotFound, "câmera não encontrada")
	}
	return c
}
