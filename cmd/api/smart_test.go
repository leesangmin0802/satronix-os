package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/smartadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeSmart struct {
	fakeVolumes
	actions int
}

func (f *fakeSmart) Smart(context.Context) (smartadmin.Snapshot, error) {
	return smartadmin.Snapshot{Available: true}, nil
}
func (f *fakeSmart) SmartAction(_ context.Context, req smartadmin.Request) (smartadmin.Job, error) {
	f.actions++
	return smartadmin.Job{Request: req, State: "queued"}, nil
}

func TestSmartAPIAccessAndDiskIdentity(t *testing.T) {
	size := uint64(1000000000)
	drive := storage.Drive{Device: "/dev/vda", MajorMinor: "254:0", DiskSequence: "1", SizeBytes: &size, Role: storage.System}
	inventory := storage.Inventory{SystemIdentified: true, Drives: []storage.Drive{drive}}
	service := &fakeSmart{}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return inventory, nil }, "", authenticationForTest(t), service)
	path := "/api/storage/smart"
	body := func(d storage.DiskIdentity, confirm string) string {
		data, _ := json.Marshal(smartadmin.Request{Disk: d, Action: "short", Confirmation: confirm})
		return string(data)
	}
	assertCode(t, request(handler, http.MethodGet, path, "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, path, "", initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodGet, path, "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, path+"/actions", body(drive.Identity(), "wrong"), ready), 400)
	stale := drive.Identity()
	stale.DiskSequence = "2"
	assertCode(t, request(handler, http.MethodPost, path+"/actions", body(stale, drive.Device), ready), 409)
	assertCode(t, request(handler, http.MethodPost, path+"/actions", body(drive.Identity(), drive.Device), ready), 202)
	if service.actions != 1 {
		t.Fatal("unexpected agent actions", service.actions)
	}
}
