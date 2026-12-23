//go:build linux

package dockeradmin

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"golang.org/x/sys/unix"
)

type LinuxBackend struct {
	StateDir string
	Sharing  func(context.Context) sharing.Snapshot
}

const socket = "unix:///run/docker.sock"

type limitedOutput struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.Len()
	if n > remaining {
		b.truncated = true
		p = p[:max(remaining, 0)]
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}
func (b LinuxBackend) command(ctx context.Context, program string, limit int, input []byte, args ...string) (*limitedOutput, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "LC_ALL=C.UTF-8", "HOME=" + b.StateDir, "DOCKER_HOST=" + socket, "DOCKER_CONFIG=" + filepath.Join(b.StateDir, "docker-config")}
	output := &limitedOutput{limit: limit}
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	cmd.Stdout = output
	cmd.Stderr = output
	err := cmd.Run()
	if err != nil {
		log.Printf("Docker command %s exited: %v", filepath.Base(program), err)
	}
	return output, err
}
func (b LinuxBackend) docker(ctx context.Context, limit int, args ...string) (*limitedOutput, error) {
	return b.command(ctx, "/usr/bin/docker", limit, nil, append([]string{"--host", socket}, args...)...)
}
func (b LinuxBackend) Containers(ctx context.Context) ([]Container, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	format := `{"id":{{json .ID}},"name":{{json .Names}},"image":{{json .Image}},"state":{{json .State}},"status":{{json .Status}},"ports":{{json .Ports}},"project":{{json (.Label "com.docker.compose.project")}}}`
	output, err := b.docker(ctx, 512<<10, "ps", "--all", "--no-trunc", "--format", format)
	if err != nil || output.truncated {
		return nil, storage.Failed("docker_unavailable")
	}
	containers := []Container{}
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		if line == "" {
			continue
		}
		var container Container
		if json.Unmarshal([]byte(line), &container) != nil || !ValidContainerID(container.ID) {
			return nil, storage.Failed("docker_unavailable")
		}
		containers = append(containers, container)
	}
	return containers, nil
}
func parseDockerSize(raw string) uint64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	var numEnd int
	for numEnd < len(s) && ((s[numEnd] >= '0' && s[numEnd] <= '9') || s[numEnd] == '.') {
		numEnd++
	}
	if numEnd == 0 {
		return 0
	}
	val, err := strconv.ParseFloat(s[:numEnd], 64)
	if err != nil || val < 0 {
		return 0
	}
	unit := strings.ToUpper(strings.TrimSpace(s[numEnd:]))
	var mult float64 = 1
	switch unit {
	case "", "B":
		mult = 1
	case "KB":
		mult = 1_000
	case "KIB":
		mult = 1024
	case "MB":
		mult = 1_000_000
	case "MIB":
		mult = 1024 * 1024
	case "GB":
		mult = 1_000_000_000
	case "GIB":
		mult = 1024 * 1024 * 1024
	case "TB":
		mult = 1_000_000_000_000
	case "TIB":
		mult = 1024 * 1024 * 1024 * 1024
	}
	return uint64(val * mult)
}

func (b LinuxBackend) Images(ctx context.Context) ([]Image, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	format := `{"id":{{json .ID}},"repo":{{json .Repository}},"tag":{{json .Tag}},"size":{{json .Size}},"created":{{json .CreatedAt}}}`
	output, err := b.docker(ctx, 512<<10, "images", "--no-trunc", "--format", format)
	if err != nil || output.truncated {
		return nil, storage.Failed("docker_unavailable")
	}
	images := []Image{}
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		if line == "" {
			continue
		}
		var row struct {
			ID      string `json:"id"`
			Repo    string `json:"repo"`
			Tag     string `json:"tag"`
			Size    string `json:"size"`
			Created string `json:"created"`
		}
		if json.Unmarshal([]byte(line), &row) != nil || !ValidImageID(row.ID) {
			continue
		}
		ref := row.Repo
		if ref == "<none>" || ref == "" {
			ref = row.ID
		} else if row.Tag != "" && row.Tag != "<none>" {
			ref = ref + ":" + row.Tag
		}
		images = append(images, Image{
			ID:        row.ID,
			Reference: ref,
			Tag:       row.Tag,
			SizeBytes: parseDockerSize(row.Size),
			CreatedAt: row.Created,
		})
	}
	return images, nil
}

func (b LinuxBackend) ImageAction(ctx context.Context, action, target string) error {
	switch action {
	case "image-pull":
		if !ValidImageRef(target) {
			return storage.Failed("invalid_request")
		}
		if _, err := b.docker(ctx, 256<<10, "pull", target); err != nil {
			return storage.Failed("image_pull_failed")
		}
		return nil
	case "image-remove":
		if !ValidImageID(target) && !ValidImageRef(target) {
			return storage.Failed("invalid_request")
		}
		if _, err := b.docker(ctx, 32<<10, "image", "rm", target); err != nil {
			return storage.Failed("docker_operation_failed")
		}
		return nil
	default:
		return storage.Failed("invalid_request")
	}
}

func (b LinuxBackend) Logs(ctx context.Context, id string) (Logs, error) {
	if !ValidContainerID(id) {
		return Logs{}, storage.Failed("invalid_request")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	output, err := b.docker(ctx, 256<<10, "logs", "--tail", "200", "--timestamps", id)
	if err != nil {
		return Logs{}, storage.Failed("docker_logs_unavailable")
	}
	return Logs{Text: output.String(), Truncated: output.truncated}, nil
}
func (b LinuxBackend) ContainerAction(ctx context.Context, action, id string) error {
	if !ValidContainerID(id) {
		return storage.Failed("invalid_request")
	}
	containers, err := b.Containers(ctx)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(containers, func(c Container) bool { return c.ID == id })
	if index < 0 {
		return storage.Failed("container_not_found")
	}
	container := containers[index]
	var args []string
	switch action {
	case "start":
		args = []string{"start", id}
	case "stop", "restart":
		args = []string{action, "--time", "10", id}
	case "remove":
		if container.State != "exited" && container.State != "created" && container.State != "dead" {
			return storage.Failed("container_running")
		}
		args = []string{"rm", id}
	default:
		return storage.Failed("invalid_request")
	}
	if _, err := b.docker(ctx, 32<<10, args...); err != nil {
		return storage.Failed("docker_operation_failed")
	}
	return nil
}
func (b LinuxBackend) Compose(ctx context.Context, project Project, data []byte, action string) error {
	if !storage.ValidJobID(project.ID) || !ValidProjectName(project.Name) || project.ComposeName != composeName(project.Name, project.ID) {
		return storage.Failed("invalid_request")
	}
	args := []string{"--ansi", "never", "--project-name", project.ComposeName, "--project-directory", filepath.Join(b.StateDir, "projects", project.ID), "--env-file", "/dev/null", "--file", "-"}
	switch action {
	case "pull":
		args = append(args, "pull", "--quiet")
	case "up":
		args = append(args, "up", "--detach", "--no-build", "--pull", "never")
	case "down":
		args = append(args, "down", "--timeout", "10")
	default:
		return storage.Failed("invalid_request")
	}
	if _, err := b.command(ctx, "/usr/bin/docker-compose", 64<<10, data, args...); err != nil {
		switch action {
		case "pull":
			return storage.Failed("compose_pull_failed")
		default:
			return storage.Failed("compose_operation_failed")
		}
	}
	return nil
}
func rootDirectory(path string, writable bool) bool {
	var stat unix.Stat_t
	return unix.Lstat(path, &stat) == nil && stat.Uid == 0 && stat.Mode&unix.S_IFMT == unix.S_IFDIR && (writable || stat.Mode&0022 == 0)
}
func (b LinuxBackend) BindPaths(ctx context.Context) []string {
	paths := []string{}
	if b.Sharing == nil {
		return paths
	}
	snapshot := b.Sharing(ctx)
	if snapshot.ConfigurationChanged {
		return paths
	}
	for _, share := range snapshot.Shares {
		if share.Archived || !storage.ValidJobID(share.ID) || !storage.ValidJobID(share.VolumeID) {
			continue
		}
		if !slices.ContainsFunc(snapshot.Volumes, func(v sharing.Volume) bool { return v.ID == share.VolumeID }) {
			continue
		}
		mount := "/srv/satronix/volumes/" + strings.ReplaceAll(share.VolumeID, "-", "")
		path := share.Path()
		safe := true
		for _, dir := range []string{"/srv", "/srv/satronix", "/srv/satronix/volumes", mount, filepath.Join(mount, "shares"), path} {
			if !rootDirectory(dir, dir == path) {
				safe = false
				break
			}
		}
		if safe {
			paths = append(paths, path)
		}
	}
	return paths
}
