package securityadmin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

// Handler exposes security audit, security update, and reboot endpoints on the agent Unix socket.
func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	unavailable := func(w http.ResponseWriter) bool {
		if manager == nil {
			Reply(w, 0, nil, storage.Failed("security_admin_unavailable"))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /security/audit", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.AuditSnapshot(r.Context()), nil)
	})

	mux.HandleFunc("POST /security/audit/run", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		var req AuditRunRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		target, err := req.NormalizedTarget()
		if err != nil {
			Reply(w, 0, nil, err)
			return
		}
		snap, err := manager.RunAudit(r.Context(), target)
		Reply(w, http.StatusAccepted, snap, err)
	})

	mux.HandleFunc("GET /system/updates", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.UpdatesSnapshot(r.Context()), nil)
	})

	mux.HandleFunc("PUT /system/updates/policy", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		var req UpdatesPolicy
		if !decodeJSON(w, r, &req) {
			return
		}
		snap, err := manager.SetUpdatesPolicy(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /system/updates/check", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		snap, err := manager.CheckUpdates(r.Context())
		Reply(w, http.StatusAccepted, snap, err)
	})

	mux.HandleFunc("POST /system/updates/apply", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		snap, err := manager.ApplySecurityUpdates(r.Context())
		Reply(w, http.StatusAccepted, snap, err)
	})

	mux.HandleFunc("POST /system/updates/reboot", func(w http.ResponseWriter, r *http.Request) {
		if !unavailable(w) {
			return
		}
		err := manager.RebootSystem(r.Context())
		Reply(w, http.StatusAccepted, map[string]any{"rebooting": true}, err)
	})

	return mux
}

func Reply(w http.ResponseWriter, okCode int, value any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		errCode := storage.ErrorCode(err)
		switch errCode {
		case "invalid_audit_target", "invalid_reboot_time":
			code = http.StatusBadRequest
		case "security_audit_busy", "security_updates_busy", "security_updates_config_changed":
			code = http.StatusConflict
		case "lynis_not_installed", "debsecan_not_installed", "unattended_upgrades_not_installed", "security_admin_unavailable":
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

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil && err != io.EOF {
		Reply(w, 0, nil, storage.Failed("invalid_audit_target"))
		return false
	}
	return true
}
