package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/status"
)

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func newHandler(readStatus func() status.Snapshot, readPackages func() ([]status.InstalledPackage, error), webRoot string) http.Handler {
	mux := http.NewServeMux()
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
	mux.HandleFunc("GET /api/", http.NotFound)
	if webRoot != "" {
		mux.Handle("GET /", http.FileServer(http.Dir(webRoot)))
	}
	return mux
}

func main() {
	address := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	webRoot := flag.String("web-root", "", "Directory containing the built web UI")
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

	root := os.DirFS("/")
	sampler := status.NewSampler(root)
	server := &http.Server{
		Addr: *address,
		Handler: newHandler(sampler.Snapshot, func() ([]status.InstalledPackage, error) {
			return status.ReadInstalledPackages(root)
		}, *webRoot),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("satronix-api listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
