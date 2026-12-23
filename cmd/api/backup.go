package main

import (
	"context"
	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/backupadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"net/http"
	"time"
)

type backupService interface {
	BackupStatus(context.Context) (backupadmin.Status, error)
	BackupEnabled(context.Context, bool) error
	BackupPlan(context.Context, backupadmin.Plan) (backupadmin.Plan, error)
	BackupDeletePlan(context.Context, string) error
	BackupAction(context.Context, backupadmin.Action) (backupadmin.Job, error)
	BackupJob(context.Context, string) (backupadmin.Job, error)
	BackupKey(context.Context, string) (string, error)
	BackupDisconnect(context.Context, string, string) error
}

func registerBackup(mux *http.ServeMux, authentication *auth.Service, service backupService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			backupadmin.Reply(w, nil, storage.Failed("backup_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/backup", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			data, err := service.BackupStatus(r.Context())
			backupadmin.Reply(w, data, err)
		}
	})
	mux.HandleFunc("PUT /api/backup/settings", func(w http.ResponseWriter, r *http.Request) {
		var value struct {
			Enabled *bool `json:"enabled"`
		}
		if !auth.ReadJSONRequest(w, r, &value) || !available(w) {
			return
		}
		if value.Enabled == nil {
			backupadmin.Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		err := service.BackupEnabled(r.Context(), *value.Enabled)
		backupadmin.Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST /api/backup/plans", func(w http.ResponseWriter, r *http.Request) {
		var plan backupadmin.Plan
		if !auth.ReadJSONRequest(w, r, &plan) || !available(w) {
			return
		}
		result, err := service.BackupPlan(r.Context(), plan)
		backupadmin.Reply(w, result, err)
	})
	mux.HandleFunc("DELETE /api/backup/plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		var value struct{}
		if !auth.ReadJSONRequest(w, r, &value) || !available(w) {
			return
		}
		err := service.BackupDeletePlan(r.Context(), r.PathValue("id"))
		backupadmin.Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST /api/backup/actions", func(w http.ResponseWriter, r *http.Request) {
		var action backupadmin.Action
		if !auth.ReadJSONRequestLimit(w, r, &action, 16384) || !available(w) {
			return
		}
		if err := action.Validate(); err != nil {
			backupadmin.Reply(w, nil, err)
			return
		}
		job, err := service.BackupAction(r.Context(), action)
		backupadmin.Reply(w, job, err)
	})
	mux.HandleFunc("GET /api/backup/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			job, err := service.BackupJob(r.Context(), r.PathValue("id"))
			backupadmin.Reply(w, job, err)
		}
	})
	mux.HandleFunc("DELETE /api/backup/repositories/{id}", func(w http.ResponseWriter, r *http.Request) {
		var value struct {
			Confirmation string `json:"confirmation"`
		}
		if !auth.ReadJSONRequest(w, r, &value) || !available(w) {
			return
		}
		err := service.BackupDisconnect(r.Context(), r.PathValue("id"), value.Confirmation)
		backupadmin.Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("GET /api/backup/repositories/{id}/key", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			key, err := service.BackupKey(r.Context(), r.PathValue("id"))
			backupadmin.Reply(w, struct {
				Key string `json:"key"`
			}{key}, err)
		}
	})
	mux.HandleFunc("GET /api/backup/jobs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		id := r.PathValue("id")
		if _, err := service.BackupJob(r.Context(), id); err != nil {
			backupadmin.Reply(w, nil, err)
			return
		}
		streamJobEvents(w, r, authentication,
			func(ctx context.Context) (backupadmin.Job, error) { return service.BackupJob(ctx, id) },
			func(job backupadmin.Job) time.Time { return job.UpdatedAt },
			func(job backupadmin.Job) bool { return job.Terminal() },
			"finished",
		)
	})
}
