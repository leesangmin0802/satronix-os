package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/configadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeConfigService struct {
	fakeVolumes
	bundle  configadmin.ConfigBundle
	resetOK bool
}

func (f *fakeConfigService) ConfigSummary(context.Context) (configadmin.ConfigSummary, error) {
	return configadmin.ConfigSummary{
		Available:         true,
		Hostname:          "satronix-test",
		Architecture:      "arm64",
		SensitiveExcluded: true,
		Sections:          configadmin.AllSections,
		Counts:            map[string]int{configadmin.SectionFirewall: 1},
	}, nil
}
func (f *fakeConfigService) ConfigExport(context.Context) (configadmin.ConfigBundle, error) {
	return f.bundle, nil
}
func (f *fakeConfigService) ConfigValidate(_ context.Context, req configadmin.ValidateRequest) (configadmin.ValidateResult, error) {
	return configadmin.ParseAndValidateBundle(req.RawJSON, "arm64"), nil
}
func (f *fakeConfigService) ConfigRestore(_ context.Context, req configadmin.RestoreRequest) (configadmin.RestoreResult, error) {
	return configadmin.RestoreResult{
		RestoredAt: time.Now().UTC(),
		Results:    []configadmin.RestoreSectionResult{{Section: configadmin.SectionFirewall, Status: "applied", Message: "ok"}},
	}, nil
}
func (f *fakeConfigService) SystemReset(_ context.Context, req configadmin.ResetRequest) (configadmin.ResetResult, error) {
	if req.Confirmation != "INITIALIZE" {
		return configadmin.ResetResult{}, storage.Failed("reset_confirmation_mismatch")
	}
	f.resetOK = true
	return configadmin.ResetResult{
		ResetAt:        time.Now().UTC(),
		ResetItems:     []string{"admin"},
		PreservedItems: []string{"volumes"},
	}, nil
}

func TestConfigExportRestoreAndSystemResetAPI(t *testing.T) {
	authentication := authenticationForTest(t)
	settings := configadmin.BundleSettings{
		System: configadmin.SystemBackup{SSHEnabled: true, SSHPort: 22, Timezone: "Asia/Seoul", NTPEnabled: true},
	}
	settings.Normalize()
	sum, _ := configadmin.ComputeChecksum(settings)
	service := &fakeConfigService{
		bundle: configadmin.ConfigBundle{
			Format:         configadmin.BundleFormat,
			Version:        configadmin.BundleVersion,
			Product:        "SatronixOS",
			Architecture:   "arm64",
			Hostname:       "satronix-test",
			ExportedAt:     time.Now().UTC(),
			ChecksumSHA256: sum,
			Settings:       settings,
		},
	}
	handler := newHandler(testStatus, testPackages, testStorage, "", authentication, service)

	assertCode(t, request(handler, http.MethodGet, "/api/system/config/summary", "", nil), 401)
	initial := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodGet, "/api/system/config/summary", "", initial), 403)
	ready := rotate(t, handler, initial)

	assertCode(t, request(handler, http.MethodGet, "/api/system/config/summary", "", ready), 200)
	exp := request(handler, http.MethodGet, "/api/system/config/export?download=1", "", ready)
	assertCode(t, exp, 200)
	if disp := exp.Header().Get("Content-Disposition"); disp == "" {
		t.Fatal("expected Content-Disposition attachment header")
	}

	valBody, _ := json.Marshal(configadmin.ValidateRequest{RawJSON: exp.Body.String()})
	val := request(handler, http.MethodPost, "/api/system/config/validate", string(valBody), ready)
	assertCode(t, val, 200)

	restoreBody, _ := json.Marshal(configadmin.RestoreRequest{Bundle: service.bundle, Sections: []string{configadmin.SectionFirewall}})
	assertCode(t, request(handler, http.MethodPost, "/api/system/config/restore", string(restoreBody), ready), 200)

	// Missing or wrong currentPassword must fail without calling SystemReset or revoking session.
	assertCode(t, request(handler, http.MethodPost, "/api/system/reset", `{"confirmation":"INITIALIZE"}`, ready), 401)
	assertCode(t, request(handler, http.MethodPost, "/api/system/reset", `{"confirmation":"INITIALIZE","currentPassword":"wrong-password"}`, ready), 401)
	if service.resetOK {
		t.Fatal("SystemReset must not run when password verification fails")
	}

	// Bad reset confirmation must fail without revoking session.
	assertCode(t, request(handler, http.MethodPost, "/api/system/reset", `{"confirmation":"wrong","currentPassword":"`+fixturePassword+`"}`, ready), 400)
	assertCode(t, request(handler, http.MethodGet, "/api/system/config/summary", "", ready), 200)

	// Explicit reset clears admin credential back to admin/admin + reopens initial password change.
	resetRec := request(handler, http.MethodPost, "/api/system/reset", `{"confirmation":"INITIALIZE","currentPassword":"`+fixturePassword+`"}`, ready)
	assertCode(t, resetRec, 200)
	if !service.resetOK {
		t.Fatal("expected SystemReset agent call")
	}
	assertCode(t, request(handler, http.MethodGet, "/api/system/config/summary", "", ready), 401)
	reopened := login(t, handler, "admin")
	assertCode(t, request(handler, http.MethodPost, "/api/auth/setup-complete", `{}`, reopened), 403)
	readyAfterReset := rotateOnly(t, handler, reopened)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/setup-complete", `{}`, readyAfterReset), 200)
}
