package filemanager

import (
	"testing"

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
