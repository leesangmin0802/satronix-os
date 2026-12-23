package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/leesangmin0802/satronix-os/internal/auth"
)

func validWebSocketRequest(r *http.Request, authentication *auth.Service) bool {
	if secFetch := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); secFetch != "" && secFetch != "same-origin" && secFetch != "none" {
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host) {
			return false
		}
		if r.TLS != nil && parsed.Scheme != "https" {
			return false
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return false
		}
	}
	session := authentication.SessionForRequest(r)
	return session.Authenticated && !session.MustChangePassword && !session.FileUser
}

const maxConcurrentWebSockets = 24

var activeWebSockets atomic.Int64

func streamJobEvents[J any](
	w http.ResponseWriter,
	r *http.Request,
	authentication *auth.Service,
	fetch func(context.Context) (J, error),
	updatedAt func(J) time.Time,
	terminal func(J) bool,
	closeReason string,
) {
	if !validWebSocketRequest(r, authentication) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if activeWebSockets.Add(1) > maxConcurrentWebSockets {
		activeWebSockets.Add(-1)
		http.Error(w, "Too Many Connections", http.StatusTooManyRequests)
		return
	}
	defer activeWebSockets.Add(-1)
	connection, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	connection.SetReadLimit(1024)
	defer connection.CloseNow()
	ctx := connection.CloseRead(r.Context())
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var updated time.Time
	for {
		session := authentication.SessionForRequest(r)
		if !session.Authenticated || session.MustChangePassword || session.FileUser {
			_ = connection.Close(websocket.StatusPolicyViolation, "session expired")
			return
		}
		job, err := fetch(ctx)
		if err != nil {
			return
		}
		ts := updatedAt(job)
		if !ts.Equal(updated) {
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = wsjson.Write(writeCtx, connection, job)
			cancel()
			if err != nil {
				return
			}
			updated = ts
		}
		if terminal(job) {
			_ = connection.Close(websocket.StatusNormalClosure, closeReason)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
