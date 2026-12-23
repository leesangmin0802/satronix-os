package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/status"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const fixturePassword = "test-fixture-password-only"

func authenticationForTest(t *testing.T) *auth.Service {
	t.Helper()
	service, err := auth.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Close() })
	return service
}

func request(handler http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Satronix-Request", "1")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func assertCode(t *testing.T, recorder *httptest.ResponseRecorder, code int) {
	t.Helper()
	if recorder.Code != code {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, code, recorder.Body.String())
	}
}

func login(t *testing.T, handler http.Handler, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
	recorder := request(handler, http.MethodPost, "/api/auth/login", string(body), nil)
	assertCode(t, recorder, http.StatusOK)
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" {
		t.Fatal("missing protected session cookie")
	}
	return cookies[0]
}

func rotateOnly(t *testing.T, handler http.Handler, cookie *http.Cookie) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"currentPassword": "admin", "newPassword": fixturePassword})
	recorder := request(handler, http.MethodPost, "/api/auth/initial-password", string(body), cookie)
	assertCode(t, recorder, http.StatusOK)
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value == cookie.Value {
		t.Fatal("password change must rotate the session cookie")
	}
	return cookies[0]
}

func rotate(t *testing.T, handler http.Handler, cookie *http.Cookie) *http.Cookie {
	t.Helper()
	ready := rotateOnly(t, handler, cookie)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/setup-complete", `{}`, ready), http.StatusOK)
	return ready
}

func testStatus() status.Snapshot {
	return status.Snapshot{Hostname: "satronix-test", Architecture: "arm64", OperatingSystem: "Debian 13"}
}
func testPackages() ([]status.InstalledPackage, error) {
	return []status.InstalledPackage{{Application: "docker", Name: "docker.io", Version: "28.0.0"}}, nil
}

func testStorage(context.Context) (storage.Inventory, error) {
	return storage.Inventory{Drives: []storage.Drive{{Device: "/dev/vda", Role: storage.System}, {Device: "/dev/vdb", Role: storage.Data}}, Volumes: []storage.Volume{}, Arrays: []storage.Array{}, SystemIdentified: true}, nil
}

func TestHealth(t *testing.T) {
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), nil)
	recorder := request(handler, http.MethodGet, "/api/health", "", nil)
	assertCode(t, recorder, http.StatusOK)
	if recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatal("expected JSON health response")
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || body.Status != "ok" {
		t.Fatalf("invalid health response: %+v", body)
	}
	assertCode(t, request(handler, http.MethodPost, "/api/health", "{}", nil), http.StatusMethodNotAllowed)
}

func TestAdministratorFlow(t *testing.T) {
	webRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(webRoot, "index.html"), []byte("<title>SatronixOS</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := newHandler(testStatus, testPackages, testStorage, webRoot, authenticationForTest(t), nil)
	assertCode(t, request(handler, http.MethodGet, "/", "", nil), http.StatusOK)
	for _, path := range []string{"/api/status", "/api/packages", "/api/storage", "/api/unknown"} {
		assertCode(t, request(handler, http.MethodGet, path, "", nil), http.StatusUnauthorized)
	}
	initial := login(t, handler, "admin")
	session := request(handler, http.MethodGet, "/api/auth/session", "", initial)
	if !strings.Contains(session.Body.String(), `"mustChangePassword":true`) {
		t.Fatal("first login must require a password change")
	}
	for _, path := range []string{"/api/status", "/api/packages", "/api/storage", "/api/unknown"} {
		assertCode(t, request(handler, http.MethodGet, path, "", initial), http.StatusForbidden)
	}
	assertCode(t, request(handler, http.MethodPost, "/api/auth/password", `{"currentPassword":"admin","newPassword":"admin"}`, initial), http.StatusForbidden)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/initial-password", `{"currentPassword":"admin","newPassword":"admin"}`, initial), http.StatusBadRequest)
	readyBeforeSetup := rotateOnly(t, handler, initial)
	assertCode(t, request(handler, http.MethodGet, "/api/status", "", initial), http.StatusUnauthorized)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/initial-password", `{}`, initial), http.StatusUnauthorized)
	assertCode(t, request(handler, http.MethodGet, "/api/system/logs", "", readyBeforeSetup), http.StatusForbidden)
	assertCode(t, request(handler, http.MethodPost, "/api/system/reset", `{}`, readyBeforeSetup), http.StatusForbidden)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/setup-complete", `{}`, readyBeforeSetup), http.StatusOK)
	ready := readyBeforeSetup
	rejected := request(handler, http.MethodPost, "/api/auth/initial-password", `{}`, ready)
	assertCode(t, rejected, http.StatusForbidden)
	if !strings.Contains(rejected.Body.String(), `"code":"initial_password_completed"`) {
		t.Fatal("completed initialization must reject the initial-password endpoint")
	}
	if session := request(handler, http.MethodGet, "/api/auth/session", "", ready); !strings.Contains(session.Body.String(), `"mustChangePassword":false`) {
		t.Fatal("rejected initialization must not change the account state")
	}
	rootRec := request(handler, http.MethodGet, "/", "", nil)
	if rootRec.Header().Get("X-Frame-Options") != "DENY" || rootRec.Header().Get("X-Content-Type-Options") != "nosniff" || rootRec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("missing security headers on UI response: %+v", rootRec.Header())
	}
	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{"/api/status", 200, `"hostname":"satronix-test"`},
		{"/api/packages", 200, `"name":"docker.io"`},
		{"/api/storage", 200, `"role":"system"`},
		{"/api/unknown", 404, "404"},
	} {
		recorder := request(handler, http.MethodGet, tc.path, "", ready)
		assertCode(t, recorder, tc.code)
		if !strings.Contains(recorder.Body.String(), tc.body) {
			t.Fatalf("%s: unexpected response %s", tc.path, recorder.Body.String())
		}
	}
	assertCode(t, request(handler, http.MethodPost, "/api/packages", "{}", ready), http.StatusMethodNotAllowed)
	assertCode(t, request(handler, http.MethodPost, "/api/storage", "{}", ready), http.StatusMethodNotAllowed)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/logout", "{}", ready), http.StatusOK)
	assertCode(t, request(handler, http.MethodGet, "/api/status", "", ready), http.StatusUnauthorized)
}

func TestWebSocketOriginAndAuthRejection(t *testing.T) {
	authentication := authenticationForTest(t)
	handler := newHandler(testStatus, testPackages, testStorage, "", authentication, &fakeVolumes{})
	ready := rotate(t, handler, login(t, handler, "admin"))

	wsReq := httptest.NewRequest(http.MethodGet, "http://satronix.local/api/storage/jobs/job-1/events", nil)
	wsReq.Host = "satronix.local"
	wsReq.Header.Set("Origin", "https://evil.example")
	wsReq.AddCookie(ready)
	if validWebSocketRequest(wsReq, authentication) {
		t.Fatal("expected foreign Origin to be rejected for WebSocket upgrade")
	}
	wsReq.Header.Set("Origin", "http://satronix.local")
	wsReq.Header.Set("Sec-Fetch-Site", "cross-site")
	if validWebSocketRequest(wsReq, authentication) {
		t.Fatal("expected cross-site Sec-Fetch-Site to be rejected for WebSocket upgrade")
	}
	wsReq.Header.Set("Sec-Fetch-Site", "same-origin")
	if !validWebSocketRequest(wsReq, authentication) {
		t.Fatal("expected same-origin authenticated admin WebSocket request to succeed")
	}
}

func TestHealthEndpointRateLimiting(t *testing.T) {
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), nil)
	for i := 0; i < 6; i++ {
		assertCode(t, request(handler, http.MethodGet, "/api/health", "", nil), http.StatusOK)
	}
	rec := request(handler, http.MethodGet, "/api/health", "", nil)
	assertCode(t, rec, http.StatusTooManyRequests)
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on rate limited response")
	}
}

func TestAuthenticationRejectsCrossOriginAndMalformedRequests(t *testing.T) {
	handler := newHandler(testStatus, testPackages, testStorage, "", authenticationForTest(t), nil)
	for _, tc := range []struct {
		origin, header, body string
		want                 int
	}{
		{"https://foreign.example", "1", `{"username":"admin","password":"admin"}`, 403},
		{"", "", `{"username":"admin","password":"admin"}`, 403},
		{"", "1", `{"username":"admin","password":"admin"} {}`, 400},
		{"", "1", `{"username":"admin","password":"admin","extra":true}`, 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://server.example/api/auth/login", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.header != "" {
			req.Header.Set("X-Satronix-Request", tc.header)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		assertCode(t, recorder, tc.want)
		if len(recorder.Result().Cookies()) != 0 {
			t.Fatal("rejected requests must not establish a session")
		}
	}
}

func TestPackageInventoryUnavailable(t *testing.T) {
	handler := newHandler(testStatus, func() ([]status.InstalledPackage, error) {
		return nil, errors.New("unreadable status database")
	}, testStorage, "", authenticationForTest(t), nil)
	ready := rotate(t, handler, login(t, handler, "admin"))
	assertCode(t, request(handler, http.MethodGet, "/api/packages", "", ready), http.StatusServiceUnavailable)
}

func TestInitialPasswordEndpointStaysClosedAfterRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	service, err := auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	handler := newHandler(testStatus, testPackages, testStorage, "", service, nil)
	rotate(t, handler, login(t, handler, "admin"))
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	service, err = auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	handler = newHandler(testStatus, testPackages, testStorage, "", service, nil)
	cookie := login(t, handler, fixturePassword)
	body, _ := json.Marshal(map[string]string{"currentPassword": fixturePassword, "newPassword": "second-fixture-password-only"})
	assertCode(t, request(handler, http.MethodPost, "/api/auth/initial-password", string(body), cookie), http.StatusForbidden)
	assertCode(t, request(handler, http.MethodPost, "/api/auth/password", string(body), cookie), http.StatusOK)
	relogged := login(t, handler, "second-fixture-password-only")
	assertCode(t, request(handler, http.MethodPost, "/api/auth/initial-password", string(body), relogged), http.StatusForbidden)
}

func TestStorageInventoryUnavailable(t *testing.T) {
	handler := newHandler(testStatus, testPackages, func(context.Context) (storage.Inventory, error) {
		return storage.Inventory{}, errors.New("inventory unavailable")
	}, "", authenticationForTest(t), nil)
	ready := rotate(t, handler, login(t, handler, "admin"))
	assertCode(t, request(handler, http.MethodGet, "/api/storage", "", ready), http.StatusServiceUnavailable)
}
