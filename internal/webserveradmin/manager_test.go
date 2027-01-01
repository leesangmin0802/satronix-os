package webserveradmin

import (
	"context"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeBackend struct {
	engines      []EngineStatus
	php          PHPStatus
	shares       []ShareRoot
	applied      *Config
	preparedDirs []string
	sampleFile   string
	sampleBody   string
}

func (f *fakeBackend) InspectEngines(context.Context) []EngineStatus { return f.engines }
func (f *fakeBackend) InspectPHP(context.Context) PHPStatus          { return f.php }
func (f *fakeBackend) ShareRoots(context.Context) []ShareRoot        { return f.shares }
func (f *fakeBackend) HostIPs(context.Context) []string              { return []string{"192.168.64.2"} }
func (f *fakeBackend) ReservedPorts(context.Context) map[int]bool    { return map[int]bool{22: true} }
func (f *fakeBackend) PrepareDocumentRoot(_ context.Context, dir string) error {
	f.preparedDirs = append(f.preparedDirs, dir)
	return nil
}
func (f *fakeBackend) WriteSampleIndex(_ context.Context, dir, name, body string, _ bool) (string, error) {
	f.sampleFile = dir + "/" + name
	f.sampleBody = body
	return f.sampleFile, nil
}
func (f *fakeBackend) ApplyEngineConfig(_ context.Context, cfg Config, _ []EngineStatus, _ PHPStatus) error {
	f.applied = &cfg
	for i := range f.engines {
		if f.engines[i].ID == cfg.Engine {
			f.engines[i].Active = cfg.Enabled && len(cfg.ActivePorts()) > 0
		} else {
			f.engines[i].Active = false
		}
	}
	return nil
}
func (f *fakeBackend) ControlEngineService(_ context.Context, engine string, _ PHPStatus, _ bool, action string) error {
	for i := range f.engines {
		if f.engines[i].ID == engine {
			f.engines[i].Active = action != "stop"
		}
	}
	return nil
}
func (f *fakeBackend) ReadEngineLogs(context.Context, string, string) string {
	return "nginx started cleanly"
}

func TestWebServerManagerEnginesPHPAndConfigRendering(t *testing.T) {
	ctx := context.Background()
	fb := &fakeBackend{
		engines: []EngineStatus{
			{ID: EngineNginx, Label: "Nginx", PackageName: "nginx", Unit: "nginx.service", Installed: true, Active: false, Version: "1.26.3"},
			{ID: EngineApache, Label: "Apache HTTP Server", PackageName: "apache2", Unit: "apache2.service", Installed: true, Active: true, Version: "2.4.62"},
			{ID: EngineCaddy, Label: "Caddy", PackageName: "caddy", Unit: "caddy.service", Installed: false},
		},
		php: PHPStatus{
			Installed:  true,
			Active:     true,
			Version:    "8.4.4",
			Unit:       "php8.4-fpm.service",
			SocketPath: "/run/php/php8.4-fpm.sock",
		},
		shares: []ShareRoot{
			{ID: "web-share", Name: "web", VolumeName: "MainPool", Path: "/srv/satronix/volumes/0123/shares/web"},
		},
	}

	mgr, err := Open(ctx, t.TempDir(), fb)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// Reject reserved ports & unsafe document roots.
	badPort := DefaultConfig()
	badPort.Sites[0].Port = 8080
	if _, err := mgr.ApplyConfig(ctx, badPort); storage.ErrorCode(err) != "web_port_reserved" {
		t.Fatalf("expected web_port_reserved, got %v", err)
	}

	badRoot := DefaultConfig()
	badRoot.Sites[0].DocumentRoot = "/etc/passwd"
	if _, err := mgr.ApplyConfig(ctx, badRoot); storage.ErrorCode(err) != "document_root_not_allowed" {
		t.Fatalf("expected document_root_not_allowed, got %v", err)
	}

	uninstalledEngine := DefaultConfig()
	uninstalledEngine.Engine = EngineCaddy
	if _, err := mgr.ApplyConfig(ctx, uninstalledEngine); storage.ErrorCode(err) != "engine_not_installed" {
		t.Fatalf("expected engine_not_installed, got %v", err)
	}

	// Apply Apache + PHP-FPM on a Satronix shared folder + second reverse-proxy virtual host.
	valid := Config{
		Enabled:         true,
		Engine:          EngineApache,
		MaxUploadMB:     128,
		Compression:     true,
		SecurityHeaders: true,
		AccessLog:       true,
		Sites: []Site{
			{
				ID:           "main-php",
				Name:         "메인 PHP 사이트",
				Enabled:      true,
				Port:         8081,
				ServerName:   "_",
				Mode:         ModeStatic,
				DocumentRoot: "/srv/satronix/volumes/0123/shares/web/public",
				IndexFiles:   "index.php index.html",
				PHPEnabled:   true,
				AutoIndex:    false,
				CORSEnabled:  true,
			},
			{
				ID:          "api-proxy",
				Name:        "앱 프록시",
				Enabled:     true,
				Port:        8082,
				ServerName:  "app.satronix.local",
				Mode:        ModeProxy,
				ProxyTarget: "http://127.0.0.1:3000",
			},
		},
	}

	snap, err := mgr.ApplyConfig(ctx, valid)
	if err != nil {
		t.Fatalf("ApplyConfig failed: %v", err)
	}
	if !snap.ServiceUp || snap.Config.Engine != EngineApache || len( mgr.ActivePorts(ctx) ) != 2 {
		t.Fatalf("unexpected snapshot after apply: %+v", snap)
	}

	// Verify rendered configs across all 4 engines contain expected PHP socket, docroot, and proxy directives.
	nginxOut := RenderNginx(snap.Config, fb.php.SocketPath)
	if !strings.Contains(nginxOut, "fastcgi_pass unix:/run/php/php8.4-fpm.sock;") ||
		!strings.Contains(nginxOut, "root /srv/satronix/volumes/0123/shares/web/public;") ||
		!strings.Contains(nginxOut, "proxy_pass http://127.0.0.1:3000;") {
		t.Fatalf("unexpected nginx render:\n%s", nginxOut)
	}

	apacheOut := RenderApacheSites(snap.Config, fb.php.SocketPath)
	if !strings.Contains(apacheOut, `SetHandler "proxy:unix:/run/php/php8.4-fpm.sock|fcgi://localhost"`) ||
		!strings.Contains(apacheOut, `DocumentRoot "/srv/satronix/volumes/0123/shares/web/public"`) ||
		!strings.Contains(apacheOut, "ProxyPass / http://127.0.0.1:3000/") {
		t.Fatalf("unexpected apache render:\n%s", apacheOut)
	}

	caddyOut := RenderCaddy(snap.Config, fb.php.SocketPath)
	if !strings.Contains(caddyOut, "php_fastcgi unix//run/php/php8.4-fpm.sock") ||
		!strings.Contains(caddyOut, "reverse_proxy http://127.0.0.1:3000") {
		t.Fatalf("unexpected caddy render:\n%s", caddyOut)
	}

	lightyOut := RenderLighttpd(snap.Config, fb.php.SocketPath)
	if !strings.Contains(lightyOut, `/run/php/php8.4-fpm.sock`) {
		t.Fatalf("unexpected lighttpd render:\n%s", lightyOut)
	}

	// InitDocumentRoot creates index.php when WithPHP is true.
	file, err := mgr.InitDocumentRoot(ctx, InitRootRequest{
		DocumentRoot: "/srv/satronix/volumes/0123/shares/web/public",
		WithPHP:      true,
	})
	if err != nil || !strings.HasSuffix(file, "/index.php") || !strings.Contains(fb.sampleBody, "phpversion()") {
		t.Fatalf("unexpected InitDocumentRoot: file=%s err=%v", file, err)
	}
}
