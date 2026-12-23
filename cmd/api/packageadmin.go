package main

import (
	"context"
	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/packageadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"mime"
	"net/http"
	"strings"
	"time"
)

type packageService interface {
	fileService
	PackageJob(context.Context, string) (packageadmin.Job, error)
}

func registerPackageAdmin(mux *http.ServeMux, authentication *auth.Service, service packageService) {
	for _, route := range []string{"GET /package-admin", "GET /package-admin/search", "GET /package-admin/versions", "POST /package-admin/actions", "PUT /package-admin/external"} {
		method, path, _ := strings.Cut(route, " ")
		mux.HandleFunc(method+" /api"+path, func(w http.ResponseWriter, r *http.Request) {
			if service == nil {
				packageadmin.Reply(w, nil, storage.Failed("package_unavailable"))
				return
			}
			if method != "GET" {
				if r.Header.Get("X-Satronix-Request") != "1" {
					http.Error(w, "Forbidden", 403)
					return
				}
				typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				expected := "application/json"
				if path == "/package-admin/external" {
					expected = "application/octet-stream"
				}
				if err != nil || typ != expected {
					packageadmin.Reply(w, nil, storage.Failed("invalid_request"))
					return
				}
			}
			service.ForwardFile(w, r, path)
		})
	}
	mux.HandleFunc("GET /api/package-admin/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			packageadmin.Reply(w, nil, storage.Failed("package_unavailable"))
			return
		}
		j, err := service.PackageJob(r.Context(), r.PathValue("id"))
		packageadmin.Reply(w, j, err)
	})
	mux.HandleFunc("DELETE /api/package-admin/jobs", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			packageadmin.Reply(w, nil, storage.Failed("package_unavailable"))
			return
		}
		if r.Header.Get("X-Satronix-Request") != "1" {
			http.Error(w, "Forbidden", 403)
			return
		}
		service.ForwardFile(w, r, "/package-admin/jobs")
	})
	mux.HandleFunc("DELETE /api/package-admin/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			packageadmin.Reply(w, nil, storage.Failed("package_unavailable"))
			return
		}
		if r.Header.Get("X-Satronix-Request") != "1" {
			http.Error(w, "Forbidden", 403)
			return
		}
		id := r.PathValue("id")
		if !storage.ValidJobID(id) {
			packageadmin.Reply(w, nil, storage.Failed("package_not_found"))
			return
		}
		service.ForwardFile(w, r, "/package-admin/jobs/"+id)
	})
	mux.HandleFunc("GET /api/package-admin/jobs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			packageadmin.Reply(w, nil, storage.Failed("package_unavailable"))
			return
		}
		id := r.PathValue("id")
		if _, err := service.PackageJob(r.Context(), id); err != nil {
			packageadmin.Reply(w, nil, err)
			return
		}
		streamJobEvents(w, r, authentication,
			func(ctx context.Context) (packageadmin.Job, error) { return service.PackageJob(ctx, id) },
			func(job packageadmin.Job) time.Time { return job.UpdatedAt },
			func(job packageadmin.Job) bool { return job.Terminal() },
			"finished",
		)
	})
}
