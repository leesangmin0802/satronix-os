package main

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/dockeradmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type dockerService interface {
	Docker(context.Context) (dockeradmin.Snapshot, error)
	DockerAction(context.Context, dockeradmin.Action) (dockeradmin.Job, error)
	DockerJob(context.Context, string) (dockeradmin.Job, error)
	DockerLogs(context.Context, string) (dockeradmin.Logs, error)
}

func registerDocker(mux *http.ServeMux, authentication *auth.Service, service dockerService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			dockeradmin.Reply(w, 503, nil, storage.Failed("docker_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/docker", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			result, err := service.Docker(r.Context())
			dockeradmin.Reply(w, 200, result, err)
		}
	})
	mux.HandleFunc("POST /api/docker/actions", func(w http.ResponseWriter, r *http.Request) {
		var action dockeradmin.Action
		if auth.ReadJSONRequestLimit(w, r, &action, dockeradmin.MaxRequestBytes) && available(w) {
			job, err := service.DockerAction(r.Context(), action)
			dockeradmin.Reply(w, 202, job, err)
		}
	})
	mux.HandleFunc("GET /api/docker/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			job, err := service.DockerJob(r.Context(), r.PathValue("id"))
			dockeradmin.Reply(w, 200, job, err)
		}
	})
	mux.HandleFunc("GET /api/docker/containers/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			logs, err := service.DockerLogs(r.Context(), r.PathValue("id"))
			dockeradmin.Reply(w, 200, logs, err)
		}
	})
	mux.HandleFunc("GET /api/docker/jobs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		id := r.PathValue("id")
		if _, err := service.DockerJob(r.Context(), id); err != nil {
			dockeradmin.Reply(w, 0, nil, err)
			return
		}
		connection, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer connection.CloseNow()
		ctx := connection.CloseRead(r.Context())
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		var updated time.Time
		for {
			session := authentication.SessionForRequest(r)
			if !session.Authenticated || session.MustChangePassword {
				_ = connection.Close(websocket.StatusPolicyViolation, "session expired")
				return
			}
			job, err := service.DockerJob(ctx, id)
			if err != nil {
				return
			}
			if !job.UpdatedAt.Equal(updated) {
				writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err = wsjson.Write(writeCtx, connection, job)
				cancel()
				if err != nil {
					return
				}
				updated = job.UpdatedAt
			}
			if job.Terminal() {
				_ = connection.Close(websocket.StatusNormalClosure, "job finished")
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}
