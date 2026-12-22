package filemanager

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func Reply(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(StatusFor(err))
		value = storage.OperationError{Code: storage.ErrorCode(err)}
	}
	_ = json.NewEncoder(w).Encode(value)
}

// TransferDeadlines replaces the normal short JSON API deadlines for a file
// stream. Each body read/write has an idle deadline, including across the
// Unix socket proxy. No entire file is buffered by the API.
func TransferDeadlines(w http.ResponseWriter) *http.ResponseController {
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Time{})
	_ = controller.SetWriteDeadline(time.Time{})
	return controller
}

type StreamReader struct {
	io.Reader
	Controller *http.ResponseController
}

func (r StreamReader) Read(p []byte) (int, error) {
	_ = r.Controller.SetReadDeadline(time.Now().Add(60 * time.Second))
	return r.Reader.Read(p)
}

type StreamWriter struct {
	http.ResponseWriter
	Controller *http.ResponseController
}

func (w StreamWriter) Write(p []byte) (int, error) {
	_ = w.Controller.SetWriteDeadline(time.Now().Add(60 * time.Second))
	return w.ResponseWriter.Write(p)
}

type contextReader struct {
	ctx       context.Context
	reader    io.Reader
	authorize func() bool
	lastCheck time.Time
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.authorize != nil && time.Since(r.lastCheck) >= time.Second {
		if !r.authorize() {
			return 0, storage.Failed("file_read_only")
		}
		r.lastCheck = time.Now()
	}
	return r.reader.Read(p)
}
