//go:build linux

package filemanager

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

func fixture(t *testing.T) (*Manager, *access, string) {
	t.Helper()
	share := sharing.Share{ID: "c8542ab0-5f84-40ad-9bdb-171ffc17ee15", Name: "Files", VolumeID: "9a9e1703-2094-44bf-a685-0f17a7108e98", Recycle: true}
	catalog := func(context.Context) ([]sharing.Share, []sharing.Volume) {
		return []sharing.Share{share}, []sharing.Volume{{ID: share.VolumeID, Name: "Data"}}
	}
	dbdir := t.TempDir()
	m, err := Open(dbdir, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if m.Snapshot(context.Background()).Enabled {
		t.Fatal("enabled by default")
	}
	if _, err = m.acquire(context.Background(), share.ID); storage.ErrorCode(err) != "file_disabled" {
		t.Fatal(err)
	}
	if err = m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = Open(dbdir, catalog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if state := m.Snapshot(context.Background()); !state.Enabled || len(state.Shares) != 1 {
		t.Fatalf("state %+v", state)
	}
	root := t.TempDir()
	fd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	if err = os.Mkdir(filepath.Join(root, ".recycle"), 0700); err != nil {
		t.Fatal(err)
	}
	a := &access{Context: context.Background(), generation: m.generation, root: fd, gid: os.Getgid(), share: share, write: true}
	return m, a, root
}
func TestConfinementAndFileActions(t *testing.T) {
	m, a, root := fixture(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"outside-link": outside, "inside-link": "regular", "directory-link": filepath.Dir(outside)} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "regular"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(root, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside", outside, "outside-link", "inside-link", "hardlink", "fifo"} {
		if f, err := a.readFile(name); err == nil {
			f.Close()
			t.Fatalf("opened %q", name)
		}
	}
	if _, err := a.list("directory-link", 0); err == nil {
		t.Fatal("listed symlink")
	}
	listing, err := a.list("", 0)
	if err != nil || len(listing.Entries) != 7 {
		t.Fatalf("listing: %+v %v", listing, err)
	}
	for _, entry := range listing.Entries {
		if entry.Name == "hardlink" && entry.Kind != "blocked" {
			t.Fatal(entry)
		}
	}
	file, err := a.readFile("regular")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil || string(data) != "hello" {
		t.Fatal(string(data), err)
	}
	if os.Geteuid() != 0 {
		t.Skip("remaining management operations use the root agent's ownership")
	}
	if err := m.commit(a, func() error { return a.perform(Action{Action: "mkdir", Path: "folder"}) }); err != nil {
		t.Fatal(err)
	}
	if err := a.perform(Action{Action: "move", Path: "regular", Destination: "folder/renamed"}); err != nil {
		t.Fatal(err)
	}
	if err := a.perform(Action{Action: "delete", Path: "folder"}); err != nil {
		t.Fatal(err)
	}
	trash, err := os.ReadDir(filepath.Join(root, ".recycle"))
	if err != nil || len(trash) != 1 {
		t.Fatal(trash, err)
	}
	if err := a.perform(Action{Action: "move", Path: ".recycle/" + trash[0].Name() + "/folder", Destination: "restored"}); err != nil {
		t.Fatal(err)
	}
	if bytes, err := os.ReadFile(filepath.Join(root, "restored", "renamed")); err != nil || string(bytes) != "hello" {
		t.Fatal(string(bytes), err)
	}
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := m.commit(a, func() error { t.Fatal("old generation published"); return nil }); storage.ErrorCode(err) != "file_disabled" {
		t.Fatal(err)
	}
}
func TestAtomicUpload(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("atomic publication uses the root agent capability")
	}
	m, a, root := fixture(t)
	if err := m.upload(a, "새 파일.txt", strings.NewReader("payload"), 7); err != nil {
		t.Fatal(err)
	}
	if err := m.upload(a, "새 파일.txt", strings.NewReader("overwrite"), 9); storage.ErrorCode(err) != "file_exists" {
		t.Fatal(err)
	}
	if err := m.upload(a, "incomplete", strings.NewReader("partial"), 20); err == nil {
		t.Fatal("incomplete upload accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "incomplete")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(filepath.Join(root, "새 파일.txt"))
	if err != nil || string(bytes) != "payload" {
		t.Fatal(string(bytes), err)
	}
}
