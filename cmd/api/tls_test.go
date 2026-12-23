package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
)

type fakeTLS struct {
	fakeVolumes
	policyCalls int
	selfCalls   int
	customCalls int
	acmeCalls   int
	challenge   string
}

func (f *fakeTLS) TLS(context.Context) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true, HTTPSPort: 443}, nil
}
func (f *fakeTLS) ApplyTLSPolicy(context.Context, tlsadmin.PolicyRequest) (tlsadmin.Snapshot, error) {
	f.policyCalls++
	return tlsadmin.Snapshot{Available: true, Enabled: true, HTTPSPort: 8443}, nil
}
func (f *fakeTLS) ConfirmTLS(context.Context) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true, Enabled: true, HTTPSPort: 8443}, nil
}
func (f *fakeTLS) RollbackTLS(context.Context) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true, Enabled: false, HTTPSPort: 443}, nil
}
func (f *fakeTLS) GenerateSelfSignedTLS(context.Context, tlsadmin.SelfSignedRequest) (tlsadmin.Snapshot, error) {
	f.selfCalls++
	return tlsadmin.Snapshot{Available: true, Certificate: tlsadmin.CertificateInfo{Present: true, SelfSigned: true}}, nil
}
func (f *fakeTLS) UploadCustomTLS(context.Context, tlsadmin.CustomCertRequest) (tlsadmin.Snapshot, error) {
	f.customCalls++
	return tlsadmin.Snapshot{Available: true, Certificate: tlsadmin.CertificateInfo{Present: true}}, nil
}
func (f *fakeTLS) SetACMEConfig(context.Context, tlsadmin.ACMEConfigRequest) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true}, nil
}
func (f *fakeTLS) IssueACME(context.Context, tlsadmin.ACMEIssueRequest) (tlsadmin.Snapshot, error) {
	f.acmeCalls++
	return tlsadmin.Snapshot{Available: true, Issuing: true}, nil
}
func (f *fakeTLS) TLSChallenge(_ context.Context, token string) (string, error) {
	if token == "good-token" {
		return f.challenge, nil
	}
	return "", os.ErrNotExist
}
func (f *fakeTLS) SetDefaultTLSCertificate(context.Context, string) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true}, nil
}
func (f *fakeTLS) DeleteTLSCertificate(context.Context, string) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true}, nil
}
func (f *fakeTLS) ExportTLSCertificate(context.Context, string) (tlsadmin.ExportCertResult, error) {
	return tlsadmin.ExportCertResult{Name: "test", CertificatePEM: "PEM"}, nil
}
func (f *fakeTLS) CreateTLSCSR(context.Context, tlsadmin.CSRRequest) (tlsadmin.CSRResult, error) {
	return tlsadmin.CSRResult{CSRPEM: "CSR"}, nil
}
func (f *fakeTLS) DeleteTLSCSR(context.Context, string) (tlsadmin.Snapshot, error) {
	return tlsadmin.Snapshot{Available: true}, nil
}

func TestTLSAPIAccessAndController(t *testing.T) {
	service := &fakeTLS{challenge: "good-token.thumbprint"}
	base := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), service)

	assertCode(t, request(base, http.MethodGet, "/api/security/tls", "", nil), 401)
	initial := login(t, base, "admin")
	assertCode(t, request(base, http.MethodGet, "/api/security/tls", "", initial), 403)
	ready := rotate(t, base, initial)

	assertCode(t, request(base, http.MethodGet, "/api/security/tls", "", ready), 200)
	assertCode(t, request(base, http.MethodPost, "/api/security/tls/policy", `{"enabled":true,"httpsPort":8080,"redirectHttp":false}`, ready), 400)
	assertCode(t, request(base, http.MethodPost, "/api/security/tls/policy", `{"enabled":true,"httpsPort":8443,"redirectHttp":true}`, ready), 202)
	assertCode(t, request(base, http.MethodPost, "/api/security/tls/self-signed", `{}`, ready), 200)
	assertCode(t, request(base, http.MethodPost, "/api/security/tls/acme/issue", `{"domain":"nas.example.com","directoryUrl":"http://evil.invalid"}`, ready), 400)
	assertCode(t, request(base, http.MethodPost, "/api/security/tls/acme/issue", `{"domain":"nas.example.com","email":"admin@example.com","staging":true,"autoRenew":true}`, ready), 202)

	if service.policyCalls != 1 || service.selfCalls != 1 || service.acmeCalls != 1 {
		t.Fatalf("unexpected TLS counts: %+v", service)
	}

	// Test ACME HTTP-01 endpoint and dynamic TLS config loading / HTTP->HTTPS redirect.
	tmp := t.TempDir()
	certPEM, keyPEM, _, err := tlsadmin.GenerateSelfSigned(tlsadmin.SelfSignedRequest{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(tmp, "cert.pem")
	keyPath := filepath.Join(tmp, "key.pem")
	cfgPath := filepath.Join(tmp, "config.json")
	_ = os.WriteFile(certPath, []byte(certPEM), 0644)
	_ = os.WriteFile(keyPath, []byte(keyPEM), 0600)
	cfgRaw, _ := json.Marshal(tlsadmin.APIConfig{
		Enabled:      true,
		HTTPSPort:    8443,
		RedirectHTTP: true,
		CertPath:     certPath,
		KeyPath:      keyPath,
		Revision:     1,
	})
	_ = os.WriteFile(cfgPath, cfgRaw, 0644)

	ctrl := newTLSController("127.0.0.1:0", cfgPath, base, service)
	wrapped := ctrl.WrapHTTP(base)
	// ACME challenge served without auth.
	chRec := request(wrapped, http.MethodGet, "/.well-known/acme-challenge/good-token", "", nil)
	assertCode(t, chRec, 200)
	if chRec.Body.String() != "good-token.thumbprint" {
		t.Fatalf("unexpected challenge body: %q", chRec.Body.String())
	}

	// Verify certificate loading and TLS server state.
	ctrl.sync()
	if ctrl.cert == nil {
		t.Fatal("expected TLS certificate loaded by controller")
	}
	// Simulate HTTP->HTTPS redirect when httpsServer is active.
	ctrl.mu.Lock()
	ctrl.httpsServer = &http.Server{}
	ctrl.httpsPort = 8443
	ctrl.mu.Unlock()
	req := httptest.NewRequest(http.MethodGet, "http://satronix.local:8080/dashboard?tab=1", nil)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "https://satronix.local:8443/dashboard?tab=1" {
		t.Fatalf("expected 307 HTTPS redirect, got %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	// /api/health remains available on HTTP without redirect.
	assertCode(t, request(wrapped, http.MethodGet, "/api/health", "", nil), 200)
	// Verify TLS handshake works with getCertificate.
	hello := &tls.ClientHelloInfo{}
	if c, err := ctrl.getCertificate(hello); err != nil || c == nil {
		t.Fatalf("getCertificate failed: %v", err)
	}
}
