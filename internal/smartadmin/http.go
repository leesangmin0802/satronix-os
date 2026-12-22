package smartadmin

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
		case "invalid_request", "confirmation_required":
			status = http.StatusBadRequest
		case "disk_changed", "disk_read_only", "smart_busy", "smart_test_unavailable", "smart_test_running", "smart_test_not_running":
			status = http.StatusConflict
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

func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /smart", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, 200, manager.Snapshot(), nil)
	})
	mux.HandleFunc("POST /smart/actions", func(w http.ResponseWriter, r *http.Request) {
		var request Request
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&request) != nil || decoder.Decode(&extra) != io.EOF {
			Reply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		result, err := manager.Submit(r.Context(), request)
		Reply(w, http.StatusAccepted, result, err)
	})
	return mux
}
