package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/networkadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type networkService interface {
	Network(context.Context) (networkadmin.Snapshot, error)
	ApplyNetworkInterface(context.Context, networkadmin.ApplyInterfaceRequest) (networkadmin.Snapshot, error)
	ConfirmNetwork(context.Context) (networkadmin.Snapshot, error)
	RollbackNetwork(context.Context) (networkadmin.Snapshot, error)
	SetNetworkMDNS(context.Context, networkadmin.MDNSRequest) (networkadmin.Snapshot, error)
	AddNetworkTrafficRule(context.Context, networkadmin.TrafficRuleRequest) (networkadmin.Snapshot, error)
	ToggleNetworkTrafficRule(context.Context, networkadmin.ToggleTrafficRuleRequest) (networkadmin.Snapshot, error)
	DeleteNetworkTrafficRule(context.Context, string) (networkadmin.Snapshot, error)
}

func registerNetwork(mux *http.ServeMux, service networkService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			networkadmin.Reply(w, 0, nil, storage.Failed("network_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/network", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snapshot, err := service.Network(r.Context())
		networkadmin.Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("POST /api/network/interface", func(w http.ResponseWriter, r *http.Request) {
		var req networkadmin.ApplyInterfaceRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := req.Normalized(); err != nil {
			networkadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.ApplyNetworkInterface(r.Context(), req)
		networkadmin.Reply(w, http.StatusAccepted, snapshot, err)
	})
	mux.HandleFunc("POST /api/network/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.ConfirmNetwork(r.Context())
		networkadmin.Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("POST /api/network/rollback", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.RollbackNetwork(r.Context())
		networkadmin.Reply(w, http.StatusAccepted, snapshot, err)
	})
	mux.HandleFunc("PUT /api/network/mdns", func(w http.ResponseWriter, r *http.Request) {
		var req networkadmin.MDNSRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := req.Normalized(); err != nil {
			networkadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.SetNetworkMDNS(r.Context(), req)
		networkadmin.Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("POST /api/network/traffic", func(w http.ResponseWriter, r *http.Request) {
		var req networkadmin.TrafficRuleRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if _, err := networkadmin.ParseTrafficRuleRequest(req); err != nil {
			networkadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.AddNetworkTrafficRule(r.Context(), req)
		networkadmin.Reply(w, http.StatusCreated, snapshot, err)
	})
	mux.HandleFunc("PUT /api/network/traffic/toggle", func(w http.ResponseWriter, r *http.Request) {
		var req networkadmin.ToggleTrafficRuleRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if !storage.ValidJobID(req.ID) {
			networkadmin.Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.ToggleNetworkTrafficRule(r.Context(), req)
		networkadmin.Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("DELETE /api/network/traffic/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{}
		if !auth.ReadJSONRequest(w, r, &body) {
			return
		}
		id := r.PathValue("id")
		if !storage.ValidJobID(id) {
			networkadmin.Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		if !available(w) {
			return
		}
		snapshot, err := service.DeleteNetworkTrafficRule(r.Context(), id)
		networkadmin.Reply(w, http.StatusOK, snapshot, err)
	})
}
