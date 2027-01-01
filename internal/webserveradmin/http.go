package webserveradmin

import (
	"encoding/json"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func Reply(w http.ResponseWriter, status int, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		code := storage.ErrorCode(err)
		httpCode := http.StatusServiceUnavailable
		switch code {
		case "invalid_request", "invalid_web_engine", "invalid_max_upload", "invalid_web_sites",
			"invalid_web_port", "invalid_server_name", "invalid_web_mode", "invalid_document_root",
			"invalid_index_files", "invalid_proxy_target", "invalid_service_action":
			httpCode = http.StatusBadRequest
		case "document_root_not_allowed", "web_port_reserved":
			httpCode = http.StatusForbidden
		case "duplicate_site_binding", "engine_not_installed", "php_not_installed",
			"sample_index_exists", "webserver_config_invalid", "webserver_service_failed":
			httpCode = http.StatusConflict
		}
		w.WriteHeader(httpCode)
		_ = json.NewEncoder(w).Encode(storage.OperationError{Code: code})
		return
	}
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func Handler(m *Manager) http.Handler {
	mux := http.NewServeMux()
	ready := func(w http.ResponseWriter) bool {
		if m == nil {
			Reply(w, 0, nil, storage.Failed("webserver_unavailable"))
			return false
		}
		return true
	}

	mux.HandleFunc("GET /webserver", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		Reply(w, http.StatusOK, m.Snapshot(r.Context()), nil)
	})

	mux.HandleFunc("PUT /webserver/config", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		var req Config
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		snap, err := m.ApplyConfig(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /webserver/service", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		var req ServiceActionRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		snap, err := m.ControlService(r.Context(), req.Action)
		Reply(w, http.StatusOK, snap, err)
	})

	mux.HandleFunc("POST /webserver/init-root", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		var req InitRootRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
			Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		path, err := m.InitDocumentRoot(r.Context(), req)
		Reply(w, http.StatusOK, map[string]string{"file": path}, err)
	})

	mux.HandleFunc("GET /webserver/logs", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		Reply(w, http.StatusOK, m.Logs(r.Context()), nil)
	})

	return mux
}
