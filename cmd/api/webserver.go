package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/webserveradmin"
)

type webServerService interface {
	WebServer(context.Context) (webserveradmin.Snapshot, error)
	ApplyWebServerConfig(context.Context, webserveradmin.Config) (webserveradmin.Snapshot, error)
	ControlWebServerService(context.Context, webserveradmin.ServiceActionRequest) (webserveradmin.Snapshot, error)
	InitWebServerRoot(context.Context, webserveradmin.InitRootRequest) (string, error)
	WebServerLogs(context.Context) (webserveradmin.LogsResponse, error)
}

func registerWebServer(mux *http.ServeMux, service webServerService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			webserveradmin.Reply(w, 0, nil, storage.Failed("webserver_unavailable"))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /api/webserver", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.WebServer(r.Context())
		webserveradmin.Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("PUT /api/webserver/config", func(w http.ResponseWriter, r *http.Request) {
		var req webserveradmin.Config
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.ApplyWebServerConfig(r.Context(), req)
		webserveradmin.Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /api/webserver/service", func(w http.ResponseWriter, r *http.Request) {
		var req webserveradmin.ServiceActionRequest
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.ControlWebServerService(r.Context(), req)
		webserveradmin.Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /api/webserver/init-root", func(w http.ResponseWriter, r *http.Request) {
		var req webserveradmin.InitRootRequest
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		file, err := service.InitWebServerRoot(r.Context(), req)
		webserveradmin.Reply(w, http.StatusOK, map[string]string{"file": file}, err)
	})

	mux.HandleFunc("GET /api/webserver/logs", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		logs, err := service.WebServerLogs(r.Context())
		webserveradmin.Reply(w, http.StatusOK, logs, err)
	})
}
