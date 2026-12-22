package main

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/smartadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type smartService interface {
	Smart(context.Context) (smartadmin.Snapshot, error)
	SmartAction(context.Context, smartadmin.Request) (smartadmin.Job, error)
}

func registerSmart(mux *http.ServeMux, readStorage func(context.Context) (storage.Inventory, error), authentication *auth.Service, service smartService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			smartadmin.Reply(w, 0, nil, storage.Failed("agent_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/storage/smart", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snapshot, err := service.Smart(r.Context())
		smartadmin.Reply(w, 200, snapshot, err)
	})
	mux.HandleFunc("POST /api/storage/smart/actions", func(w http.ResponseWriter, r *http.Request) {
		var request smartadmin.Request
		if !auth.ReadJSONRequest(w, r, &request) {
			return
		}
		if err := request.Validate(); err != nil {
			smartadmin.Reply(w, 0, nil, err)
			return
		}
		inventory, err := readStorage(r.Context())
		if err == nil {
			_, err = smartadmin.FindDisk(inventory, request.Disk)
		}
		if err != nil {
			smartadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		result, err := service.SmartAction(r.Context(), request)
		smartadmin.Reply(w, http.StatusAccepted, result, err)
	})
	mux.HandleFunc("GET /api/storage/smart/events", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		connection, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer connection.CloseNow()
		ctx := connection.CloseRead(r.Context())
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		var revision uint64
		initial := true
		for {
			session := authentication.SessionForRequest(r)
			if !session.Authenticated || session.MustChangePassword || session.FileUser {
				_ = connection.Close(websocket.StatusPolicyViolation, "session expired")
				return
			}
			snapshot, err := service.Smart(ctx)
			if err != nil {
				return
			}
			if initial || snapshot.Revision != revision {
				writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err = wsjson.Write(writeCtx, connection, snapshot)
				cancel()
				if err != nil {
					return
				}
				initial = false
				revision = snapshot.Revision
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}
