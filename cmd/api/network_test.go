package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/networkadmin"
)

type fakeNetwork struct {
	fakeVolumes
	applied  int
	confirms int
	rollback int
	mdns     int
}

func (f *fakeNetwork) Network(context.Context) (networkadmin.Snapshot, error) {
	return networkadmin.Snapshot{Available: true, Hostname: "satronix-test"}, nil
}
func (f *fakeNetwork) ApplyNetworkInterface(context.Context, networkadmin.ApplyInterfaceRequest) (networkadmin.Snapshot, error) {
	f.applied++
	return networkadmin.Snapshot{Available: true}, nil
}
func (f *fakeNetwork) ConfirmNetwork(context.Context) (networkadmin.Snapshot, error) {
	f.confirms++
	return networkadmin.Snapshot{Available: true}, nil
}
func (f *fakeNetwork) RollbackNetwork(context.Context) (networkadmin.Snapshot, error) {
	f.rollback++
	return networkadmin.Snapshot{Available: true}, nil
}
func (f *fakeNetwork) SetNetworkMDNS(context.Context, networkadmin.MDNSRequest) (networkadmin.Snapshot, error) {
	f.mdns++
	return networkadmin.Snapshot{Available: true}, nil
}
func (f *fakeNetwork) AddNetworkTrafficRule(context.Context, networkadmin.TrafficRuleRequest) (networkadmin.Snapshot, error) {
	return networkadmin.Snapshot{Available: true}, nil
}
func (f *fakeNetwork) ToggleNetworkTrafficRule(context.Context, networkadmin.ToggleTrafficRuleRequest) (networkadmin.Snapshot, error) {
	return networkadmin.Snapshot{Available: true}, nil
}
func (f *fakeNetwork) DeleteNetworkTrafficRule(context.Context, string) (networkadmin.Snapshot, error) {
	return networkadmin.Snapshot{Available: true}, nil
}

func TestNetworkAPIAccessAndValidation(t *testing.T) {
	service := &fakeNetwork{}
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)

	assertCode(t, request(handler, http.MethodGet, "/api/network", "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/network", "", initial), 403)
	ready := rotate(t, handler, initial)

	assertCode(t, request(handler, http.MethodGet, "/api/network", "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/network/interface", `{"interface":"docker0","mode":"dhcp"}`, ready), 400)
	assertCode(t, request(handler, http.MethodPost, "/api/network/interface", `{"interface":"enp0s1","mode":"static","address":"192.168.64.50","prefix":24,"gateway":"192.168.64.1","dns":["192.168.64.1"]}`, ready), 202)
	assertCode(t, request(handler, http.MethodPost, "/api/network/confirm", `{}`, ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/network/rollback", `{}`, ready), 202)
	put := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/network/mdns", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Satronix-Request", "1")
		req.AddCookie(ready)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	assertCode(t, put(`{"enabled":true,"hostname":"bad host"}`), 400)
	assertCode(t, put(`{"enabled":true,"hostname":"satronix"}`), 200)

	if service.applied != 1 || service.confirms != 1 || service.rollback != 1 || service.mdns != 1 {
		t.Fatalf("unexpected service counts: %+v", service)
	}
}
