package networkadmin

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
		case "invalid_request", "invalid_interface", "invalid_ip_address", "invalid_prefix", "invalid_gateway", "invalid_dns", "invalid_mdns_hostname", "network_config_invalid", "invalid_port", "invalid_protocol", "invalid_traffic_limit":
			status = http.StatusBadRequest
		case "network_interface_not_found", "network_pending_confirmation", "network_not_pending", "network_applying", "network_config_changed", "mdns_config_changed", "traffic_rule_limit", "traffic_rule_not_found":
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
			Reply(w, 0, nil, storage.Failed("network_unavailable"))
			return true
		}
		return false
	}
	mux.HandleFunc("GET /network", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snapshot, err := manager.Snapshot(r.Context())
		Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("POST /network/interface", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req ApplyInterfaceRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snapshot, err := manager.ApplyInterface(r.Context(), req)
		Reply(w, http.StatusAccepted, snapshot, err)
	})
	mux.HandleFunc("POST /network/confirm", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snapshot, err := manager.Confirm(r.Context())
		Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("POST /network/rollback", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snapshot, err := manager.Rollback(r.Context())
		Reply(w, http.StatusAccepted, snapshot, err)
	})
	mux.HandleFunc("PUT /network/mdns", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req MDNSRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snapshot, err := manager.SetMDNS(r.Context(), req)
		Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("POST /network/traffic", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req TrafficRuleRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snapshot, err := manager.AddTrafficRule(r.Context(), req)
		Reply(w, http.StatusCreated, snapshot, err)
	})
	mux.HandleFunc("PUT /network/traffic/toggle", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req ToggleTrafficRuleRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snapshot, err := manager.ToggleTrafficRule(r.Context(), req)
		Reply(w, http.StatusOK, snapshot, err)
	})
	mux.HandleFunc("DELETE /network/traffic/{id}", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snapshot, err := manager.DeleteTrafficRule(r.Context(), r.PathValue("id"))
		Reply(w, http.StatusOK, snapshot, err)
	})
	return mux
}
