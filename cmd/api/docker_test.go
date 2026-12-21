package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/dockeradmin"
)

type fakeDocker struct {
	fakeVolumes
	calls int
}

func (f *fakeDocker) Docker(context.Context) (dockeradmin.Snapshot, error) {
	return dockeradmin.Snapshot{Available: true}, nil
}
func (f *fakeDocker) DockerAction(context.Context, dockeradmin.Action) (dockeradmin.Job, error) {
	f.calls++
	return dockeradmin.Job{State: "queued"}, nil
}
func (f *fakeDocker) DockerJob(context.Context, string) (dockeradmin.Job, error) {
	return dockeradmin.Job{}, nil
}
func (f *fakeDocker) DockerLogs(context.Context, string) (dockeradmin.Logs, error) {
	return dockeradmin.Logs{}, nil
}
func TestDockerAuthentication(t *testing.T) {
	service := &fakeDocker{}
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)
	path := "/api/docker/actions"
	body := `{"action":"deploy","name":"demo","yaml":"services: {x: {image: busybox}}"}`
	assertCode(t, request(handler, http.MethodGet, "/api/docker", "", nil), 401)
	assertCode(t, request(handler, http.MethodPost, path, body, nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodPost, path, body, initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodPost, path, `{"action":"start","extra":true}`, ready), 400)
	if service.calls != 0 {
		t.Fatal("rejected request reached agent")
	}
	assertCode(t, request(handler, http.MethodPost, path, body, ready), 202)
	if service.calls != 1 {
		t.Fatal("valid request not forwarded")
	}
}
