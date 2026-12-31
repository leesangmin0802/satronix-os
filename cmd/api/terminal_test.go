package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
)

type fakeTerminalAgentService struct {
	fakeVolumes
	agentWSURL string
}

func (f *fakeTerminalAgentService) SystemOverview(context.Context) (systemadmin.Overview, error) {
	return systemadmin.Overview{}, nil
}
func (f *fakeTerminalAgentService) SystemSSH(context.Context) (systemadmin.SSHStatus, error) {
	return systemadmin.SSHStatus{Available: true, Enabled: true, Port: 22}, nil
}
func (f *fakeTerminalAgentService) ApplySystemSSH(_ context.Context, req systemadmin.SSHRequest) (systemadmin.SSHStatus, error) {
	return systemadmin.SSHStatus{Available: true, Enabled: req.Enabled, Port: req.Port}, nil
}
func (f *fakeTerminalAgentService) SystemTime(context.Context) (systemadmin.TimeStatus, error) {
	return systemadmin.TimeStatus{Available: true, Timezone: "Asia/Seoul"}, nil
}
func (f *fakeTerminalAgentService) ApplySystemTime(_ context.Context, req systemadmin.TimeRequest) (systemadmin.TimeStatus, error) {
	return systemadmin.TimeStatus{Available: true, Timezone: req.Timezone}, nil
}
func (f *fakeTerminalAgentService) ExternalDevices(context.Context) (systemadmin.ExternalDevicesSnapshot, error) {
	return systemadmin.ExternalDevicesSnapshot{Available: true}, nil
}
func (f *fakeTerminalAgentService) SystemLogs(context.Context, systemadmin.LogQuery) (systemadmin.LogsSnapshot, error) {
	return systemadmin.LogsSnapshot{Available: true}, nil
}
func (f *fakeTerminalAgentService) DialSystemTerminal(ctx context.Context) (*websocket.Conn, error) {
	conn, _, err := websocket.Dial(ctx, f.agentWSURL, nil)
	return conn, err
}

func TestWebTerminalTicketAndWebSocketBridge(t *testing.T) {
	agentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = wsjson.Write(ctx, conn, systemadmin.TerminalMessage{Type: "output", Data: "HELLO! SATRONIX OS\r\n"})
		for {
			var msg systemadmin.TerminalMessage
			if err := wsjson.Read(ctx, conn, &msg); err != nil {
				return
			}
			if msg.Type == "input" {
				_ = wsjson.Write(ctx, conn, systemadmin.TerminalMessage{Type: "output", Data: "echo:" + msg.Data})
			}
		}
	}))
	defer agentSrv.Close()

	svc := &fakeTerminalAgentService{
		agentWSURL: strings.Replace(agentSrv.URL, "http://", "ws://", 1),
	}
	handler := newHandler(
		testStatus,
		testPackages,
		func(context.Context) (storage.Inventory, error) { return storage.Inventory{SystemIdentified: true}, nil },
		"",
		authenticationForTest(t),
		svc,
	)

	// Unauthenticated ticket request must return 401.
	assertCode(t, request(handler, http.MethodPost, "/api/system/terminal/ticket", `{"currentPassword":"admin"}`, nil), 401)

	ready := rotate(t, handler, login(t, handler, "admin"))

	// Wrong admin password must be rejected with 400/403 (not 200).
	badRec := request(handler, http.MethodPost, "/api/system/terminal/ticket", `{"currentPassword":"wrong-password"}`, ready)
	if badRec.Code == http.StatusOK {
		t.Fatalf("expected failure for wrong password, got 200")
	}

	// rotate() sets password to fixturePassword.
	okRec := request(handler, http.MethodPost, "/api/system/terminal/ticket", `{"currentPassword":"`+fixturePassword+`"}`, ready)
	assertCode(t, okRec, 200)
	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &ticketResp); err != nil || len(ticketResp.Ticket) < 32 {
		t.Fatalf("invalid ticket response: %v body=%s", err, okRec.Body.String())
	}

	apiSrv := httptest.NewServer(handler)
	defer apiSrv.Close()
	wsBase := strings.Replace(apiSrv.URL, "http://", "ws://", 1) + "/api/system/terminal/ws"

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	headers := make(http.Header)
	headers.Set("Cookie", ready.Name+"="+ready.Value)

	// Missing ticket must fail.
	if conn, resp, err := websocket.Dial(ctx, wsBase, &websocket.DialOptions{HTTPHeader: headers}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		if conn != nil {
			conn.CloseNow()
		}
		t.Fatalf("expected 403 without ticket, got err=%v resp=%v", err, resp)
	}

	// Valid ticket bridges PTY output and input.
	conn, _, err := websocket.Dial(ctx, wsBase+"?ticket="+ticketResp.Ticket, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	defer conn.CloseNow()

	var greeting systemadmin.TerminalMessage
	if err := wsjson.Read(ctx, conn, &greeting); err != nil || !strings.Contains(greeting.Data, "SATRONIX OS") {
		t.Fatalf("unexpected greeting: %+v err=%v", greeting, err)
	}
	if err := wsjson.Write(ctx, conn, systemadmin.TerminalMessage{Type: "input", Data: "uname -a\r"}); err != nil {
		t.Fatalf("write input failed: %v", err)
	}
	var echoed systemadmin.TerminalMessage
	if err := wsjson.Read(ctx, conn, &echoed); err != nil || echoed.Data != "echo:uname -a\r" {
		t.Fatalf("unexpected echoed output: %+v err=%v", echoed, err)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "done")

	// Single-use ticket cannot be replayed.
	if conn2, resp2, err2 := websocket.Dial(ctx, wsBase+"?ticket="+ticketResp.Ticket, &websocket.DialOptions{HTTPHeader: headers}); err2 == nil || resp2 == nil || resp2.StatusCode != http.StatusForbidden {
		if conn2 != nil {
			conn2.CloseNow()
		}
		t.Fatalf("replayed ticket should return 403, got err=%v resp=%v", err2, resp2)
	}
}
