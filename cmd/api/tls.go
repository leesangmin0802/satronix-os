package main

import (
	"context"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
)

type tlsService interface {
	TLS(context.Context) (tlsadmin.Snapshot, error)
	ApplyTLSPolicy(context.Context, tlsadmin.PolicyRequest) (tlsadmin.Snapshot, error)
	ConfirmTLS(context.Context) (tlsadmin.Snapshot, error)
	RollbackTLS(context.Context) (tlsadmin.Snapshot, error)
	GenerateSelfSignedTLS(context.Context, tlsadmin.SelfSignedRequest) (tlsadmin.Snapshot, error)
	UploadCustomTLS(context.Context, tlsadmin.CustomCertRequest) (tlsadmin.Snapshot, error)
	SetACMEConfig(context.Context, tlsadmin.ACMEConfigRequest) (tlsadmin.Snapshot, error)
	IssueACME(context.Context, tlsadmin.ACMEIssueRequest) (tlsadmin.Snapshot, error)
	TLSChallenge(context.Context, string) (string, error)
	SetDefaultTLSCertificate(context.Context, string) (tlsadmin.Snapshot, error)
	DeleteTLSCertificate(context.Context, string) (tlsadmin.Snapshot, error)
	ExportTLSCertificate(context.Context, string) (tlsadmin.ExportCertResult, error)
	CreateTLSCSR(context.Context, tlsadmin.CSRRequest) (tlsadmin.CSRResult, error)
	DeleteTLSCSR(context.Context, string) (tlsadmin.Snapshot, error)
}

func registerTLS(mux *http.ServeMux, service tlsService, onTriggerReload func()) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			tlsadmin.Reply(w, 0, nil, storage.Failed("tls_unavailable"))
			return false
		}
		return true
	}
	trigger := func() {
		if onTriggerReload != nil {
			onTriggerReload()
		}
	}
	mux.HandleFunc("GET /api/security/tls", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		snap, err := service.TLS(r.Context())
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/policy", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.PolicyRequest
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		if err := req.Validate(0); err != nil {
			tlsadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.ApplyTLSPolicy(r.Context(), req)
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.ConfirmTLS(r.Context())
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/rollback", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.RollbackTLS(r.Context())
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/self-signed", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.SelfSignedRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, 8192) {
			return
		}
		if _, err := req.Normalized(); err != nil {
			tlsadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.GenerateSelfSignedTLS(r.Context(), req)
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/custom", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.CustomCertRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, 256*1024) {
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.UploadCustomTLS(r.Context(), req)
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /api/security/tls/acme/config", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.ACMEConfigRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, 8192) {
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.SetACMEConfig(r.Context(), req)
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/acme/issue", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.ACMEIssueRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, 8192) {
			return
		}
		// Never allow untrusted callers to override the ACME directory URL.
		if req.DirectoryURL != "" {
			tlsadmin.Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		if _, _, err := req.Normalized(); err != nil {
			tlsadmin.Reply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		snap, err := service.IssueACME(r.Context(), req)
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /api/security/tls/certs/default", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.SetDefaultCertRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, 4096) || !available(w) {
			return
		}
		snap, err := service.SetDefaultTLSCertificate(r.Context(), req.ID)
		if err == nil {
			trigger()
		}
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("DELETE /api/security/tls/certs/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.DeleteTLSCertificate(r.Context(), r.PathValue("id"))
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /api/security/tls/certs/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		res, err := service.ExportTLSCertificate(r.Context(), r.PathValue("id"))
		tlsadmin.Reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("POST /api/security/tls/csr", func(w http.ResponseWriter, r *http.Request) {
		var req tlsadmin.CSRRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, 8192) || !available(w) {
			return
		}
		res, err := service.CreateTLSCSR(r.Context(), req)
		tlsadmin.Reply(w, http.StatusCreated, res, err)
	})
	mux.HandleFunc("DELETE /api/security/tls/csr/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		snap, err := service.DeleteTLSCSR(r.Context(), r.PathValue("id"))
		tlsadmin.Reply(w, http.StatusOK, snap, err)
	})
}
