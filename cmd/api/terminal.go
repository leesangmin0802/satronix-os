package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
)

type terminalDialService interface {
	DialSystemTerminal(ctx context.Context) (*websocket.Conn, error)
}

type terminalTicket struct {
	sessionToken string
	expiresAt    time.Time
}

type terminalTicketStore struct {
	mu      sync.Mutex
	tickets map[string]terminalTicket
}

func newTerminalTicketStore() *terminalTicketStore {
	return &terminalTicketStore{tickets: make(map[string]terminalTicket)}
}

func (s *terminalTicketStore) issue(sessionToken string) (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw[:])
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.tickets {
		if now.After(v.expiresAt) {
			delete(s.tickets, k)
		}
	}
	s.tickets[id] = terminalTicket{
		sessionToken: sessionToken,
		expiresAt:    now.Add(45 * time.Second),
	}
	return id, nil
}

func (s *terminalTicketStore) consume(id, sessionToken string) bool {
	if id == "" || sessionToken == "" {
		return false
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tickets[id]
	delete(s.tickets, id)
	if !ok || now.After(t.expiresAt) {
		return false
	}
	return t.sessionToken == sessionToken
}

func registerTerminal(mux *http.ServeMux, authentication *auth.Service, service systemService) {
	dialer, _ := service.(terminalDialService)
	tickets := newTerminalTicketStore()

	mux.HandleFunc("POST /api/system/terminal/ticket", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			CurrentPassword string `json:"currentPassword"`
		}
		if !auth.ReadJSONRequest(w, r, &req) {
			return
		}
		token := auth.TokenFromRequest(r)
		if err := authentication.VerifyAdminPassword(token, req.CurrentPassword); err != nil {
			var locked auth.LockedError
			if errors.As(err, &locked) {
				w.Header().Set("Retry-After", strconv.Itoa(locked.RetryAfter))
				systemadmin.Reply(w, 0, nil, storage.Failed("login_locked"))
				return
			}
			systemadmin.Reply(w, 0, nil, storage.Failed("power_password_invalid"))
			return
		}
		if dialer == nil {
			systemadmin.Reply(w, 0, nil, storage.Failed("terminal_unavailable"))
			return
		}
		ticket, err := tickets.issue(token)
		if err != nil {
			systemadmin.Reply(w, 0, nil, storage.Failed("terminal_unavailable"))
			return
		}
		log.Printf("system: web terminal ticket issued ip=%q", auth.NormalizeClientIP(r.RemoteAddr))
		systemadmin.Reply(w, http.StatusOK, map[string]string{"ticket": ticket}, nil)
	})

	mux.HandleFunc("GET /api/system/terminal/ws", func(w http.ResponseWriter, r *http.Request) {
		if !validWebSocketRequest(r, authentication) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		ticket := r.URL.Query().Get("ticket")
		if !tickets.consume(ticket, auth.TokenFromRequest(r)) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if dialer == nil {
			http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
			return
		}
		if activeWebSockets.Add(1) > maxConcurrentWebSockets {
			activeWebSockets.Add(-1)
			http.Error(w, "Too Many Connections", http.StatusTooManyRequests)
			return
		}
		defer activeWebSockets.Add(-1)

		clientConn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		clientConn.SetReadLimit(16384)
		defer clientConn.CloseNow()

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		agentConn, err := dialer.DialSystemTerminal(ctx)
		if err != nil {
			_ = clientConn.Close(websocket.StatusInternalError, "terminal unavailable")
			return
		}
		agentConn.SetReadLimit(256 * 1024)
		defer agentConn.CloseNow()

		done := make(chan struct{}, 2)
		pipe := func(dst, src *websocket.Conn) {
			defer func() { done <- struct{}{} }()
			for {
				msgType, data, readErr := src.Read(ctx)
				if readErr != nil {
					return
				}
				wCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
				writeErr := dst.Write(wCtx, msgType, data)
				wCancel()
				if writeErr != nil {
					return
				}
			}
		}
		go pipe(agentConn, clientConn)
		go pipe(clientConn, agentConn)
		<-done
		cancel()
		_ = clientConn.Close(websocket.StatusNormalClosure, "closed")
		_ = agentConn.Close(websocket.StatusNormalClosure, "closed")
	})
}
