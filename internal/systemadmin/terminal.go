package systemadmin

import (
	"context"
	"net/http"

	"github.com/coder/websocket"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

// TerminalMessage is the JSON frame exchanged over the terminal WebSocket.
type TerminalMessage struct {
	Type string `json:"type"`           // "input" | "resize" | "output" | "exit"
	Data string `json:"data,omitempty"` // UTF-8 terminal payload
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
	Code int    `json:"code,omitempty"`
}

// TerminalBackend runs an interactive PTY shell attached to an accepted WebSocket connection.
type TerminalBackend interface {
	ServeTerminal(ctx context.Context, conn *websocket.Conn) error
}

func (m *Manager) ServeTerminalHTTP(w http.ResponseWriter, r *http.Request) {
	term, ok := m.backend.(TerminalBackend)
	if !ok {
		Reply(w, 0, nil, storage.Failed("terminal_unavailable"))
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(16384)
	defer conn.CloseNow()
	_ = term.ServeTerminal(r.Context(), conn)
}
