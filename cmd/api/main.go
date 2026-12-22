package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/status"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
	"github.com/leesangmin0802/satronix-os/internal/volumeagent"
)

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func newHandler(readStatus func() status.Snapshot, readPackages func() ([]status.InstalledPackage, error), readStorage func(context.Context) (storage.Inventory, error), webRoot string, authentication *auth.Service, volumes volumeService) http.Handler {
	return newHandlerWithTLS(readStatus, readPackages, readStorage, webRoot, authentication, volumes, nil)
}

func newHandlerWithTLS(readStatus func() status.Snapshot, readPackages func() ([]status.InstalledPackage, error), readStorage func(context.Context) (storage.Inventory, error), webRoot string, authentication *auth.Service, volumes volumeService, onTLSReload func()) http.Handler {
	mux := http.NewServeMux()
	if verifier, ok := volumes.(interface {
		AuthenticateFileUser(context.Context, string, string) (sharing.Identity, error)
	}); ok {
		authentication.FileLogin = func(name, password string) (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			id, err := verifier.AuthenticateFileUser(ctx, name, password)
			switch storage.ErrorCode(err) {
			case "invalid_credentials":
				return "", auth.ErrCredentials
			case "file_login_locked":
				return "", auth.LockedError{RetryAfter: 60}
			}
			return id.Revision, err
		}
	}
	authentication.Register(mux)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, struct {
			Status string `json:"status"`
		}{Status: "ok"})
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, readStatus())
	})
	mux.HandleFunc("GET /api/packages", func(w http.ResponseWriter, r *http.Request) {
		packages, err := readPackages()
		if err != nil {
			http.Error(w, "Package inventory unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, struct {
			Packages []status.InstalledPackage `json:"packages"`
		}{Packages: packages})
	})
	mux.HandleFunc("GET /api/storage", func(w http.ResponseWriter, r *http.Request) {
		inventory, err := readStorage(r.Context())
		if err != nil {
			http.Error(w, "Storage inventory unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, inventory)
	})
	registerVolumes(mux, readStorage, authentication, volumes)
	smart, _ := volumes.(smartService)
	registerSmart(mux, readStorage, authentication, smart)
	network, _ := volumes.(networkService)
	registerNetwork(mux, network)
	firewall, _ := volumes.(firewallService)
	registerFirewall(mux, firewall)
	system, _ := volumes.(systemService)
	registerSystem(mux, authentication, system)
	tlsSvc, _ := volumes.(tlsService)
	registerTLS(mux, tlsSvc, onTLSReload)
	secSvc, _ := volumes.(securityUpdatesService)
	registerSecurityUpdates(mux, secSvc)
	cfgSvc, _ := volumes.(configService)
	registerConfig(mux, authentication, cfgSvc, onTLSReload)
	if service, ok := volumes.(sharingService); ok {
		registerSharing(mux, service)
	} else {
		registerSharing(mux, nil)
	}
	if service, ok := volumes.(dockerService); ok {
		registerDocker(mux, authentication, service)
	} else {
		registerDocker(mux, authentication, nil)
	}
	if service, ok := volumes.(fileService); ok {
		registerFiles(mux, authentication, service)
	} else {
		registerFiles(mux, authentication, nil)
	}
	if service, ok := volumes.(sftpService); ok {
		registerSFTP(mux, service)
	} else {
		registerSFTP(mux, nil)
	}
	if service, ok := volumes.(packageService); ok {
		registerPackageAdmin(mux, authentication, service)
	} else {
		registerPackageAdmin(mux, authentication, nil)
	}
	if service, ok := volumes.(backupService); ok {
		registerBackup(mux, authentication, service)
	} else {
		registerBackup(mux, authentication, nil)
	}
	mux.HandleFunc("GET /api/", http.NotFound)
	if webRoot != "" {
		mux.Handle("GET /", http.FileServer(http.Dir(webRoot)))
	}
	return authentication.Protect(mux)
}

func main() {
	address := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	webRoot := flag.String("web-root", "", "Directory containing the built web UI")
	defaultStateDir := os.Getenv("STATE_DIRECTORY")
	if defaultStateDir == "" {
		defaultStateDir = "state"
	}
	stateDir := flag.String("state-dir", defaultStateDir, "Private directory for persistent server settings")
	agentSocket := flag.String("agent-socket", volumeagent.SocketPath, "Privileged volume agent Unix socket")
	flag.Parse()

	if os.Geteuid() == 0 {
		log.Fatal("satronix-api must run as an unprivileged user")
	}
	if *webRoot != "" {
		index, err := os.Stat(filepath.Join(*webRoot, "index.html"))
		if err != nil || !index.Mode().IsRegular() {
			log.Fatal("web root must contain index.html")
		}
	}

	authentication, err := auth.Open(*stateDir)
	if err != nil {
		log.Fatalf("Unable to open administrator settings: %v", err)
	}
	defer authentication.Close()
	root := os.DirFS("/")
	sampler := status.NewSampler(root)
	client := volumeagent.NewClient(*agentSocket)
	var tlsCtrl *tlsController
	baseHandler := newHandlerWithTLS(sampler.Snapshot, func() ([]status.InstalledPackage, error) {
		return status.ReadInstalledPackages(root)
	}, storage.Read, *webRoot, authentication, client, func() {
		if tlsCtrl != nil {
			tlsCtrl.TriggerReload()
		}
	})
	tlsCtrl = newTLSController(*address, tlsadmin.ManagedConfigPath, baseHandler, client)
	tlsCtrl.Start()
	defer tlsCtrl.Close()
	server := &http.Server{
		Addr:              *address,
		Handler:           tlsCtrl.WrapHTTP(baseHandler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       75 * time.Second,
	}
	log.Printf("satronix-api listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
