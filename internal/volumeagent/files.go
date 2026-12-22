package volumeagent

import (
	"io"
	"net/http"
	"net/url"

	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

// ForwardFile is used only by the fixed authenticated file-manager routes.
// Request cookies, authentication headers, and arbitrary upstream paths are
// never forwarded to the privileged socket.
func (c *Client) ForwardFile(w http.ResponseWriter, r *http.Request, path string) {
	stream := path == "/files/upload" || path == "/files/download" || path == "/files/preview" || path == "/package-admin/external"
	var reader io.Reader
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		reader = r.Body
	}
	if stream {
		controller := filemanager.TransferDeadlines(w)
		if path == "/files/upload" || path == "/package-admin/external" {
			if r.ContentLength < 0 {
				filemanager.Reply(w, nil, storage.Failed("invalid_request"))
				return
			}
			if r.ContentLength > 0 {
				reader = filemanager.StreamReader{Reader: r.Body, Controller: controller}
			} else {
				reader = nil
			}
		}
		w = filemanager.StreamWriter{ResponseWriter: w, Controller: controller}
	}
	upstream := url.URL{Scheme: "http", Host: "satronix-agent", Path: path, RawQuery: r.URL.RawQuery}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, upstream.String(), reader)
	if err != nil {
		filemanager.Reply(w, nil, storage.Failed("invalid_request"))
		return
	}
	if reader != nil {
		request.ContentLength = r.ContentLength
	}
	for _, name := range []string{"Content-Type", "Range", "If-Range", "X-Satronix-File-User", "X-Satronix-File-Revision"} {
		if value := r.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	client := &http.Client{Transport: c.http.Transport, Timeout: c.http.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if stream {
		client.Timeout = 0
	}
	response, err := client.Do(request)
	if err != nil {
		filemanager.Reply(w, nil, storage.Failed("agent_unavailable"))
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		filemanager.Reply(w, nil, storage.Failed("agent_unavailable"))
		return
	}
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Disposition", "Content-Range", "Accept-Ranges", "Last-Modified", "Cache-Control", "X-Content-Type-Options", "Content-Security-Policy"} {
		if value := response.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}
