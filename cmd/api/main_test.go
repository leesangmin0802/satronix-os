package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/status"
)

func TestHealth(t *testing.T) {
	recorder := httptest.NewRecorder()
	newHandler(testStatus, testPackages, "").ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	if body.Status != "ok" {
		t.Errorf("status = %q, want ok", body.Status)
	}
}

func TestUndefinedRouteAndMethod(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"undefined route", http.MethodGet, "/api/unknown", http.StatusNotFound},
		{"invalid method", http.MethodPost, "/api/health", http.StatusMethodNotAllowed},
		{"package writes are unavailable", http.MethodPost, "/api/packages", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			newHandler(testStatus, testPackages, "").ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
			if recorder.Code != tc.want {
				t.Errorf("status = %d, want %d", recorder.Code, tc.want)
			}
		})
	}
}

func testStatus() status.Snapshot {
	return status.Snapshot{Hostname: "satronix-test", Architecture: "arm64", OperatingSystem: "Debian 13"}
}

func testPackages() ([]status.InstalledPackage, error) {
	return []status.InstalledPackage{{Application: "docker", Name: "docker.io", Version: "28.0.0"}}, nil
}

func TestStatusAndWebRoutes(t *testing.T) {
	webRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(webRoot, "index.html"), []byte("<title>SatronixOS</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := newHandler(testStatus, testPackages, webRoot)
	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{"/", 200, "SatronixOS"},
		{"/api/status", 200, `"hostname":"satronix-test"`},
		{"/api/packages", 200, `"name":"docker.io"`},
		{"/api/unknown", 404, "404"},
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if recorder.Code != tc.code || !strings.Contains(recorder.Body.String(), tc.body) {
			t.Errorf("%s: status %d, body %s", tc.path, recorder.Code, recorder.Body.String())
		}
	}
}

func TestPackageInventoryUnavailable(t *testing.T) {
	handler := newHandler(testStatus, func() ([]status.InstalledPackage, error) {
		return nil, errors.New("unreadable status database")
	}, "")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/packages", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
