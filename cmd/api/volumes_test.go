package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeVolumes struct {
	calls int
	job   storage.Job
}

func (f *fakeVolumes) Submit(_ context.Context, req storage.CreateVolumeRequest) (storage.Job, error) {
	f.calls++
	f.job.Request = req
	return f.job, nil
}
func (f *fakeVolumes) Jobs(context.Context) ([]storage.Job, error)        { return []storage.Job{f.job}, nil }
func (f *fakeVolumes) Job(context.Context, string) (storage.Job, error)   { return f.job, nil }
func (f *fakeVolumes) Retry(context.Context, string) (storage.Job, error) { return f.job, nil }
func TestVolumeAPIAuthorizationAndProgress(t *testing.T) {
	size := uint64(20_000_000_000)
	data := storage.Drive{Device: "/dev/vdb", MajorMinor: "254:16", DiskSequence: "2", SizeBytes: &size, Role: storage.Data}
	system := storage.Drive{Device: "/dev/vda", MajorMinor: "254:0", DiskSequence: "1", SizeBytes: &size, Role: storage.System}
	inventory := storage.Inventory{SystemIdentified: true, Drives: []storage.Drive{system, data}}
	service := &fakeVolumes{job: storage.Job{ID: "b26757fe-4190-4fab-9167-ba79a66ebc6a", State: storage.Complete, UpdatedAt: time.Now()}}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return inventory, nil }, "", authenticationForTest(t), service)
	body := func(drive storage.Drive, confirmation string) string {
		value, _ := json.Marshal(storage.CreateVolumeRequest{Disk: drive.Identity(), Name: "Data", Confirmation: confirmation})
		return string(value)
	}
	path := "/api/storage/volumes"
	assertCode(t, request(handler, http.MethodPost, path, body(data, data.Device), nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodPost, path, body(data, data.Device), initial), 403)
	assertCode(t, request(handler, http.MethodGet, "/api/storage/jobs", "", initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodPost, path, body(system, system.Device), ready), 403)
	assertCode(t, request(handler, http.MethodPost, path, body(data, system.Device), ready), 400)
	if service.calls != 0 {
		t.Fatal("invalid request reached agent")
	}
	assertCode(t, request(handler, http.MethodPost, path, body(data, data.Device), ready), 202)
	if service.calls != 1 {
		t.Fatal("valid request did not reach agent")
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	url := strings.Replace(server.URL, "http://", "ws://", 1) + "/api/storage/jobs/" + service.job.ID + "/events"
	if conn, response, err := websocket.Dial(ctx, url, nil); err == nil || response == nil || response.StatusCode != 401 {
		if conn != nil {
			conn.CloseNow()
		}
		t.Fatal("unauthenticated websocket accepted")
	}
	headers := make(http.Header)
	headers.Set("Cookie", ready.Name+"="+ready.Value)
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var job storage.Job
	if err := wsjson.Read(ctx, conn, &job); err != nil || job.ID != service.job.ID || job.State != storage.Complete {
		t.Fatalf("job %v: %v", job, err)
	}
}

type fakeRaidService struct{ fakeVolumes }

func (f *fakeRaidService) RaidVolumes(context.Context) ([]storage.Job, error) {
	return []storage.Job{}, nil
}
func (f *fakeRaidService) SubmitRaid(_ context.Context, req storage.RaidRequest) (storage.Job, error) {
	f.calls++
	f.job.Raid = &req
	return f.job, nil
}
func (f *fakeRaidService) SubmitRepair(_ context.Context, req storage.RaidRepairRequest) (storage.Job, error) {
	f.calls++
	f.job.Repair = &req
	return f.job, nil
}

func TestRaidAPIProtectsSystemAndRequiresConfirmation(t *testing.T) {
	size := uint64(20_000_000_000)
	system := storage.Drive{Device: "/dev/vda", MajorMinor: "254:0", DiskSequence: "1", SizeBytes: &size, Role: storage.System}
	one := storage.Drive{Device: "/dev/vdb", MajorMinor: "254:16", DiskSequence: "2", SizeBytes: &size, Role: storage.Data}
	two := storage.Drive{Device: "/dev/vdc", MajorMinor: "254:32", DiskSequence: "3", SizeBytes: &size, Role: storage.Data}
	inventory := storage.Inventory{SystemIdentified: true, Drives: []storage.Drive{system, one, two}}
	service := &fakeRaidService{}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return inventory, nil }, "", authenticationForTest(t), service)
	body := func(a, b storage.Drive, confirm string) string {
		value, _ := json.Marshal(storage.RaidRequest{Name: "Data", Level: "raid1", Disks: []storage.DiskIdentity{a.Identity(), b.Identity()}, Confirmation: confirm})
		return string(value)
	}
	path := "/api/storage/raid"
	assertCode(t, request(handler, http.MethodPost, path, body(one, two, "Data"), nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodPost, path, body(one, two, "Data"), initial), 403)
	ready := rotate(t, handler, initial)
	assertCode(t, request(handler, http.MethodPost, path, body(system, one, "Data"), ready), 403)
	assertCode(t, request(handler, http.MethodPost, path, body(one, one, "Data"), ready), 400)
	assertCode(t, request(handler, http.MethodPost, path, body(one, two, "wrong"), ready), 400)
	if service.calls != 0 {
		t.Fatal("invalid request reached agent")
	}
	assertCode(t, request(handler, http.MethodPost, path, body(one, two, "Data"), ready), 202)
	if service.calls != 1 {
		t.Fatal("valid RAID request did not reach agent")
	}
}

type fakeDiskManageService struct {
	fakeVolumes
	wipes  int
	scrubs int
}

func (f *fakeDiskManageService) WipeDisk(context.Context, storage.WipeDiskRequest) error {
	f.wipes++
	return nil
}
func (f *fakeDiskManageService) ScrubVolume(_ context.Context, mount string, start bool) (storage.VolumeScrubResult, error) {
	f.scrubs++
	status := "finished"
	if start {
		status = "running"
	}
	return storage.VolumeScrubResult{MountPoint: mount, Status: status, Summary: "no errors found"}, nil
}

func TestDiskWipeAndVolumeScrubAPI(t *testing.T) {
	size := uint64(20_000_000_000)
	system := storage.Drive{Device: "/dev/vda", MajorMinor: "254:0", DiskSequence: "1", SizeBytes: &size, Role: storage.System}
	data := storage.Drive{Device: "/dev/vdb", MajorMinor: "254:16", DiskSequence: "2", SizeBytes: &size, Role: storage.Data}
	busy := storage.Drive{Device: "/dev/vdc", MajorMinor: "254:32", DiskSequence: "3", SizeBytes: &size, Role: storage.Data, InUse: true}
	inventory := storage.Inventory{SystemIdentified: true, Drives: []storage.Drive{system, data, busy}}
	service := &fakeDiskManageService{}
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) { return inventory, nil }, "", authenticationForTest(t), service)

	wipeBody := func(d storage.Drive, confirm string) string {
		value, _ := json.Marshal(storage.WipeDiskRequest{Disk: d.Identity(), Confirmation: confirm})
		return string(value)
	}
	assertCode(t, request(handler, http.MethodPost, "/api/storage/disks/wipe", wipeBody(data, "/dev/vdb"), nil), 401)
	assertCode(t, request(handler, http.MethodGet, "/api/storage/volumes/scrub?mount=/srv/satronix/volumes/0123456789abcdef0123456789abcdef", "", nil), 401)
	ready := rotate(t, handler, login(t, handler, "admin"))

	assertCode(t, request(handler, http.MethodPost, "/api/storage/disks/wipe", wipeBody(system, "/dev/vda"), ready), 403)
	assertCode(t, request(handler, http.MethodPost, "/api/storage/disks/wipe", wipeBody(busy, "/dev/vdc"), ready), 409)
	assertCode(t, request(handler, http.MethodPost, "/api/storage/disks/wipe", wipeBody(data, "wrong"), ready), 400)
	if service.wipes != 0 {
		t.Fatal("invalid wipe reached agent")
	}
	assertCode(t, request(handler, http.MethodPost, "/api/storage/disks/wipe", wipeBody(data, "/dev/vdb"), ready), 200)
	if service.wipes != 1 {
		t.Fatal("valid wipe did not reach agent")
	}

	assertCode(t, request(handler, http.MethodGet, "/api/storage/volumes/scrub?mount=/bad", "", ready), 400)
	mount := "/srv/satronix/volumes/0123456789abcdef0123456789abcdef"
	rec := request(handler, http.MethodGet, "/api/storage/volumes/scrub?mount="+mount, "", ready)
	assertCode(t, rec, 200)
	startRec := request(handler, http.MethodPost, "/api/storage/volumes/scrub", `{"mountPoint":"`+mount+`"}`, ready)
	assertCode(t, startRec, 200)
	if service.scrubs != 2 || !strings.Contains(startRec.Body.String(), `"status":"running"`) {
		t.Fatalf("unexpected scrub calls: %d body=%s", service.scrubs, startRec.Body.String())
	}
}
