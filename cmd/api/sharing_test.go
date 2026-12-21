package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
)

type fakeSharingService struct {
	fakeVolumes
	calls int
}

func (f *fakeSharingService) Sharing(context.Context) (sharing.Snapshot, error) {
	return sharing.Snapshot{State: sharing.EmptyState()}, nil
}
func (f *fakeSharingService) SharingAction(context.Context, sharing.Action) (sharing.Snapshot, error) {
	f.calls++
	return sharing.Snapshot{State: sharing.EmptyState()}, nil
}
func TestSharingAuthentication(t *testing.T) {
	service := &fakeSharingService{}
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)
	assertCode(t, request(handler, http.MethodGet, "/api/sharing", "", nil), 401)
	assertCode(t, request(handler, http.MethodPost, "/api/sharing/actions", `{"action":"service","enabled":true}`, nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/sharing", "", initial), 403)
	assertCode(t, request(handler, http.MethodPost, "/api/sharing/actions", `{"action":"service","enabled":true}`, initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodGet, "/api/sharing", "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/sharing/actions", `{"action":"service","extra":true}`, ready), 400)
	if service.calls != 0 {
		t.Fatal("unauthorized action reached service")
	}
	assertCode(t, request(handler, http.MethodPost, "/api/sharing/actions", `{"action":"service","enabled":true}`, ready), 200)
	if service.calls != 1 {
		t.Fatal("valid action did not reach service")
	}
}
