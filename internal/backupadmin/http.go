package backupadmin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(value) != nil || decoder.Decode(&extra) != io.EOF {
		Reply(w, nil, storage.Failed("invalid_request"))
		return false
	}
	return true
}
func Handler(m *Manager) http.Handler {
	if m == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { Reply(w, nil, storage.Failed("backup_unavailable")) })
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /backup", func(w http.ResponseWriter, r *http.Request) {
		result, err := m.Status(r.Context())
		Reply(w, result, err)
	})
	mux.HandleFunc("PUT /backup/settings", func(w http.ResponseWriter, r *http.Request) {
		var value struct {
			Enabled *bool `json:"enabled"`
		}
		if !decode(w, r, &value) {
			return
		}
		if value.Enabled == nil {
			Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		err := m.SetEnabled(*value.Enabled)
		Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST /backup/plans", func(w http.ResponseWriter, r *http.Request) {
		var plan Plan
		if !decode(w, r, &plan) {
			return
		}
		result, err := m.SetPlan(r.Context(), plan)
		Reply(w, result, err)
	})
	mux.HandleFunc("DELETE /backup/plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		err := m.DeletePlan(r.PathValue("id"))
		Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST /backup/actions", func(w http.ResponseWriter, r *http.Request) {
		var a Action
		if !decode(w, r, &a) {
			return
		}
		job, err := m.Submit(r.Context(), a)
		Reply(w, job, err)
	})
	mux.HandleFunc("GET /backup/jobs/{id}", func(w http.ResponseWriter, r *http.Request) { job, err := m.Job(r.PathValue("id")); Reply(w, job, err) })
	mux.HandleFunc("DELETE /backup/repositories/{id}", func(w http.ResponseWriter, r *http.Request) {
		var value struct {
			Confirmation string `json:"confirmation"`
		}
		if !decode(w, r, &value) {
			return
		}
		err := m.Disconnect(r.PathValue("id"), value.Confirmation)
		Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("GET /backup/repositories/{id}/key", func(w http.ResponseWriter, r *http.Request) {
		key, err := m.Key(r.PathValue("id"))
		Reply(w, struct {
			Key string `json:"key"`
		}{key}, err)
	})
	return mux
}
