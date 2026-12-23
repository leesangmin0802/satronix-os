package main

import (
	"context"
	"mime"
	"net/http"
	"strings"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fileService interface {
	ForwardFile(http.ResponseWriter, *http.Request, string)
}

func registerFiles(mux *http.ServeMux, authentication *auth.Service, service fileService) {
	for _, route := range []string{"GET /files", "PUT /files/settings", "GET /files/list", "POST /files/actions", "PUT /files/upload", "GET /files/download", "GET /files/preview"} {
		method, path, _ := strings.Cut(route, " ")
		mux.HandleFunc(method+" /api"+path, func(w http.ResponseWriter, r *http.Request) {
			if service == nil {
				filemanager.Reply(w, nil, storage.Failed("file_unavailable"))
				return
			}
			if method == http.MethodPut || method == http.MethodPost {
				if r.Header.Get("X-Satronix-Request") != "1" {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
				contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				expected := "application/json"
				if path == "/files/upload" {
					expected = "application/octet-stream"
				}
				if err != nil || contentType != expected {
					filemanager.Reply(w, nil, storage.Failed("invalid_request"))
					return
				}
				if path != "/files/upload" && r.ContentLength > 16384 {
					filemanager.Reply(w, nil, storage.Failed("invalid_request"))
					return
				}
			}
			session := authentication.SessionForRequest(r)
			r.Header.Set("X-Satronix-File-User", session.Username)
			r.Header.Set("X-Satronix-File-Revision", session.Revision)
			service.ForwardFile(w, r, path)
		})
	}
}

type sftpService interface {
	SFTP(context.Context) (filemanager.SFTPStatus, error)
	SetSFTP(context.Context, *bool, *int) (filemanager.SFTPStatus, error)
}

func registerSFTP(mux *http.ServeMux, service sftpService) {
	mux.HandleFunc("GET /api/sftp", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			filemanager.Reply(w, nil, storage.Failed("sftp_unavailable"))
			return
		}
		result, err := service.SFTP(r.Context())
		filemanager.Reply(w, result, err)
	})
	mux.HandleFunc("PUT /api/sftp/settings", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled *bool `json:"enabled"`
			Port    *int  `json:"port"`
		}
		if service == nil {
			filemanager.Reply(w, nil, storage.Failed("sftp_unavailable"))
			return
		}
		if !auth.ReadJSONRequest(w, r, &body) {
			return
		}
		if body.Enabled == nil && body.Port == nil {
			filemanager.Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		result, err := service.SetSFTP(r.Context(), body.Enabled, body.Port)
		filemanager.Reply(w, result, err)
	})
}
