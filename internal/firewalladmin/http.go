package firewalladmin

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
		case "invalid_request", "invalid_port", "invalid_protocol", "invalid_source_cidr", "firewall_config_invalid":
			status = http.StatusBadRequest
		case "firewall_pending_confirmation", "firewall_not_pending", "firewall_applying", "firewall_config_changed", "firewall_rule_exists", "firewall_rule_not_found", "firewall_rule_limit":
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
			Reply(w, 0, nil, storage.Failed("firewall_unavailable"))
			return true
		}
		return false
	}
	mux.HandleFunc("GET /security/firewall", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.Snapshot(r.Context()), nil)
	})
	mux.HandleFunc("POST /security/firewall/policy", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req PolicyRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.ApplyPolicy(r.Context(), req)
		Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/confirm", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.Confirm(r.Context())
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/rollback", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.Rollback(r.Context())
		Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/sync", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.Sync(r.Context())
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/rules", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req RuleRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.AddRule(r.Context(), req)
		Reply(w, http.StatusCreated, snap, err)
	})
	mux.HandleFunc("PUT /security/firewall/rules/toggle", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req ToggleRuleRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.ToggleRule(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("DELETE /security/firewall/rules/{id}", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.DeleteRule(r.Context(), r.PathValue("id"))
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/rules/move", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req MoveRuleRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.MoveRule(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /security/firewall/autoblock", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req AutoBlockPolicy
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.SetAutoBlock(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/blocks", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req BlockIPRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.AddBlockIP(r.Context(), req)
		Reply(w, http.StatusCreated, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/blocks/remove", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req UnblockIPRequest
		if !decodeStrict(w, r, &req) {
			return
		}
		snap, err := manager.RemoveBlockIP(r.Context(), req.CIDR)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/firewall/auth-failure", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req struct {
			IP string `json:"ip"`
		}
		if !decodeStrict(w, r, &req) {
			return
		}
		blocked := manager.RecordAuthFailure(r.Context(), req.IP)
		Reply(w, http.StatusOK, map[string]bool{"blocked": blocked}, nil)
	})
	return mux
}
