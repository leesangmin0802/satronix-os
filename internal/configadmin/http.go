package configadmin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	unavailable := func(w http.ResponseWriter) bool {
		if manager == nil {
			Reply(w, 0, nil, storage.Failed("config_unavailable"))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /system/config/summary", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		sum, err := manager.Summary(r.Context())
		Reply(w, http.StatusOK, sum, err)
	})

	mux.HandleFunc("GET /system/config/export", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		bundle, err := manager.Export(r.Context())
		Reply(w, http.StatusOK, bundle, err)
	})

	mux.HandleFunc("POST /system/config/validate", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		var req ValidateRequest
		if !decodeJSON(w, r, &req, MaxBundleBytes+4096) {
			return
		}
		res := manager.Validate(req)
		Reply(w, http.StatusOK, res, nil)
	})

	mux.HandleFunc("POST /system/config/restore", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		var req RestoreRequest
		if !decodeJSON(w, r, &req, MaxBundleBytes+16384) {
			return
		}
		res, err := manager.Restore(r.Context(), req)
		Reply(w, http.StatusOK, res, err)
	})

	mux.HandleFunc("POST /system/reset", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		var req ResetRequest
		if !decodeJSON(w, r, &req, 4096) {
			return
		}
		res, err := manager.Reset(r.Context(), req)
		Reply(w, http.StatusOK, res, err)
	})

	return mux
}

func Reply(w http.ResponseWriter, okCode int, value any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		errCode := storage.ErrorCode(err)
		switch errCode {
		case "invalid_config_bundle", "reset_confirmation_mismatch", "invalid_request":
			code = http.StatusBadRequest
		case "reset_password_invalid":
			code = http.StatusUnauthorized
		case "login_locked":
			code = http.StatusTooManyRequests
		case "config_unavailable":
			code = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": errCode})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(okCode)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		Reply(w, 0, nil, storage.Failed("invalid_request"))
		return false
	}
	return true
}
