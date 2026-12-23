package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/firewalladmin"
)

type fakeFirewall struct {
	fakeVolumes
	policyCalls int
	confirms    int
	rollbacks   int
	syncs       int
	adds        int
	toggles     int
	deletes     int
}

func (f *fakeFirewall) Firewall(context.Context) (firewalladmin.Snapshot, error) {
	return firewalladmin.Snapshot{Available: true, PackageInstalled: true, AllowSSH: true}, nil
}
func (f *fakeFirewall) ApplyFirewallPolicy(context.Context, firewalladmin.PolicyRequest) (firewalladmin.Snapshot, error) {
	f.policyCalls++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) ConfirmFirewall(context.Context) (firewalladmin.Snapshot, error) {
	f.confirms++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) RollbackFirewall(context.Context) (firewalladmin.Snapshot, error) {
	f.rollbacks++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) SyncFirewall(context.Context) (firewalladmin.Snapshot, error) {
	f.syncs++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) AddFirewallRule(context.Context, firewalladmin.RuleRequest) (firewalladmin.Snapshot, error) {
	f.adds++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) ToggleFirewallRule(context.Context, firewalladmin.ToggleRuleRequest) (firewalladmin.Snapshot, error) {
	f.toggles++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) DeleteFirewallRule(context.Context, string) (firewalladmin.Snapshot, error) {
	f.deletes++
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) MoveFirewallRule(context.Context, firewalladmin.MoveRuleRequest) (firewalladmin.Snapshot, error) {
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) SetFirewallAutoBlock(context.Context, firewalladmin.AutoBlockPolicy) (firewalladmin.Snapshot, error) {
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) AddFirewallBlockIP(context.Context, firewalladmin.BlockIPRequest) (firewalladmin.Snapshot, error) {
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) RemoveFirewallBlockIP(context.Context, firewalladmin.UnblockIPRequest) (firewalladmin.Snapshot, error) {
	return firewalladmin.Snapshot{Available: true}, nil
}
func (f *fakeFirewall) RecordFirewallAuthFailure(context.Context, string) error {
	return nil
}

func TestFirewallAPIAccessAndValidation(t *testing.T) {
	service := &fakeFirewall{}
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)

	assertCode(t, request(handler, http.MethodGet, "/api/security/firewall", "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/security/firewall", "", initial), 403)
	ready := rotate(t, handler, initial)

	assertCode(t, request(handler, http.MethodGet, "/api/security/firewall", "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/policy", `{"enabled":true,"allowSsh":true,"webUiSourceCidr":"invalid"}`, ready), 400)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/policy", `{"enabled":true,"allowSsh":true}`, ready), 202)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/confirm", `{}`, ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/rollback", `{}`, ready), 202)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/sync", `{}`, ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/rules", `{"protocol":"icmp","port":"80","enabled":true}`, ready), 400)
	assertCode(t, request(handler, http.MethodPost, "/api/security/firewall/rules", `{"protocol":"tcp","port":"8096","sourceCidr":"192.168.64.0/24","comment":"Media","enabled":true}`, ready), 201)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Satronix-Request", "1")
		req.AddCookie(ready)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	assertCode(t, doReq(http.MethodPut, "/api/security/firewall/rules/toggle", `{"id":"11111111-1111-1111-1111-111111111111","enabled":false}`), 200)
	assertCode(t, doReq(http.MethodDelete, "/api/security/firewall/rules/11111111-1111-1111-1111-111111111111", `{}`), 200)

	if service.policyCalls != 1 || service.confirms != 1 || service.rollbacks != 1 || service.syncs != 1 || service.adds != 1 || service.toggles != 1 || service.deletes != 1 {
		t.Fatalf("unexpected firewall service counts: %+v", service)
	}
}
