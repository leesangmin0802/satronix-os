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

func registerSharing(mux *http.ServeMux, authentication *auth.Service, service sharingService) {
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
		if !auth.ReadJSONRequestLimit(w, r, &action, 16384) {
			return
		}
		if service == nil {
			sharing.Write(w, nil, storage.Failed("sharing_unavailable"))
			return
		}
		result, err := service.SharingAction(r.Context(), action)
		if err == nil && authentication != nil {
			switch action.Action {
			case "user-revoke-sessions", "user-delete", "user-password":
				authentication.RevokeUserSessions(action.Name)
			case "user-update":
				if !action.Enabled {
					authentication.RevokeUserSessions(action.Name)
				}
			}
		}
		sharing.Write(w, result, err)
	})
}
