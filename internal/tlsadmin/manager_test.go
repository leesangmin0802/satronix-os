package tlsadmin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	mu      sync.Mutex
	files   map[string][]byte
	dns     []string
	ips     []string
	acmeFn  func(context.Context, []string, string, string, func(string, string), func()) (string, string, error)
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		files: map[string][]byte{},
		dns:   []string{"satronix.local"},
		ips:   []string{"192.168.64.2"},
	}
}

func (f *fakeBackend) ReadFile(path string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.files[path]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), data...), true, nil
}

func (f *fakeBackend) LocalSANs(context.Context) ([]string, []string) {
	return f.dns, f.ips
}

func (f *fakeBackend) WriteCertificate(certPEM, keyPEM string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[ManagedCertPath] = []byte(certPEM)
	f.files[ManagedKeyPath] = []byte(keyPEM)
	return nil
}

func (f *fakeBackend) WriteAPIConfig(cfg APIConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, _ := json.MarshalIndent(cfg, "", "  ")
	f.files[ManagedConfigPath] = data
	return nil
}

func (f *fakeBackend) IssueACME(
	ctx context.Context,
	stateDir string,
	domains []string,
	email string,
	directoryURL string,
	setChallenge func(string, string),
	clearChallenges func(),
) (string, string, error) {
	if f.acmeFn != nil {
		return f.acmeFn(ctx, domains, email, directoryURL, setChallenge, clearChallenges)
	}
	return issueACMECertificate(ctx, stateDir, domains, email, directoryURL, http.DefaultClient, setChallenge, clearChallenges)
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestValidationAndSelfSignedAndCustomCert(t *testing.T) {
	for _, badPort := range []int{0, 22, 80, 445, 2222, 5353, 8080, 70000} {
		if err := (PolicyRequest{Enabled: true, HTTPSPort: badPort}).Validate(22); err == nil {
			t.Fatalf("expected invalid port for %d", badPort)
		}
	}
	if err := (PolicyRequest{Enabled: true, HTTPSPort: 2220}).Validate(2220); err == nil {
		t.Fatal("expected collision with active SSH port")
	}
	for _, badDomain := range []string{"", "satronix.local", "192.168.64.2", "*.example.com", "bad domain"} {
		if _, err := NormalizePublicDomain(badDomain); err == nil {
			t.Fatalf("expected invalid public domain for %q", badDomain)
		}
	}

	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	// Cannot enable HTTPS without a certificate.
	if _, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, HTTPSPort: 443}); storage.ErrorCode(err) != "tls_certificate_required" {
		t.Fatalf("expected tls_certificate_required, got %v", err)
	}

	snap, err := manager.GenerateSelfSigned(t.Context(), SelfSignedRequest{Days: 365})
	if err != nil || !snap.Certificate.Present || !snap.Certificate.SelfSigned {
		t.Fatalf("unexpected self-signed cert: %+v err=%v", snap.Certificate, err)
	}

	// Reject expired custom certificate.
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "expired.example.com"},
		NotBefore:    time.Now().Add(-48 * time.Hour),
		NotAfter:     time.Now().Add(-24 * time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	keyDER, _ := x509.MarshalECPrivateKey(priv)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	if _, err := manager.UploadCustomCertificate(t.Context(), CustomCertRequest{CertificatePEM: certPEM, PrivateKeyPEM: keyPEM}); storage.ErrorCode(err) != "tls_certificate_expired" {
		t.Fatalf("expected tls_certificate_expired, got %v", err)
	}

	// Valid custom cert succeeds.
	tmpl.NotAfter = time.Now().Add(365 * 24 * time.Hour)
	der2, _ := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	certPEM2 := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der2}))
	snap2, err := manager.UploadCustomCertificate(t.Context(), CustomCertRequest{CertificatePEM: certPEM2, PrivateKeyPEM: keyPEM})
	if err != nil || snap2.Certificate.Source != SourceCustom || snap2.Certificate.Subject != "expired.example.com" {
		t.Fatalf("unexpected custom cert upload: %+v err=%v", snap2.Certificate, err)
	}
}

func TestPolicyApplyConfirmAutoRollbackAndConflict(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	manager.applyDelay = 10 * time.Millisecond
	manager.rollbackTimeout = 2 * time.Second

	if _, err := manager.GenerateSelfSigned(t.Context(), SelfSignedRequest{}); err != nil {
		t.Fatal(err)
	}
	snap, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, HTTPSPort: 8443, RedirectHTTP: true})
	if err != nil || snap.Pending == nil || snap.Pending.TargetPort != 8443 {
		t.Fatalf("unexpected pending policy: %+v err=%v", snap, err)
	}
	waitUntil(t, time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return s.Pending != nil && !s.Pending.Applying && s.Enabled
	})
	confirmed, err := manager.Confirm(t.Context())
	if err != nil || confirmed.Pending != nil || !confirmed.Enabled || !confirmed.RedirectHTTP {
		t.Fatalf("unexpected confirm: %+v err=%v", confirmed, err)
	}

	// Timeout auto-rollback when changing to port 443 without confirmation.
	manager.rollbackTimeout = 80 * time.Millisecond
	if _, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: true, HTTPSPort: 443, RedirectHTTP: false}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return s.Pending == nil && s.LastRollbackReason == "timeout"
	})
	after := manager.Snapshot(t.Context())
	if after.HTTPSPort != 8443 || !after.RedirectHTTP {
		t.Fatalf("expected prior HTTPS policy restored, got %+v", after)
	}

	// External edit to cert.pem triggers conflict and blocks changes.
	backend.mu.Lock()
	backend.files[ManagedCertPath] = []byte("externally replaced")
	backend.mu.Unlock()
	conflict := manager.Snapshot(t.Context())
	if !conflict.ConfigConflict || conflict.ConfigIssue == "" {
		t.Fatalf("expected external config conflict, got %+v", conflict)
	}
	if _, err := manager.ApplyPolicy(t.Context(), PolicyRequest{Enabled: false, HTTPSPort: 8443}); storage.ErrorCode(err) != "tls_config_changed" {
		t.Fatalf("expected tls_config_changed, got %v", err)
	}
}

func TestACMEIssuanceAndAutoRenewal(t *testing.T) {
	// Spin up a minimal mock ACME v2 server verifying HTTP-01 challenge flow.
	var manager *Manager
	var baseURL string
	var issuedPub any
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /directory", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"newNonce":   baseURL + "/new-nonce",
			"newAccount": baseURL + "/new-acct",
			"newOrder":   baseURL + "/new-order",
		})
	})
	mux.HandleFunc("HEAD /new-nonce", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-1")
	})
	mux.HandleFunc("POST /new-acct", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-2")
		w.Header().Set("Location", baseURL+"/acct/1")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid"})
	})
	mux.HandleFunc("POST /new-order", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-3")
		w.Header().Set("Location", baseURL+"/order/1")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":         "pending",
			"authorizations": []string{baseURL + "/authz/1"},
			"finalize":       baseURL + "/order/1/finalize",
		})
	})
	mux.HandleFunc("POST /authz/1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-4")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     "valid",
			"identifier": map[string]string{"type": "dns", "value": "nas.example.com"},
			"challenges": []map[string]string{{
				"type":  "http-01",
				"url":   baseURL + "/chall/1",
				"token": "tok123",
			}},
		})
	})
	mux.HandleFunc("POST /order/1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-5")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":   "ready",
			"finalize": baseURL + "/order/1/finalize",
		})
	})
	mux.HandleFunc("POST /order/1/finalize", func(w http.ResponseWriter, r *http.Request) {
		var jws struct {
			Payload string `json:"payload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&jws); err == nil {
			if payloadBytes, err := base64.RawURLEncoding.DecodeString(jws.Payload); err == nil {
				var body struct {
					CSR string `json:"csr"`
				}
				if json.Unmarshal(payloadBytes, &body) == nil {
					if csrDER, err := base64.RawURLEncoding.DecodeString(body.CSR); err == nil {
						if csr, err := x509.ParseCertificateRequest(csrDER); err == nil {
							issuedPub = csr.PublicKey
						}
					}
				}
			}
		}
		w.Header().Set("Replay-Nonce", "nonce-6")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":      "valid",
			"certificate": baseURL + "/cert/1",
		})
	})
	mux.HandleFunc("POST /cert/1", func(w http.ResponseWriter, r *http.Request) {
		pub := issuedPub
		if pub == nil {
			priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			pub = &priv.PublicKey
		}
		tmpl := x509.Certificate{
			SerialNumber: big.NewInt(42),
			Subject:      pkix.Name{CommonName: "nas.example.com"},
			DNSNames:     []string{"nas.example.com"},
			NotBefore:    time.Now().Add(-time.Minute),
			NotAfter:     time.Now().Add(90 * 24 * time.Hour),
		}
		der, _ := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, pub, caKey)
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		w.Header().Set("Replay-Nonce", "nonce-7")
		_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback socket unavailable in sandbox: %v", err)
	}
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	baseURL = srv.URL

	backend := newFakeBackend()
	manager, err = Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	_, err = manager.IssueACME(t.Context(), ACMEIssueRequest{
		Domain:       "nas.example.com",
		Email:        "admin@example.com",
		Staging:      true,
		AutoRenew:    true,
		DirectoryURL: fmt.Sprintf("%s/directory", baseURL),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, func() bool {
		s := manager.Snapshot(t.Context())
		return !s.Issuing
	})
	snap := manager.Snapshot(t.Context())
	if !snap.Certificate.Present || snap.Certificate.Source != SourceLetsEncrypt || !strings.Contains(snap.Certificate.Subject, "nas.example.com") {
		t.Fatalf("unexpected ACME cert snapshot: %+v (lastErr=%s)", snap, snap.ACME.LastError)
	}
	if !snap.ACME.AutoRenew || snap.ACME.LastSuccess == nil {
		t.Fatalf("unexpected ACME status: %+v", snap.ACME)
	}
}

func TestMultiCertificatesAndCSRWorkflow(t *testing.T) {
	backend := newFakeBackend()
	manager, err := Open(t.Context(), t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	// Create CSR and simulate signing with an ephemeral test CA, then import via CSRId without re-uploading key.
	csrRes, err := manager.CreateCSR(t.Context(), CSRRequest{
		Name:         "External CA Cert",
		CommonName:   "portal.example.com",
		Organization: "Satronix Lab",
		Country:      "KR",
		DNSNames:     []string{"nas.example.com"},
	})
	if err != nil || !strings.Contains(csrRes.CSRPEM, "CERTIFICATE REQUEST") {
		t.Fatalf("expected valid CSR, got err=%v", err)
	}
	block, _ := pem.Decode([]byte(csrRes.CSRPEM))
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(99),
		Subject:      csr.Subject,
		DNSNames:     csr.DNSNames,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	signedDER, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, csr.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	signedPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signedDER}))

	// Create an initial self-signed cert as default, then import signed cert as non-default via CSRId.
	if _, err := manager.GenerateSelfSigned(t.Context(), SelfSignedRequest{Name: "Local Cert", CommonName: "satronix.local"}); err != nil {
		t.Fatal(err)
	}
	notDefault := false
	snap, err := manager.UploadCustomCertificate(t.Context(), CustomCertRequest{
		Name:           "Portal CA",
		CertificatePEM: signedPEM,
		CSRId:          csrRes.CSR.ID,
		SetDefault:     &notDefault,
	})
	if err != nil || len(snap.Certificates) != 2 || len(snap.CSRs) != 0 {
		t.Fatalf("unexpected multi-cert state: certs=%d csrs=%d err=%v", len(snap.Certificates), len(snap.CSRs), err)
	}

	var localID, portalID string
	for _, c := range snap.Certificates {
		if c.Name == "Local Cert" {
			localID = c.ID
		} else if c.Name == "Portal CA" {
			portalID = c.ID
		}
	}
	if _, err := manager.DeleteCertificate(t.Context(), localID); storage.ErrorCode(err) != "tls_certificate_in_use" {
		t.Fatalf("expected active default cert delete blocked, got %v", err)
	}
	exported, err := manager.ExportCertificate(t.Context(), portalID)
	if err != nil || !strings.Contains(exported.CertificatePEM, "BEGIN CERTIFICATE") || strings.Contains(exported.CertificatePEM, "PRIVATE KEY") {
		t.Fatalf("unexpected certificate export: %+v err=%v", exported, err)
	}
	switched, err := manager.SetDefaultCertificate(t.Context(), portalID)
	if err != nil || switched.Certificate.Subject != "portal.example.com" {
		t.Fatalf("expected switched active certificate, got %+v err=%v", switched.Certificate, err)
	}
	afterDelete, err := manager.DeleteCertificate(t.Context(), localID)
	if err != nil || len(afterDelete.Certificates) != 1 {
		t.Fatalf("expected non-default cert deleted, got len=%d err=%v", len(afterDelete.Certificates), err)
	}
}
