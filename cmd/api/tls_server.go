package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
)

type tlsController struct {
	mu           sync.Mutex
	configPath   string
	bindHost     string
	baseHandler  http.Handler
	challengeSvc tlsService
	cfg          tlsadmin.APIConfig
	cert         *tls.Certificate
	certKeyHash  string
	httpsServer  *http.Server
	httpsPort    int
	acmeServer   *http.Server
	wake         chan struct{}
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
}

func newTLSController(bindAddr, configPath string, baseHandler http.Handler, challengeSvc tlsService) *tlsController {
	host, _, err := net.SplitHostPort(bindAddr)
	if err != nil {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithCancel(context.Background())
	ctrl := &tlsController{
		configPath:   configPath,
		bindHost:     host,
		baseHandler:  baseHandler,
		challengeSvc: challengeSvc,
		wake:         make(chan struct{}, 1),
		ctx:          ctx,
		cancel:       cancel,
	}
	return ctrl
}

func (c *tlsController) Start() {
	c.sync()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-c.wake:
				time.Sleep(300 * time.Millisecond)
				c.sync()
			case <-ticker.C:
				c.sync()
			}
		}
	}()
}

func (c *tlsController) TriggerReload() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *tlsController) Close() {
	c.cancel()
	c.wg.Wait()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopHTTPSLocked()
	c.stopACMELocked()
}

func (c *tlsController) WrapHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token, ok := strings.CutPrefix(r.URL.Path, "/.well-known/acme-challenge/"); ok && token != "" && !strings.Contains(token, "/") {
			if c.challengeSvc != nil {
				if resp, err := c.challengeSvc.TLSChallenge(r.Context(), token); err == nil && resp != "" {
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					_, _ = w.Write([]byte(resp))
					return
				}
			}
			http.NotFound(w, r)
			return
		}
		if r.TLS == nil && r.URL.Path != "/api/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			c.mu.Lock()
			redirect := c.cfg.Enabled && c.cfg.RedirectHTTP && c.httpsServer != nil
			port := c.httpsPort
			c.mu.Unlock()
			if redirect && port > 0 {
				host := r.Host
				if h, _, err := net.SplitHostPort(r.Host); err == nil {
					host = h
				}
				targetHost := host
				if port != 443 {
					targetHost = net.JoinHostPort(host, strconv.Itoa(port))
				}
				http.Redirect(w, r, "https://"+targetHost+r.URL.RequestURI(), http.StatusTemporaryRedirect)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (c *tlsController) sync() {
	raw, err := os.ReadFile(c.configPath)
	if err != nil {
		return
	}
	var next tlsadmin.APIConfig
	if err := json.Unmarshal(raw, &next); err != nil {
		return
	}

	var loaded *tls.Certificate
	var hash string
	if next.Enabled {
		certData, err1 := os.ReadFile(next.CertPath)
		keyData, err2 := os.ReadFile(next.KeyPath)
		if err1 == nil && err2 == nil {
			pair, err := tls.X509KeyPair(certData, keyData)
			if err == nil {
				loaded = &pair
				hash = tlsadmin.SHA256Hex(certData) + ":" + tlsadmin.SHA256Hex(keyData)
			} else {
				log.Printf("unable to load TLS key pair: %v", err)
			}
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = next
	if loaded != nil {
		c.cert = loaded
		c.certKeyHash = hash
	}

	wantHTTPS := next.Enabled && c.cert != nil && next.HTTPSPort > 0
	if !wantHTTPS {
		c.stopHTTPSLocked()
	} else if c.httpsServer == nil || c.httpsPort != next.HTTPSPort {
		c.stopHTTPSLocked()
		c.startHTTPSLocked(next.HTTPSPort)
	}

	wantHTTP80 := next.ChallengeActive || (wantHTTPS && next.RedirectHTTP)
	if !wantHTTP80 {
		c.stopACMELocked()
	} else if c.acmeServer == nil {
		c.startACMELocked()
	}
}

func (c *tlsController) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cert == nil {
		return nil, os.ErrNotExist
	}
	return c.cert, nil
}

func (c *tlsController) startHTTPSLocked(port int) {
	addr := net.JoinHostPort(c.bindHost, strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("HTTPS listen failed on %s: %v", addr, err)
		return
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           c.WrapHTTP(c.baseHandler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       75 * time.Second,
		MaxHeaderBytes:    64 << 10,
		TLSConfig: &tls.Config{
			MinVersion:     tls.VersionTLS12,
			GetCertificate: c.getCertificate,
		},
	}
	c.httpsServer = srv
	c.httpsPort = port
	log.Printf("satronix-api HTTPS listening on %s", addr)
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTPS server stopped: %v", err)
		}
	}()
}

func (c *tlsController) stopHTTPSLocked() {
	if c.httpsServer == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = c.httpsServer.Shutdown(ctx)
	c.httpsServer = nil
	c.httpsPort = 0
}

func (c *tlsController) startACMELocked() {
	addr := net.JoinHostPort(c.bindHost, strconv.Itoa(tlsadmin.ACMEHTTPPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("HTTP-01 / redirect listen skipped on %s: %v", addr, err)
		return
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           c.WrapHTTP(c.baseHandler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	c.acmeServer = srv
	log.Printf("satronix-api ACME/redirect listening on %s", addr)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("ACME/redirect server stopped: %v", err)
		}
	}()
}

func (c *tlsController) stopACMELocked() {
	if c.acmeServer == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = c.acmeServer.Shutdown(ctx)
	c.acmeServer = nil
}
