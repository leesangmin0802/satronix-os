package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
)

type fakeSystem struct {
	fakeVolumes
	sshCalls     int
	timeCalls    int
	logsCalls    int
	unmountCalls int
}

func (f *fakeSystem) SystemOverview(context.Context) (systemadmin.Overview, error) {
	return systemadmin.Overview{
		Services: systemadmin.ServiceStates{WebFiles: true, Docker: true},
		Clients:  []systemadmin.ConnectedClient{{IP: "192.168.64.9", Protocol: "ssh"}},
	}, nil
}
func (f *fakeSystem) SystemSSH(context.Context) (systemadmin.SSHStatus, error) {
	return systemadmin.SSHStatus{Available: true, Installed: true, Enabled: true, Active: true, Port: 22}, nil
}
func (f *fakeSystem) ApplySystemSSH(context.Context, systemadmin.SSHRequest) (systemadmin.SSHStatus, error) {
	f.sshCalls++
	return systemadmin.SSHStatus{Available: true, Installed: true, Enabled: true, Active: true, Port: 2220}, nil
}
func (f *fakeSystem) SystemTime(context.Context) (systemadmin.TimeStatus, error) {
	return systemadmin.TimeStatus{Available: true, Timezone: "Asia/Seoul", NTPEnabled: true}, nil
}
func (f *fakeSystem) ApplySystemTime(context.Context, systemadmin.TimeRequest) (systemadmin.TimeStatus, error) {
	f.timeCalls++
	return systemadmin.TimeStatus{Available: true, Timezone: "UTC", NTPEnabled: true}, nil
}
func (f *fakeSystem) ExternalDevices(context.Context) (systemadmin.ExternalDevicesSnapshot, error) {
	return systemadmin.ExternalDevicesSnapshot{Available: true, Devices: []systemadmin.ExternalDevice{}}, nil
}
func (f *fakeSystem) UnmountExternalDevice(_ context.Context, req systemadmin.UnmountDeviceRequest) (systemadmin.ExternalDevicesSnapshot, error) {
	f.unmountCalls++
	return systemadmin.ExternalDevicesSnapshot{Available: true, Devices: []systemadmin.ExternalDevice{{Device: req.Device, InUse: false}}}, nil
}
func (f *fakeSystem) SystemLogs(_ context.Context, q systemadmin.LogQuery) (systemadmin.LogsSnapshot, error) {
	f.logsCalls++
	return systemadmin.LogsSnapshot{
		Available: true,
		Source:    q.Source,
		Level:     q.Level,
		Limit:     q.Limit,
		Sources:   systemadmin.AllowedLogSources(),
		Entries:   []systemadmin.LogEntry{{Timestamp: "2026-12-22T15:00:00Z", Unit: "satronix-api.service", Level: "info", Priority: 6, Message: "started"}},
	}, nil
}

func TestSystemAPIAccessAndValidation(t *testing.T) {
	service := &fakeSystem{}
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)

	assertCode(t, request(handler, http.MethodGet, "/api/system/overview", "", nil), 401)
	assertCode(t, request(handler, http.MethodGet, "/api/system/processes?sort=memory&limit=10", "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/system/ssh", "", initial), 403)
	assertCode(t, request(handler, http.MethodGet, "/api/system/processes?sort=memory&limit=10", "", initial), 403)
	ready := rotate(t, handler, initial)

	ov := request(handler, http.MethodGet, "/api/system/overview", "", ready)
	assertCode(t, ov, 200)
	if !strings.Contains(ov.Body.String(), `"protocol":"web"`) || !strings.Contains(ov.Body.String(), `"192.168.64.9"`) {
		t.Fatalf("expected merged web and ssh clients in overview, got %s", ov.Body.String())
	}

	procRec := request(handler, http.MethodGet, "/api/system/processes?sort=memory&limit=10", "", ready)
	assertCode(t, procRec, 200)
	if !strings.Contains(procRec.Body.String(), `"processes"`) {
		t.Fatalf("expected processes payload, got %s", procRec.Body.String())
	}

	assertCode(t, request(handler, http.MethodGet, "/api/system/ssh", "", ready), 200)
	assertCode(t, request(handler, http.MethodGet, "/api/system/time", "", ready), 200)
	assertCode(t, request(handler, http.MethodGet, "/api/system/external-devices", "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/system/external-devices/unmount", `{"device":"/dev/sdc"}`, nil), 401)
	assertCode(t, request(handler, http.MethodPost, "/api/system/external-devices/unmount", `{"device":"../bad"}`, ready), 400)
	unmountRec := request(handler, http.MethodPost, "/api/system/external-devices/unmount", `{"device":"/dev/sdc"}`, ready)
	assertCode(t, unmountRec, 200)
	if service.unmountCalls != 1 || !strings.Contains(unmountRec.Body.String(), `"/dev/sdc"`) {
		t.Fatalf("unexpected unmount response: %d %s", unmountRec.Code, unmountRec.Body.String())
	}
	assertCode(t, request(handler, http.MethodGet, "/api/system/logs?source=invalid", "", ready), 400)
	logsRec := request(handler, http.MethodGet, "/api/system/logs?source=satronix-api&level=info&limit=50", "", ready)
	assertCode(t, logsRec, 200)
	if !strings.Contains(logsRec.Body.String(), `"satronix-api.service"`) || service.logsCalls != 1 {
		t.Fatalf("unexpected logs API response: code=%d body=%s calls=%d", logsRec.Code, logsRec.Body.String(), service.logsCalls)
	}

	doPut := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Satronix-Request", "1")
		req.AddCookie(ready)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	assertCode(t, doPut("/api/system/ssh", `{"enabled":true,"port":8080}`), 400)
	assertCode(t, doPut("/api/system/ssh", `{"enabled":true,"port":2220}`), 200)
	assertCode(t, doPut("/api/system/time", `{"timezone":"../bad","ntpEnabled":true,"ntpServers":[]}`), 400)
	assertCode(t, doPut("/api/system/time", `{"timezone":"UTC","ntpEnabled":true,"ntpServers":["pool.ntp.org"]}`), 200)

	if service.sshCalls != 1 || service.timeCalls != 1 {
		t.Fatalf("unexpected service calls: %+v", service)
	}
}
