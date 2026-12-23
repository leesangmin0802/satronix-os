package dockeradmin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func StatusFor(err error) int {
	switch storage.ErrorCode(err) {
	case "invalid_request", "compose_invalid", "compose_unsupported", "compose_invalid_name", "compose_invalid_port", "compose_unsafe_volume", "confirmation_required":
		return 400
	case "container_not_found", "project_not_found", "job_not_found", "image_not_found":
		return 404
	case "docker_busy", "compose_exists", "container_running", "compose_config_changed", "entry_limit", "image_in_use":
		return 409
	case "image_pull_failed":
		return 502
	default:
		return 503
	}
}
func Reply(w http.ResponseWriter, status int, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		status = StatusFor(err)
		value = storage.OperationError{Code: storage.ErrorCode(err)}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	available := func(w http.ResponseWriter) bool {
		if manager == nil {
			Reply(w, 503, nil, storage.Failed("docker_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("GET /docker", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			Reply(w, 200, manager.Snapshot(r.Context()), nil)
		}
	})
	mux.HandleFunc("POST /docker/actions", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		var action Action
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxRequestBytes))
		d.DisallowUnknownFields()
		var extra any
		if d.Decode(&action) != nil || d.Decode(&extra) != io.EOF {
			Reply(w, 400, nil, storage.Failed("invalid_request"))
			return
		}
		job, err := manager.Submit(r.Context(), action)
		Reply(w, 202, job, err)
	})
	mux.HandleFunc("GET /docker/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			job, err := manager.Job(r.PathValue("id"))
			Reply(w, 200, job, err)
		}
	})
	mux.HandleFunc("GET /docker/containers/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		if available(w) {
			logs, err := manager.Logs(r.Context(), r.PathValue("id"))
			Reply(w, 200, logs, err)
		}
	})
	return mux
}
