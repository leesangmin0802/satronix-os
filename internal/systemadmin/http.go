package systemadmin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func Reply(w http.ResponseWriter, status int, value any, err error) {
	if err != nil {
		code := storage.ErrorCode(err)
		switch code {
		case "invalid_request", "invalid_ssh_port", "ssh_port_reserved", "ssh_config_invalid", "invalid_timezone", "invalid_ntp_server", "invalid_log_source", "invalid_log_level", "invalid_device", "device_not_external", "invalid_power_action", "invalid_service_action":
			status = http.StatusBadRequest
		case "device_protected", "power_password_invalid", "service_not_allowed":
			status = http.StatusForbidden
		case "ssh_config_changed", "time_config_changed", "device_not_mounted", "unmount_failed", "service_action_failed":
			status = http.StatusConflict
		case "login_locked":
			status = http.StatusTooManyRequests
		default:
			status = http.StatusServiceUnavailable
		}
		value = storage.OperationError{Code: code}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeStrict(w http.ResponseWriter, r *http.Request, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(dst) != nil || decoder.Decode(&extra) != io.EOF {
		Reply(w, 0, nil, storage.Failed("invalid_request"))
		return false
	}
	return true
}

func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	unavailable := func(w http.ResponseWriter) bool {
		if manager == nil {
			Reply(w, 0, nil, storage.Failed("system_unavailable"))
			return true
		}
		return false
	}
	mux.HandleFunc("GET /system/overview", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.Overview(r.Context()), nil)
	})
	mux.HandleFunc("GET /system/ssh", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.SSH(r.Context()), nil)
	})
	mux.HandleFunc("PUT /system/ssh", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req SSHRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.ApplySSH(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /system/time", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.Time(r.Context())
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /system/time", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req TimeRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.ApplyTime(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /system/external-devices", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.ExternalDevices(r.Context())
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /system/external-devices/unmount", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req UnmountDeviceRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.UnmountExternalDevice(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /system/logs", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		q, err := ParseLogQuery(r.URL.Query())
		if err != nil {
			Reply(w, 0, nil, err)
			return
		}
		snap, err := manager.Logs(r.Context(), q)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /system/power", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req PowerRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		err := manager.Power(r.Context(), req)
		Reply(w, http.StatusAccepted, map[string]any{"accepted": err == nil, "action": req.Action}, err)
	})
	mux.HandleFunc("GET /system/services", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.ManagedServices(r.Context()), nil)
	})
	mux.HandleFunc("POST /system/services/{unit}", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req ServiceActionRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.ControlManagedService(r.Context(), r.PathValue("unit"), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /system/terminal/ws", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		manager.ServeTerminalHTTP(w, r)
	})
	return mux
}
