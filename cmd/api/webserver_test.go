package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/webserveradmin"
)

type fakeWebServerAPIService struct {
	fakeVolumes
	snap webserveradmin.Snapshot
}

func (f *fakeWebServerAPIService) WebServer(context.Context) (webserveradmin.Snapshot, error) {
	return f.snap, nil
}
func (f *fakeWebServerAPIService) ApplyWebServerConfig(_ context.Context, cfg webserveradmin.Config) (webserveradmin.Snapshot, error) {
	norm, err := cfg.Normalized(map[int]bool{8080: true, 22: true})
	if err != nil {
		return webserveradmin.Snapshot{}, err
	}
	f.snap.Config = norm
	return f.snap, nil
}
func (f *fakeWebServerAPIService) ControlWebServerService(_ context.Context, req webserveradmin.ServiceActionRequest) (webserveradmin.Snapshot, error) {
	f.snap.ServiceUp = req.Action != "stop"
	return f.snap, nil
}
func (f *fakeWebServerAPIService) InitWebServerRoot(_ context.Context, req webserveradmin.InitRootRequest) (string, error) {
	clean, err := webserveradmin.ValidateDocumentRoot(req.DocumentRoot)
	if err != nil {
		return "", err
	}
	if req.WithPHP {
		return clean + "/index.php", nil
	}
	return clean + "/index.html", nil
}
func (f *fakeWebServerAPIService) WebServerLogs(context.Context) (webserveradmin.LogsResponse, error) {
	return webserveradmin.LogsResponse{Engine: f.snap.Config.Engine, Content: "apache2 ready"}, nil
}

func TestWebServerAPIAuthorizationAndConfig(t *testing.T) {
	svc := &fakeWebServerAPIService{
		snap: webserveradmin.Snapshot{
			Available: true,
			AnyEngine: true,
			ServiceUp: true,
			Config:    webserveradmin.DefaultConfig(),
			Engines: []webserveradmin.EngineStatus{
				{ID: webserveradmin.EngineNginx, Label: "Nginx", PackageName: "nginx", Installed: true, Active: true},
				{ID: webserveradmin.EngineApache, Label: "Apache HTTP Server", PackageName: "apache2", Installed: true, Active: false},
			},
			PHP: webserveradmin.PHPStatus{Installed: true, Active: true, Version: "8.4.4", SocketPath: "/run/php/php8.4-fpm.sock"},
		},
	}
	handler := newHandler(
		testStatus,
		testPackages,
		func(context.Context) (storage.Inventory, error) { return storage.Inventory{SystemIdentified: true}, nil },
		"",
		authenticationForTest(t),
		svc,
	)

	assertCode(t, request(handler, http.MethodGet, "/api/webserver", "", nil), 401)
	ready := rotate(t, handler, login(t, handler, "admin"))

	getRec := request(handler, http.MethodGet, "/api/webserver", "", ready)
	assertCode(t, getRec, 200)
	if !strings.Contains(getRec.Body.String(), `"apache2"`) {
		t.Fatalf("missing apache2 engine in snapshot: %s", getRec.Body.String())
	}

	// Update config via PUT (add X-Satronix-Request + JSON).
	putReq := `{"enabled":true,"engine":"apache2","maxUploadMB":128,"compression":true,"securityHeaders":true,"accessLog":true,"sites":[{"id":"main","name":"PHP 웹","enabled":true,"port":8085,"serverName":"_","mode":"static","documentRoot":"/var/www/html","indexFiles":"index.php index.html","phpEnabled":true,"autoIndex":false,"corsEnabled":false}]}`
	req := httptest.NewRequest(http.MethodPut, "/api/webserver/config", strings.NewReader(putReq))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Satronix-Request", "1")
	req.AddCookie(ready)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	assertCode(t, rec, 200)
	if !strings.Contains(rec.Body.String(), `"engine":"apache2"`) || !strings.Contains(rec.Body.String(), `"port":8085`) {
		t.Fatalf("unexpected PUT response: %s", rec.Body.String())
	}

	initRec := request(handler, http.MethodPost, "/api/webserver/init-root", `{"documentRoot":"/var/www/html","withPhp":true}`, ready)
	assertCode(t, initRec, 200)
	if !strings.Contains(initRec.Body.String(), "/var/www/html/index.php") {
		t.Fatalf("unexpected init-root response: %s", initRec.Body.String())
	}
}
