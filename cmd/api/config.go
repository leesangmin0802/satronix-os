package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/configadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type configService interface {
	ConfigSummary(context.Context) (configadmin.ConfigSummary, error)
	ConfigExport(context.Context) (configadmin.ConfigBundle, error)
	ConfigValidate(context.Context, configadmin.ValidateRequest) (configadmin.ValidateResult, error)
	ConfigRestore(context.Context, configadmin.RestoreRequest) (configadmin.RestoreResult, error)
	SystemReset(context.Context, configadmin.ResetRequest) (configadmin.ResetResult, error)
}

func registerConfig(mux *http.ServeMux, authentication *auth.Service, service configService, onTLSReload func()) {
	available := func(w http.ResponseWriter) bool {
		if service == nil {
			configadmin.Reply(w, 0, nil, storage.Failed("config_unavailable"))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /api/system/config/summary", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		sum, err := service.ConfigSummary(r.Context())
		configadmin.Reply(w, http.StatusOK, sum, err)
	})

	mux.HandleFunc("GET /api/system/config/export", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		bundle, err := service.ConfigExport(r.Context())
		if err != nil {
			configadmin.Reply(w, 0, nil, err)
			return
		}
		raw, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			configadmin.Reply(w, 0, nil, storage.Failed("config_unavailable"))
			return
		}
		raw = append(raw, '\n')
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Query().Get("download") == "1" {
			name := fmt.Sprintf("satronix-config-%s.json", time.Now().UTC().Format("20060102-150405"))
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("POST /api/system/config/validate", func(w http.ResponseWriter, r *http.Request) {
		var req configadmin.ValidateRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, configadmin.MaxBundleBytes+4096) || !available(w) {
			return
		}
		res, err := service.ConfigValidate(r.Context(), req)
		configadmin.Reply(w, http.StatusOK, res, err)
	})

	mux.HandleFunc("POST /api/system/config/restore", func(w http.ResponseWriter, r *http.Request) {
		var req configadmin.RestoreRequest
		if !auth.ReadJSONRequestLimit(w, r, &req, configadmin.MaxBundleBytes+16384) || !available(w) {
			return
		}
		res, err := service.ConfigRestore(r.Context(), req)
		if err == nil && onTLSReload != nil {
			onTLSReload()
		}
		configadmin.Reply(w, http.StatusOK, res, err)
	})

	mux.HandleFunc("POST /api/system/reset", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Confirmation    string `json:"confirmation"`
			CurrentPassword string `json:"currentPassword"`
		}
		if !auth.ReadJSONRequest(w, r, &req) || !available(w) {
			return
		}
		if err := authentication.VerifyAdminPassword(auth.TokenFromRequest(r), req.CurrentPassword); err != nil {
			var locked auth.LockedError
			if errors.As(err, &locked) {
				w.Header().Set("Retry-After", strconv.Itoa(locked.RetryAfter))
				configadmin.Reply(w, 0, nil, storage.Failed("login_locked"))
				return
			}
			configadmin.Reply(w, 0, nil, storage.Failed("reset_password_invalid"))
			return
		}
		res, err := service.SystemReset(r.Context(), configadmin.ResetRequest{Confirmation: req.Confirmation})
		if err != nil {
			configadmin.Reply(w, 0, nil, err)
			return
		}
		if err := authentication.ResetToInitial(); err != nil {
			configadmin.Reply(w, 0, nil, storage.Failed("reset_auth_failed"))
			return
		}
		log.Printf("auth: system reset executed ip=%q", auth.NormalizeClientIP(r.RemoteAddr))
		auth.ClearCookie(w, r)
		if onTLSReload != nil {
			onTLSReload()
		}
		configadmin.Reply(w, http.StatusOK, res, nil)
	})
}
