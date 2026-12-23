package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/packageadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakePackageFiles struct {
	fakeFiles
}

func (f *fakePackageFiles) PackageJob(context.Context, string) (packageadmin.Job, error) {
	return packageadmin.Job{}, nil
}

func TestPackageJobDeleteAuthorizationAndRouting(t *testing.T) {
	service := &fakePackageFiles{}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return storage.Inventory{}, nil }, "", authenticationForTest(t), service)
	initial := login(t, handler, "admin")

	assertCode(t, request(handler, http.MethodDelete, "/api/package-admin/jobs", "", nil), 401)
	assertCode(t, request(handler, http.MethodDelete, "/api/package-admin/jobs", "", initial), 403)

	ready := rotate(t, handler, initial)
	req := httptest.NewRequest(http.MethodDelete, "/api/package-admin/jobs", nil)
	req.AddCookie(ready)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	assertCode(t, w, 403)

	req = httptest.NewRequest(http.MethodDelete, "/api/package-admin/jobs", nil)
	req.AddCookie(ready)
	req.Header.Set("X-Satronix-Request", "1")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	assertCode(t, w, 200)
	if service.calls != 1 || service.path != "/package-admin/jobs" {
		t.Fatalf("unexpected forward call: calls=%d path=%q", service.calls, service.path)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/package-admin/jobs/invalid_id!", nil)
	req.AddCookie(ready)
	req.Header.Set("X-Satronix-Request", "1")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	assertCode(t, w, 404)

	jobID := "123e4567-e89b-12d3-a456-426614174000"
	req = httptest.NewRequest(http.MethodDelete, "/api/package-admin/jobs/"+jobID, nil)
	req.AddCookie(ready)
	req.Header.Set("X-Satronix-Request", "1")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	assertCode(t, w, 200)
	if service.calls != 2 || service.path != "/package-admin/jobs/"+jobID {
		t.Fatalf("unexpected forward call: calls=%d path=%q", service.calls, service.path)
	}
}
