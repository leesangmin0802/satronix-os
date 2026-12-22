package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
)

type systemService interface {
	SystemOverview(context.Context) (systemadmin.Overview, error)
	SystemSSH(context.Context) (systemadmin.SSHStatus, error)
	ApplySystemSSH(context.Context, systemadmin.SSHRequest) (systemadmin.SSHStatus, error)
	SystemTime(context.Context) (systemadmin.TimeStatus, error)
	ApplySystemTime(context.Context, systemadmin.TimeRequest) (systemadmin.TimeStatus, error)
	ExternalDevices(context.Context) (systemadmin.ExternalDevicesSnapshot, error)
}

func registerSystem(mux *http.ServeMux, authentication *auth.Service, service systemService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			systemadmin.Reply(w, 0, nil, storage.Failed("system_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/system/overview", func(w http.ResponseWriter, r *http.Request) {
		var overview systemadmin.Overview
		if service != nil {
			if data, err := service.SystemOverview(r.Context()); err == nil {
				overview = data
			}
		}
		clients := make([]systemadmin.ConnectedClient, 0, len(overview.Clients)+4)
		for _, webClient := range authentication.ActiveClients() {
			ts := webClient.LastSeen
			clients = append(clients, systemadmin.ConnectedClient{
				IP:       webClient.IP,
				Protocol: "web",
				User:     webClient.Username,
				LastSeen: &ts,
			})
		}
		clients = append(clients, overview.Clients...)
		overview.Clients = clients
		systemadmin.Reply(w, http.StatusOK, overview, nil)
	})
	mux.HandleFunc("GET /api/system/ssh", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.SystemSSH(r.Context())
		systemadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /api/system/ssh", func(w http.ResponseWriter, r *http.Request) {
		var req systemadmin.SSHRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if err := req.Validate(); err != nil {
			systemadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.ApplySystemSSH(r.Context(), req)
		systemadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /api/system/time", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.SystemTime(r.Context())
		systemadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /api/system/time", func(w http.ResponseWriter, r *http.Request) {
		var req systemadmin.TimeRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := req.Normalized(); err != nil {
			systemadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.ApplySystemTime(r.Context(), req)
		systemadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /api/system/external-devices", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.ExternalDevices(r.Context())
		systemadmin.Reply(w, http.StatusOK, snap, err)
	})
}
