package main

import (
	"context"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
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
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := conn.CloseRead(r.Context())
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		var updated time.Time
		for {
			state := authentication.SessionForRequest(r)
			if !state.Authenticated || state.FileUser || state.MustChangePassword {
				return
			}
			j, err := service.PackageJob(ctx, id)
			if err != nil {
				return
			}
			if !j.UpdatedAt.Equal(updated) {
				write, cancel := context.WithTimeout(ctx, 5*time.Second)
				err = wsjson.Write(write, conn, j)
				cancel()
				if err != nil {
					return
				}
				updated = j.UpdatedAt
			}
			if j.Terminal() {
				_ = conn.Close(websocket.StatusNormalClosure, "finished")
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}
