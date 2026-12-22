package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/securityadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type securityUpdatesService interface {
	SecurityAudit(context.Context) (securityadmin.AuditSnapshot, error)
	RunSecurityAudit(context.Context, securityadmin.AuditTarget) (securityadmin.AuditSnapshot, error)
	SystemUpdates(context.Context) (securityadmin.UpdatesSnapshot, error)
	ApplySystemUpdatesPolicy(context.Context, securityadmin.UpdatesPolicy) (securityadmin.UpdatesSnapshot, error)
	CheckSystemUpdates(context.Context) (securityadmin.UpdatesSnapshot, error)
	ApplySystemSecurityUpdates(context.Context) (securityadmin.UpdatesSnapshot, error)
	RebootSystem(context.Context) error
}

func registerSecurityUpdates(mux *http.ServeMux, service securityUpdatesService) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			securityadmin.Reply(w, 0, nil, storage.Failed("security_admin_unavailable"))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /api/security/audit", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.SecurityAudit(r.Context())
		securityadmin.Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /api/security/audit/run", func(w http.ResponseWriter, r *http.Request) {
		var req securityadmin.AuditRunRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		target, err := req.NormalizedTarget()
		if err != nil {
			securityadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.RunSecurityAudit(r.Context(), target)
		securityadmin.Reply(w, http.StatusAccepted, snap, err)
	})

	mux.HandleFunc("GET /api/system/updates", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.SystemUpdates(r.Context())
		securityadmin.Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("PUT /api/system/updates/policy", func(w http.ResponseWriter, r *http.Request) {
		var req securityadmin.UpdatesPolicy
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		norm, err := req.Normalized()
		if err != nil {
			securityadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.ApplySystemUpdatesPolicy(r.Context(), norm)
		securityadmin.Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /api/system/updates/check", func(w http.ResponseWriter, r *http.Request) {
		var empty struct{}
		if !auth.ReadJSONRequest(w, r, &empty) || !available(w) {
			return
		}
		snap, err := service.CheckSystemUpdates(r.Context())
		securityadmin.Reply(w, http.StatusAccepted, snap, err)
	})

	mux.HandleFunc("POST /api/system/updates/apply", func(w http.ResponseWriter, r *http.Request) {
		var empty struct{}
		if !auth.ReadJSONRequest(w, r, &empty) || !available(w) {
			return
		}
		snap, err := service.ApplySystemSecurityUpdates(r.Context())
		securityadmin.Reply(w, http.StatusAccepted, snap, err)
	})

	mux.HandleFunc("POST /api/system/reboot", func(w http.ResponseWriter, r *http.Request) {
		var empty struct{}
		if !auth.ReadJSONRequest(w, r, &empty) || !available(w) {
			return
		}
		err := service.RebootSystem(r.Context())
		securityadmin.Reply(w, http.StatusAccepted, map[string]any{"rebooting": true}, err)
	})
}
