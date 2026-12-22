//go:build linux

package backupadmin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

const repositoryDirectory = "satronix-backup"
const resticDirectory = "repository"

type marker struct {
	Version  int    `json:"version"`
	ID       string `json:"id"`
	FSUUID   string `json:"fsUuid"`
	ResticID string `json:"resticId"`
}

func safeTree(root string) error {
	if err := privateDirectory(root); err != nil {
		return err
	}
	var rootStat unix.Stat_t
	if unix.Lstat(root, &rootStat) != nil {
		return storage.Failed("backup_unsafe_path")
	}
	// The mounted repository is private to the agent. Reject links, foreign
	// ownership, nested mounts and special files before invoking restic.
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		var stat unix.Stat_t
		if unix.Lstat(path, &stat) != nil || stat.Uid != 0 || stat.Mode&0022 != 0 || stat.Dev != rootStat.Dev {
			return storage.Failed("backup_unsafe_path")
		}
		switch stat.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			return nil
		case unix.S_IFREG:
			if stat.Nlink == 1 {
				return nil
			}
		}
		return storage.Failed("backup_unsafe_path")
	})
	if err != nil {
		return storage.Failed("backup_unsafe_path")
	}
	return nil
}
func readMarker(root string) (marker, error) {
	var result marker
	if err := privateDirectory(root); err != nil {
		return result, err
	}
	name := filepath.Join(root, "metadata.json")
	var stat unix.Stat_t
	if unix.Lstat(name, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Mode&0077 != 0 || stat.Nlink != 1 || stat.Size > 4096 {
		return result, storage.Failed("backup_invalid_repository")
	}
	data, err := os.ReadFile(name)
	if err != nil || json.Unmarshal(data, &result) != nil || result.Version != 1 || !storage.ValidJobID(result.ID) || !storage.ValidJobID(result.FSUUID) || !ValidSnapshotID(result.ResticID) {
		return result, storage.Failed("backup_invalid_repository")
	}
	return result, nil
}
func writeMarker(root string, m marker) error {
	file, err := os.OpenFile(filepath.Join(root, "metadata.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(m)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	return err
}
func resticCommand(ctx context.Context, root, key string, args ...string) *exec.Cmd {
	parameters := []string{"--repo", filepath.Join(root, resticDirectory), "--password-file", key, "--no-cache", "--json"}
	parameters = append(parameters, args...)
	cmd := exec.CommandContext(ctx, "/usr/bin/restic", parameters...)
	cmd.Env = append([]string{}, "LC_ALL=C", "RESTIC_PROGRESS_FPS=2", "PATH=/usr/bin:/usr/sbin:/bin:/sbin")
	cmd.Stderr = io.Discard
	return cmd
}
func resticOutput(ctx context.Context, root, key string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := resticCommand(ctx, root, key, args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, storage.Failed("backup_engine_unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(pipe, 32<<20+1))
	if err != nil || len(data) > 32<<20 {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, storage.Failed("backup_repository_too_large")
	}
	if err = cmd.Wait(); err != nil {
		return nil, storage.Failed("backup_engine_failed")
	}
	return data, nil
}
func resticID(ctx context.Context, root, key string) (string, error) {
	data, err := resticOutput(ctx, root, key, "cat", "config")
	if err != nil {
		return "", storage.Failed("backup_invalid_key")
	}
	var config struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(data, &config) != nil || !ValidSnapshotID(config.ID) {
		return "", storage.Failed("backup_invalid_repository")
	}
	return config.ID, nil
}
func verifyRepository(ctx context.Context, root, key string, repo Repository) error {
	if err := safeTree(root); err != nil {
		return err
	}
	metadata, err := readMarker(root)
	if err != nil {
		return err
	}
	if metadata.ID != repo.ID || metadata.FSUUID != repo.FSUUID || metadata.ResticID != repo.ResticID {
		return storage.Failed("backup_repository_changed")
	}
	id, err := resticID(ctx, root, key)
	if err != nil {
		return err
	}
	if id != metadata.ResticID {
		return storage.Failed("backup_repository_changed")
	}
	return nil
}
func repoCapacity(root string, repo *Repository) {
	var stat unix.Statfs_t
	if unix.Statfs(root, &stat) == nil {
		repo.CapacityBytes = stat.Blocks * uint64(stat.Bsize)
		repo.AvailableBytes = stat.Bavail * uint64(stat.Bsize)
	}
}

type resticSnapshot struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Paths   []string  `json:"paths"`
	Tags    []string  `json:"tags"`
	Summary struct {
		TotalBytes uint64 `json:"total_bytes_processed"`
		TotalFiles uint64 `json:"total_files_processed"`
	} `json:"summary"`
}

func snapshots(ctx context.Context, root, key string) ([]Snapshot, error) {
	data, err := resticOutput(ctx, root, key, "snapshots")
	if err != nil {
		return nil, err
	}
	var records []resticSnapshot
	if json.Unmarshal(data, &records) != nil {
		return nil, storage.Failed("backup_invalid_repository")
	}
	result := []Snapshot{}
	for _, record := range records {
		if !ValidSnapshotID(record.ID) || len(record.Paths) != 1 {
			continue
		}
		var id, name string
		complete := false
		for _, tag := range record.Tags {
			if tag == "satronix-complete" {
				complete = true
			}
			if value, ok := strings.CutPrefix(tag, "satronix-share:"); ok {
				id = value
			}
			if value, ok := strings.CutPrefix(tag, "satronix-name:"); ok {
				name = value
			}
		}
		if !complete || !storage.ValidJobID(id) || name == "" || !validSnapshotPath(record.Paths[0], id) {
			continue
		}
		result = append(result, Snapshot{ID: record.ID, Time: record.Time, ShareID: id, ShareName: name, Path: record.Paths[0], TotalBytes: record.Summary.TotalBytes, Files: record.Summary.TotalFiles})
	}
	return result, nil
}
func (b LinuxBackend) Prepare(ctx context.Context, repo Repository, job Job, key string, stage func(string)) (Repository, error) {
	target, err := b.prepareTarget(ctx, repo, job, stage)
	if err != nil {
		return repo, err
	}
	stage("initializing")
	err = b.withMount(ctx, target, func(mount string) error {
		root := filepath.Join(mount, repositoryDirectory)
		if _, err := os.Lstat(root); err == nil {
			metadata, err := readMarker(root)
			if err != nil || metadata.ID != repo.ID || metadata.FSUUID != repo.FSUUID {
				return storage.Failed("backup_repository_exists")
			}
			repo.ResticID = metadata.ResticID
			if err = verifyRepository(ctx, root, key, repo); err != nil {
				return err
			}
		} else if !isMissing(err) {
			return storage.Failed("backup_unsafe_path")
		} else {
			temporary := filepath.Join(mount, ".satronix-backup-init-"+repo.ID)
			if err := os.Mkdir(temporary, 0700); err != nil {
				if job.Action != "retry-prepare" || !os.IsExist(err) || safeTree(temporary) != nil {
					return storage.Failed("backup_repository_exists")
				}
				if err = os.RemoveAll(temporary); err != nil {
					return storage.Failed("backup_repository_exists")
				}
				if err = os.Mkdir(temporary, 0700); err != nil {
					return storage.Failed("backup_repository_exists")
				}
			}
			defer os.RemoveAll(temporary)
			if _, err := resticOutput(ctx, temporary, key, "init"); err != nil {
				return err
			}
			id, err := resticID(ctx, temporary, key)
			if err != nil {
				return err
			}
			repo.ResticID = id
			if err = writeMarker(temporary, marker{Version: 1, ID: repo.ID, FSUUID: repo.FSUUID, ResticID: id}); err != nil {
				return err
			}
			if err = unix.Renameat2(unix.AT_FDCWD, temporary, unix.AT_FDCWD, root, unix.RENAME_NOREPLACE); err != nil {
				return storage.Failed("backup_repository_exists")
			}
		}
		repo.Snapshots, err = snapshots(ctx, root, key)
		if err != nil {
			return err
		}
		repoCapacity(root, &repo)
		return nil
	})
	if err == nil {
		repo.Ready = true
		repo.Error = ""
		repo.UpdatedAt = time.Now().UTC()
	}
	return repo, err
}
func (b LinuxBackend) Import(ctx context.Context, job Job, key string, stage func(string)) (Repository, error) {
	repo := Repository{Name: job.Name, InitialTarget: job.Target, FSUUID: job.Target.UUID, Filesystem: job.Target.Filesystem}
	stage("checking")
	err := b.withMount(ctx, job.Target, func(mount string) error {
		root := filepath.Join(mount, repositoryDirectory)
		metadata, err := readMarker(root)
		if err != nil || metadata.FSUUID != repo.FSUUID {
			return storage.Failed("backup_invalid_repository")
		}
		repo.ID = metadata.ID
		repo.ResticID = metadata.ResticID
		if err = verifyRepository(ctx, root, key, repo); err != nil {
			return err
		}
		repo.Snapshots, err = snapshots(ctx, root, key)
		if err != nil {
			return err
		}
		repoCapacity(root, &repo)
		return nil
	})
	if err == nil {
		repo.Ready = true
		repo.UpdatedAt = time.Now().UTC()
	}
	return repo, err
}
func (b LinuxBackend) withRepository(ctx context.Context, repo Repository, key string, operation func(string) error) (Repository, error) {
	target, err := b.locate(ctx, repo)
	if err != nil {
		return repo, err
	}
	err = b.withMount(ctx, target, func(mount string) error {
		root := filepath.Join(mount, repositoryDirectory)
		if err := verifyRepository(ctx, root, key, repo); err != nil {
			return err
		}
		if err := operation(root); err != nil {
			return err
		}
		var err error
		repo.Snapshots, err = snapshots(ctx, root, key)
		if err != nil {
			return err
		}
		repoCapacity(root, &repo)
		repo.UpdatedAt = time.Now().UTC()
		return nil
	})
	return repo, err
}

type resticProgress struct {
	Type          string  `json:"message_type"`
	Percent       float64 `json:"percent_done"`
	BytesDone     uint64  `json:"bytes_done"`
	BytesRestored uint64  `json:"bytes_restored"`
	TotalBytes    uint64  `json:"total_bytes"`
	Snapshot      string  `json:"snapshot_id"`
}

func resticRun(ctx context.Context, root, key, state string, progress func(string, float64, uint64, uint64), args ...string) (string, error) {
	cmd := resticCommand(ctx, root, key, args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", storage.Failed("backup_engine_unavailable")
	}
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 64*1024), 8<<20)
	id := ""
	last := time.Time{}
	for scanner.Scan() {
		var update resticProgress
		if json.Unmarshal(scanner.Bytes(), &update) != nil {
			continue
		}
		if update.Type == "summary" && ValidSnapshotID(update.Snapshot) {
			id = update.Snapshot
		}
		if update.Type == "status" && time.Since(last) > 500*time.Millisecond {
			done := max(update.BytesDone, update.BytesRestored)
			progress(state, max(0, min(update.Percent, 1)), done, update.TotalBytes)
			last = time.Now()
		}
	}
	if err = scanner.Err(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", storage.Failed("backup_engine_failed")
	}
	if err = cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
			return "", storage.Failed("backup_incomplete")
		}
		return "", storage.Failed("backup_engine_failed")
	}
	return id, nil
}
func (b LinuxBackend) Refresh(ctx context.Context, repo Repository, key string, verify bool, update func(string, float64, uint64, uint64)) (Result, error) {
	result, err := b.withRepository(ctx, repo, key, func(root string) error {
		if !verify {
			return nil
		}
		update("verifying", 0, 0, 0)
		_, err := resticRun(ctx, root, key, "verifying", update, "check", "--read-data")
		return err
	})
	return Result{Repository: result}, err
}
