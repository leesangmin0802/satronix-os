//go:build linux

package systemadmin

import (
	"context"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const journalctlBinary = "/usr/bin/journalctl"

func (LinuxBackend) ObserveLogs(ctx context.Context, q LogQuery) ([]LogEntry, bool, error) {
	fetchLimit := q.Limit
	if q.Query != "" {
		fetchLimit = min(max(q.Limit*4, 500), 2000)
	}
	args := JournalctlArgs(q, fetchLimit)
	out, err := commandOutput(ctx, 8*time.Second, journalctlBinary, args...)
	if err != nil {
		return nil, false, storage.Failed("logs_unavailable")
	}
	entries, truncated := ParseJournalJSONLines(out, q)
	return entries, truncated, nil
}
