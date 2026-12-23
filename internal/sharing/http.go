package sharing

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func StatusFor(err error) int {
	switch storage.ErrorCode(err) {
	case "invalid_request", "invalid_user", "invalid_group", "invalid_share", "invalid_grant", "invalid_password", "confirmation_required":
		return http.StatusBadRequest
	case "group_protected":
		return http.StatusForbidden
	case "invalid_credentials":
		return http.StatusUnauthorized
	case "file_login_locked":
		return http.StatusTooManyRequests
	case "account_not_found", "share_not_found":
		return http.StatusNotFound
	case "name_exists", "entry_limit", "sharing_config_changed", "share_volume_unavailable", "share_path_unsafe", "account_changed", "share_deleting":
		return http.StatusConflict
	default:
		return http.StatusServiceUnavailable
	}
}
func Write(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(StatusFor(err))
		value = storage.OperationError{Code: storage.ErrorCode(err)}
	}
	_ = json.NewEncoder(w).Encode(value)
}
func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /sharing/authenticate", func(w http.ResponseWriter, r *http.Request) {
		if manager == nil {
			Write(w, nil, storage.Failed("sharing_unavailable"))
			return
		}
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&body) != nil || decoder.Decode(&extra) != io.EOF {
			Write(w, nil, storage.Failed("invalid_request"))
			return
		}
		id, err := manager.Authenticate(body.Username, body.Password)
		Write(w, id, err)
	})
	mux.HandleFunc("GET /sharing", func(w http.ResponseWriter, r *http.Request) {
		if manager == nil {
			Write(w, nil, storage.Failed("sharing_unavailable"))
			return
		}
		Write(w, manager.Snapshot(r.Context()), nil)
	})
	mux.HandleFunc("POST /sharing/actions", func(w http.ResponseWriter, r *http.Request) {
		if manager == nil {
			Write(w, nil, storage.Failed("sharing_unavailable"))
			return
		}
		var action Action
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&action) != nil || decoder.Decode(&extra) != io.EOF {
			Write(w, nil, storage.Failed("invalid_request"))
			return
		}
		result, err := manager.Perform(r.Context(), action)
		Write(w, result, err)
	})
	return mux
}
