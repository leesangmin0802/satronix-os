package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/securityadmin"
)

type fakeSecurityUpdatesService struct {
	fakeVolumes
	audit          securityadmin.AuditSnapshot
	updates        securityadmin.UpdatesSnapshot
	lastTarget     securityadmin.AuditTarget
	rebooted       bool
	updatesChecked bool
	updatesApplied bool
}

func (f *fakeSecurityUpdatesService) SecurityAudit(context.Context) (securityadmin.AuditSnapshot, error) {
	return f.audit, nil
}
func (f *fakeSecurityUpdatesService) RunSecurityAudit(_ context.Context, target securityadmin.AuditTarget) (securityadmin.AuditSnapshot, error) {
	f.lastTarget = target
	f.audit.Running = true
	f.audit.RunningTarget = string(target)
	return f.audit, nil
}
func (f *fakeSecurityUpdatesService) SystemUpdates(context.Context) (securityadmin.UpdatesSnapshot, error) {
	return f.updates, nil
}
func (f *fakeSecurityUpdatesService) ApplySystemUpdatesPolicy(_ context.Context, p securityadmin.UpdatesPolicy) (securityadmin.UpdatesSnapshot, error) {
	f.updates.Policy = p
	return f.updates, nil
}
func (f *fakeSecurityUpdatesService) CheckSystemUpdates(context.Context) (securityadmin.UpdatesSnapshot, error) {
	f.updatesChecked = true
	f.updates.Busy = true
	return f.updates, nil
}
func (f *fakeSecurityUpdatesService) ApplySystemSecurityUpdates(context.Context) (securityadmin.UpdatesSnapshot, error) {
	f.updatesApplied = true
	f.updates.Busy = true
	return f.updates, nil
}
func (f *fakeSecurityUpdatesService) RebootSystem(context.Context) error {
	f.rebooted = true
	return nil
}

func TestSecurityAuditAndUpdatesAPIAccess(t *testing.T) {
	service := &fakeSecurityUpdatesService{
		audit: securityadmin.AuditSnapshot{Available: true, LynisInstalled: true, DebsecanInstalled: true},
		updates: securityadmin.UpdatesSnapshot{
			Available:           true,
			OSName:              "Debian GNU/Linux 13 (trixie)",
			Codename:            "trixie",
			UnattendedInstalled: true,
			Policy:              securityadmin.UpdatesPolicy{RebootTime: "03:00"},
		},
	}
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)

	assertCode(t, request(handler, http.MethodGet, "/api/security/audit", "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/security/audit", "", initial), 403)
	assertCode(t, request(handler, http.MethodGet, "/api/system/updates", "", initial), 403)
	ready := rotate(t, handler, initial)

	assertCode(t, request(handler, http.MethodGet, "/api/security/audit", "", ready), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/security/audit/run", `{"target":"bad"}`, ready), 400)
	assertCode(t, request(handler, http.MethodPost, "/api/security/audit/run", `{"target":"lynis"}`, ready), 202)
	if service.lastTarget != securityadmin.TargetLynis {
		t.Fatalf("expected lynis target, got %q", service.lastTarget)
	}

	assertCode(t, request(handler, http.MethodGet, "/api/system/updates", "", ready), 200)
	putReq := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/api/system/updates/policy", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Satronix-Request", "1")
		r.AddCookie(ready)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	assertCode(t, putReq(`{"autoEnabled":true,"rebootTime":"99:00"}`), 400)
	assertCode(t, putReq(`{"autoEnabled":true,"cleanupUnused":true,"autoReboot":false,"rebootTime":"03:00"}`), 200)
	assertCode(t, request(handler, http.MethodPost, "/api/system/updates/check", `{}`, ready), 202)
	assertCode(t, request(handler, http.MethodPost, "/api/system/updates/apply", `{}`, ready), 202)
	assertCode(t, request(handler, http.MethodPost, "/api/system/reboot", `{}`, ready), 202)
	if !service.updatesChecked || !service.updatesApplied || !service.rebooted {
		t.Fatalf("expected check/apply/reboot calls, got checked=%v applied=%v rebooted=%v", service.updatesChecked, service.updatesApplied, service.rebooted)
	}
}
