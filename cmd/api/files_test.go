package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeFiles struct {
	fakeVolumes
	calls int
	path  string
}

func (f *fakeFiles) ForwardFile(w http.ResponseWriter, r *http.Request, path string) {
	f.calls++
	f.path = path
	w.WriteHeader(200)
}
func TestFileAPIAuthorization(t *testing.T) {
	service := &fakeFiles{}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return storage.Inventory{}, nil }, "", authenticationForTest(t), service)
	initial := login(t, handler, "admin")
	paths := []string{"/api/files", "/api/files/list", "/api/files/download", "/api/files/preview"}
	for _, path := range paths {
		assertCode(t, request(handler, http.MethodGet, path, "", nil), 401)
		assertCode(t, request(handler, http.MethodGet, path, "", initial), 403)
	}
	assertCode(t, request(handler, http.MethodPost, "/api/files/actions", `{}`, initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodGet, "/api/files", "", ready), 200)
	if service.calls != 1 || service.path != "/files" {
		t.Fatal(service.calls, service.path)
	}
	for _, path := range []string{"/api/files/upload", "/api/files/settings"} {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader("body"))
		req.AddCookie(ready)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		assertCode(t, w, 403)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/files/upload?share=x&path=a", strings.NewReader("body"))
	req.AddCookie(ready)
	req.Header.Set("X-Satronix-Request", "1")
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	assertCode(t, w, 200)
	if service.calls != 2 || service.path != "/files/upload" {
		t.Fatal(service.calls, service.path)
	}
}
