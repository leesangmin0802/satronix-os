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

// throttledReader paces reads at speedKBps (decimal KB/s = speedKBps * 1000 bytes/sec).
type throttledReader struct {
	ctx       context.Context
	reader    io.Reader
	bytesPerS int64
	started   time.Time
	totalRead int64
}

func newThrottledReader(ctx context.Context, r io.Reader, speedKBps int) io.Reader {
	if speedKBps <= 0 {
		return r
	}
	return &throttledReader{
		ctx:       ctx,
		reader:    r,
		bytesPerS: int64(speedKBps) * 1000,
		started:   time.Now(),
	}
}

func (r *throttledReader) Read(p []byte) (int, error) {
	maxChunk := int(r.bytesPerS / 10)
	if maxChunk < 4096 {
		maxChunk = 4096
	}
	if len(p) > maxChunk {
		p = p[:maxChunk]
	}
	n, err := r.reader.Read(p)
	if n > 0 {
		r.totalRead += int64(n)
		expected := time.Duration(float64(r.totalRead) / float64(r.bytesPerS) * float64(time.Second))
		if wait := expected - time.Since(r.started); wait > 2*time.Millisecond {
			timer := time.NewTimer(wait)
			select {
			case <-r.ctx.Done():
				timer.Stop()
				return n, r.ctx.Err()
			case <-timer.C:
			}
		}
	}
	return n, err
}
