package tlsadmin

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
		case "invalid_request", "invalid_https_port", "https_port_reserved", "invalid_domain", "invalid_email", "invalid_ip_address", "tls_certificate_invalid", "tls_certificate_expired":
			status = http.StatusBadRequest
		case "tls_pending_confirmation", "tls_not_pending", "tls_applying", "tls_busy", "tls_config_changed", "tls_certificate_required", "tls_certificate_not_found", "tls_certificate_in_use", "tls_csr_not_found":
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

func decodeStrict(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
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
			Reply(w, 0, nil, storage.Failed("tls_unavailable"))
			return true
		}
		return false
	}
	mux.HandleFunc("GET /security/tls", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		Reply(w, http.StatusOK, manager.Snapshot(r.Context()), nil)
	})
	mux.HandleFunc("POST /security/tls/policy", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req PolicyRequest
		if !decodeStrict(w, r, &req, 4096) {
			return
		}
		snap, err := manager.ApplyPolicy(r.Context(), req)
		Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /security/tls/confirm", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.Confirm(r.Context())
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/tls/rollback", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.Rollback(r.Context())
		Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("POST /security/tls/self-signed", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req SelfSignedRequest
		if !decodeStrict(w, r, &req, 8192) {
			return
		}
		snap, err := manager.GenerateSelfSigned(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/tls/custom", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req CustomCertRequest
		if !decodeStrict(w, r, &req, 256*1024) {
			return
		}
		snap, err := manager.UploadCustomCertificate(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("PUT /security/tls/acme/config", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req ACMEConfigRequest
		if !decodeStrict(w, r, &req, 8192) {
			return
		}
		snap, err := manager.SetACMEConfig(r.Context(), req)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("POST /security/tls/acme/issue", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req ACMEIssueRequest
		if !decodeStrict(w, r, &req, 8192) {
			return
		}
		snap, err := manager.IssueACME(r.Context(), req)
		Reply(w, http.StatusAccepted, snap, err)
	})
	mux.HandleFunc("GET /security/tls/challenge/{token}", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		resp := manager.ChallengeResponse(r.PathValue("token"))
		if resp == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(resp))
	})
	mux.HandleFunc("POST /security/tls/certs/default", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req SetDefaultCertRequest
		if !decodeStrict(w, r, &req, 4096) {
			return
		}
		snap, err := manager.SetDefaultCertificate(r.Context(), req.ID)
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("DELETE /security/tls/certs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.DeleteCertificate(r.Context(), r.PathValue("id"))
		Reply(w, http.StatusOK, snap, err)
	})
	mux.HandleFunc("GET /security/tls/certs/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		res, err := manager.ExportCertificate(r.Context(), r.PathValue("id"))
		Reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("POST /security/tls/csr", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		var req CSRRequest
		if !decodeStrict(w, r, &req, 8192) {
			return
		}
		res, err := manager.CreateCSR(r.Context(), req)
		Reply(w, http.StatusCreated, res, err)
	})
	mux.HandleFunc("DELETE /security/tls/csr/{id}", func(w http.ResponseWriter, r *http.Request) {
		if unavailable(w) {
			return
		}
		snap, err := manager.DeleteCSR(r.Context(), r.PathValue("id"))
		Reply(w, http.StatusOK, snap, err)
	})
	return mux
}
