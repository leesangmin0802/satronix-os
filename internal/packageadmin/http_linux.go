//go:build linux

package packageadmin

import (
	"encoding/json"
	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"io"
	"net/http"
)

func Handler(m *Manager) http.Handler {
	if m == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { Reply(w, nil, storage.Failed("package_unavailable")) })
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /package-admin", func(w http.ResponseWriter, r *http.Request) {
		data, err := m.Snapshot(r.Context())
		Reply(w, data, err)
	})
	mux.HandleFunc("GET /package-admin/search", func(w http.ResponseWriter, r *http.Request) {
		data, err := Search(r.Context(), r.URL.Query().Get("q"))
		Reply(w, data, err)
	})
	mux.HandleFunc("GET /package-admin/versions", func(w http.ResponseWriter, r *http.Request) {
		data, err := Versions(r.Context(), r.URL.Query().Get("name"))
		Reply(w, data, err)
	})
	mux.HandleFunc("GET /package-admin/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		data, err := m.Job(r.PathValue("id"))
		Reply(w, data, err)
	})
	mux.HandleFunc("DELETE /package-admin/jobs", func(w http.ResponseWriter, r *http.Request) {
		data, err := m.ClearJobs()
		Reply(w, data, err)
	})
	mux.HandleFunc("DELETE /package-admin/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		data, err := m.DeleteJob(r.PathValue("id"))
		Reply(w, data, err)
	})
	mux.HandleFunc("POST /package-admin/actions", func(w http.ResponseWriter, r *http.Request) {
		var a Action
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&a) != nil || decoder.Decode(&extra) != io.EOF {
			Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		j, err := m.Submit(r.Context(), a)
		Reply(w, j, err)
	})
	mux.HandleFunc("PUT /package-admin/external", func(w http.ResponseWriter, r *http.Request) {
		controller := filemanager.TransferDeadlines(w)
		if r.ContentLength <= 0 || r.ContentLength > 1<<30 {
			Reply(w, nil, storage.Failed("package_invalid_deb"))
			return
		}
		j, err := m.External(r.Context(), filemanager.StreamReader{Reader: r.Body, Controller: controller})
		Reply(w, j, err)
	})
	return mux
}
