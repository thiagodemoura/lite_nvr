package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGinHandlerSetsPathValues(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	defer gin.SetMode(oldMode)

	router := gin.New()
	router.GET("/cameras/:name/:flag", ginHandler(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s:%s", r.PathValue("name"), r.PathValue("flag"))
	}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/cameras/front/record", nil))

	if recorder.Code != http.StatusOK || recorder.Body.String() != "front:record" {
		t.Fatalf("got status %d and body %q, want 200 and %q", recorder.Code, recorder.Body.String(), "front:record")
	}
}

func TestServerGinMiddleware(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	defer gin.SetMode(oldMode)

	handler := newServer(&Config{Auth: &AuthConfig{User: "admin", Password: "secret"}}, nil, nil, nil)

	tests := []struct {
		name       string
		method     string
		path       string
		user       string
		password   string
		content    string
		wantStatus int
		wantBody   string
	}{
		{name: "health bypasses auth", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK, wantBody: "ok"},
		{name: "api requires basic auth", method: http.MethodGet, path: "/api/info", wantStatus: http.StatusUnauthorized},
		{name: "authorized api works", method: http.MethodGet, path: "/api/info", user: "admin", password: "secret", wantStatus: http.StatusOK},
		{name: "commands require json", method: http.MethodPost, path: "/api/cameras", user: "admin", password: "secret", wantStatus: http.StatusUnsupportedMediaType},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.user != "" {
				request.SetBasicAuth(tt.user, tt.password)
			}
			if tt.content != "" {
				request.Header.Set("Content-Type", tt.content)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d; body: %s", recorder.Code, tt.wantStatus, recorder.Body.String())
			}
			if tt.wantBody != "" && recorder.Body.String() != tt.wantBody {
				t.Fatalf("got body %q, want %q", recorder.Body.String(), tt.wantBody)
			}
		})
	}
}
