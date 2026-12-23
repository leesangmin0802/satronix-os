//go:build linux

package filemanager

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"unicode/utf8"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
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
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { Reply(w, nil, storage.Failed("file_unavailable")) })
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /files", func(w http.ResponseWriter, r *http.Request) { Reply(w, m.Snapshot(r.Context()), nil) })
	mux.HandleFunc("PUT /files/settings", func(w http.ResponseWriter, r *http.Request) {
		if identity(r.Context()).Username != "admin" {
			Reply(w, nil, storage.Failed("file_read_only"))
			return
		}
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if !decode(w, r, &body) {
			return
		}
		if body.Enabled == nil {
			Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		err := m.SetEnabled(*body.Enabled)
		if err != nil {
			Reply(w, nil, storage.Failed("file_unavailable"))
			return
		}
		Reply(w, m.Snapshot(r.Context()), nil)
	})
	mux.HandleFunc("GET /files/list", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset := 0
		if q.Get("offset") != "" {
			var err error
			offset, err = strconv.Atoi(q.Get("offset"))
			if err != nil {
				Reply(w, nil, storage.Failed("invalid_request"))
				return
			}
		}
		a, err := m.acquire(r.Context(), q.Get("share"))
		if err != nil {
			Reply(w, nil, err)
			return
		}
		defer a.close()
		result, err := a.list(q.Get("path"), offset)
		Reply(w, result, err)
	})
	mux.HandleFunc("POST /files/actions", func(w http.ResponseWriter, r *http.Request) {
		var action Action
		if !decode(w, r, &action) {
			return
		}
		if err := action.Validate(); err != nil {
			Reply(w, nil, err)
			return
		}
		a, err := m.acquire(r.Context(), action.ShareID)
		if err != nil {
			Reply(w, nil, err)
			return
		}
		defer a.close()
		err = m.performAction(a, action)
		Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("PUT /files/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength < 0 {
			Reply(w, nil, storage.Failed("invalid_request"))
			return
		}
		if !m.transfer(w) {
			return
		}
		defer m.endTransfer()
		q := r.URL.Query()
		a, err := m.acquire(r.Context(), q.Get("share"))
		if err != nil {
			Reply(w, nil, err)
			return
		}
		defer a.close()
		controller := TransferDeadlines(w)
		err = m.upload(a, q.Get("path"), StreamReader{Reader: r.Body, Controller: controller}, r.ContentLength)
		if a.Err() != nil {
			err = storage.Failed("file_disabled")
		}
		Reply(w, struct{}{}, err)
	})
	mux.HandleFunc("GET /files/download", func(w http.ResponseWriter, r *http.Request) { m.read(w, r, false) })
	mux.HandleFunc("GET /files/preview", func(w http.ResponseWriter, r *http.Request) { m.read(w, r, true) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := sharing.Identity{Username: r.Header.Get("X-Satronix-File-User"), Revision: r.Header.Get("X-Satronix-File-Revision")}
		if id.Username == "" {
			id.Username = "admin"
		}
		mux.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
	})
}
func (m *Manager) transfer(w http.ResponseWriter) bool {
	select {
	case m.transfers <- struct{}{}:
		return true
	default:
		Reply(w, nil, storage.Failed("file_busy"))
		return false
	}
}
func (m *Manager) endTransfer() { <-m.transfers }

type readableFile struct {
	*os.File
	reader *contextReader
}

func (f readableFile) Read(p []byte) (int, error) { return f.reader.Read(p) }
func contentHeaders(w http.ResponseWriter, name, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
}
func (m *Manager) read(w http.ResponseWriter, r *http.Request, preview bool) {
	if !m.transfer(w) {
		return
	}
	defer m.endTransfer()
	q := r.URL.Query()
	a, err := m.acquire(r.Context(), q.Get("share"))
	if err != nil {
		Reply(w, nil, err)
		return
	}
	defer a.close()
	file, err := a.readFile(q.Get("path"))
	if err != nil {
		Reply(w, nil, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		Reply(w, nil, fileError(err))
		return
	}
	reader := &contextReader{ctx: a.Context, reader: newThrottledReader(a.Context, file, a.speedKBps)}
	if a.check != nil {
		reader.authorize = func() bool { return a.check(false) }
	}
	controller := TransferDeadlines(w)
	name := path.Base(q.Get("path"))
	if !preview {
		contentHeaders(w, name, "application/octet-stream")
		http.ServeContent(StreamWriter{ResponseWriter: w, Controller: controller}, r, name, info.ModTime(), readableFile{File: file, reader: reader})
		return
	}
	if info.Size() > MaxPreviewBytes {
		Reply(w, nil, storage.Failed("file_preview_too_large"))
		return
	}
	data, err := io.ReadAll(io.LimitReader(reader, MaxPreviewBytes+1))
	if err != nil {
		Reply(w, nil, fileError(err))
		return
	}
	if len(data) > MaxPreviewBytes {
		Reply(w, nil, storage.Failed("file_preview_too_large"))
		return
	}
	contentType := http.DetectContentType(data)
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		if !utf8.Valid(data) || len(data) > 1<<20 {
			Reply(w, nil, storage.Failed("file_preview_unsupported"))
			return
		}
		for _, char := range string(data) {
			if char < 32 && char != '\r' && char != '\n' && char != '\t' {
				Reply(w, nil, storage.Failed("file_preview_unsupported"))
				return
			}
		}
		contentType = "text/plain; charset=utf-8"
	}
	if a.Err() != nil {
		Reply(w, nil, storage.Failed("file_disabled"))
		return
	}
	contentHeaders(w, name, contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = StreamWriter{ResponseWriter: w, Controller: controller}.Write(data)
}
