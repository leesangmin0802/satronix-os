package filemanager

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func TestPathValidation(t *testing.T) {
	for _, p := range []string{"", "공유 파일/보고서.txt", ".recycle/web-2026/report.txt", "a/.hidden"} {
		if !ValidPath(p) {
			t.Errorf("rejected %q", p)
		}
	}
	for _, p := range []string{"/etc/passwd", "../private", "folder/../../etc", "folder//file", "folder/./file", "folder/", `..\file`, "bad\x00name", "bad\nname", string([]byte{0xff})} {
		if ValidPath(p) {
			t.Errorf("accepted %q", p)
		}
	}
	id := "c8542ab0-5f84-40ad-9bdb-171ffc17ee15"
	for _, a := range []Action{{ShareID: id, Action: "delete", Path: "folder/file", Confirmation: "file"}, {ShareID: id, Action: "delete", Path: ".recycle", Confirmation: ".recycle"}, {ShareID: id, Action: "move", Path: "folder", Destination: "folder/child"}, {ShareID: id, Action: "move", Path: "file", Destination: "../file"}} {
		if a.Validate() == nil {
			t.Errorf("accepted %+v", a)
		}
	}
	if code := storage.ErrorCode((Action{ShareID: id, Action: "delete", Path: "file", Confirmation: "other"}).Validate()); code != "confirmation_required" {
		t.Fatal(code)
	}
}

func TestQuotaAndThrottle(t *testing.T) {
	if QuotaExceeded(500_000, 400_000, 0) {
		t.Fatal("unlimited quota should never exceed")
	}
	if QuotaExceeded(600_000, 400_000, 1) {
		t.Fatal("exact 1 MB should be allowed")
	}
	if !QuotaExceeded(600_000, 400_001, 1) {
		t.Fatal("exceeding 1 MB should be blocked")
	}
	if status := StatusFor(storage.Failed("file_quota_exceeded")); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("unexpected status %d", status)
	}
	if !ValidSFTPPort(2222) || !ValidSFTPPort(2022) || ValidSFTPPort(22) || ValidSFTPPort(8080) || ValidSFTPPort(70000) {
		t.Fatal("unexpected ValidSFTPPort result")
	}

	payload := bytes.Repeat([]byte("a"), 24*1000)
	start := time.Now()
	r := newThrottledReader(context.Background(), bytes.NewReader(payload), 200) // ~200 KB/s => ~120ms for 24KB
	got, err := io.ReadAll(r)
	if err != nil || len(got) != len(payload) {
		t.Fatalf("read failed: len=%d err=%v", len(got), err)
	}
	if elapsed := time.Since(start); elapsed < 70*time.Millisecond {
		t.Fatalf("expected throttled duration >= 70ms, got %v", elapsed)
	}
}
