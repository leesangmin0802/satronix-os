package systemadmin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

type fakeLogBackend struct {
	*fakeBackend
	entries   []LogEntry
	lastQuery LogQuery
}

func (f *fakeLogBackend) ObserveLogs(_ context.Context, q LogQuery) ([]LogEntry, bool, error) {
	f.lastQuery = q
	return f.entries, false, nil
}

func TestLogQueryValidationAndJournalParsing(t *testing.T) {
	q, err := ParseLogQuery(url.Values{})
	if err != nil || q.Source != "all" || q.Level != "all" || q.Limit != DefaultLogLimit {
		t.Fatalf("unexpected default log query: %+v err=%v", q, err)
	}
	if _, err := ParseLogQuery(url.Values{"source": {"/etc/passwd"}}); storage.ErrorCode(err) != "invalid_log_source" {
		t.Fatalf("expected invalid_log_source, got %v", err)
	}
	if _, err := ParseLogQuery(url.Values{"level": {"trace"}}); storage.ErrorCode(err) != "invalid_log_level" {
		t.Fatalf("expected invalid_log_level, got %v", err)
	}
	if _, err := ParseLogQuery(url.Values{"q": {"bad\nline"}}); storage.ErrorCode(err) != "invalid_request" {
		t.Fatalf("expected invalid_request for control char, got %v", err)
	}

	args := JournalctlArgs(LogQuery{Source: "ssh", Level: "warning", Limit: 120}, 120)
	for _, want := range []string{"-p", "warning", "-u", "ssh.service", "-u", "sshd.service", "-n", "120"} {
		if !slices.Contains(args, want) {
			t.Fatalf("expected arg %q in %v", want, args)
		}
	}

	raw := strings.Join([]string{
		`{"__REALTIME_TIMESTAMP":"1766400000000000","PRIORITY":"3","_SYSTEMD_UNIT":"satronix-api.service","MESSAGE":"login failed password=supersecret satronix_session=abc123"}`,
		`{"__REALTIME_TIMESTAMP":"1766400001000000","PRIORITY":"6","SYSLOG_IDENTIFIER":"sshd","MESSAGE":[116,101,115,116]}`,
		`{"__REALTIME_TIMESTAMP":"1766400002000000","PRIORITY":"4","_SYSTEMD_UNIT":"kernel","MESSAGE":"-----BEGIN PRIVATE KEY-----\nSECRET\n-----END PRIVATE KEY-----"}`,
	}, "\n")
	entries, truncated := ParseJournalJSONLines(raw, LogQuery{Source: "all", Level: "all", Limit: 2})
	if !truncated || len(entries) != 2 {
		t.Fatalf("expected truncated=true len=2, got truncated=%t len=%d", truncated, len(entries))
	}
	if strings.Contains(entries[0].Message, "supersecret") || strings.Contains(entries[0].Message, "abc123") {
		t.Fatalf("expected secret redaction, got %q", entries[0].Message)
	}
	if entries[0].Level != "err" || entries[1].Message != "test" {
		t.Fatalf("unexpected parsed entries: %+v", entries)
	}

	allEntries, _ := ParseJournalJSONLines(raw, LogQuery{Source: "all", Level: "all", Limit: 10, Query: "KEY"})
	if len(allEntries) != 1 || !strings.Contains(allEntries[0].Message, "[REDACTED PRIVATE KEY]") {
		t.Fatalf("expected PEM redaction and query match, got %+v", allEntries)
	}

	backend := &fakeLogBackend{
		fakeBackend: newFakeBackend(),
		entries:     []LogEntry{{Timestamp: "2026-12-22T15:00:00Z", Unit: "ssh.service", Level: "info", Priority: 6, Message: "accepted"}},
	}
	mgr, err := Open(t.TempDir(), backend)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	h := Handler(mgr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/system/logs?source=ssh&level=info&limit=50&q=accepted", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"accepted"`) || backend.lastQuery.Source != "ssh" {
		t.Fatalf("unexpected logs handler response code=%d body=%s query=%+v", rec.Code, rec.Body.String(), backend.lastQuery)
	}
}
