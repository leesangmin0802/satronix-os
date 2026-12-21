package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type sharingService interface {
	Sharing(context.Context) (sharing.Snapshot, error)
	SharingAction(context.Context, sharing.Action) (sharing.Snapshot, error)
}

func registerSharing(mux *http.ServeMux, service sharingService) {
	mux.HandleFunc("GET /api/sharing", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			sharing.Write(w, nil, storage.Failed("sharing_unavailable"))
			return
		}
		result, err := service.Sharing(r.Context())
		sharing.Write(w, result, err)
	})
	mux.HandleFunc("POST /api/sharing/actions", func(w http.ResponseWriter, r *http.Request) {
		var action sharing.Action
		if !auth.ReadJSONRequest(w, r, &action) {
			return
		}
		if service == nil {
			sharing.Write(w, nil, storage.Failed("sharing_unavailable"))
			return
		}
		result, err := service.SharingAction(r.Context(), action)
		sharing.Write(w, result, err)
	})
}
