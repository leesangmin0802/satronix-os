package dockeradmin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func TestComposeValidation(t *testing.T) {
	allowed := "/srv/satronix/volumes/abc/shares/def"
	yaml := "services:\n  web:\n    image: nginx:alpine\n    ports: ['127.0.0.1:8081:80']\n    volumes: ['data:/var/data', '" + allowed + ":/shared:ro']\n    environment:\n      TOKEN: '$literal'\nvolumes:\n  data: {}\n"
	output, err := NormalizeCompose(yaml, []string{allowed})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), "$$literal") || !json.Valid(output) {
		t.Fatal("expected normalized literal configuration")
	}
	if CheckStoredCompose(output, nil) == nil {
		t.Fatal("unavailable managed path accepted")
	}
	for _, test := range []string{
		"services: {x: {image: busybox, privileged: true}}",
		"services: {x: {image: busybox, network_mode: host}}",
		"services: {x: {image: busybox, volumes: ['/etc:/host']}}",
		"services: {x: {image: busybox, volumes: ['/run/docker.sock:/var/run/docker.sock']}}",
		"services: {x: {image: busybox, env_file: /etc/shadow}}",
		"include: /etc/compose.yaml\nservices: {x: {image: busybox}}",
		"services: {x: {image: busybox, build: .}}",
		"services: {x: {image: busybox, ports: ['80']}}",
		"services: {x: {image: busybox, volumes: ['outside:/data']}}\nvolumes: {outside: {external: true}}",
		"services: {x: {image: busybox, image: nginx}}",
		"services: {x: &x {image: busybox}, y: *x}",
		"services: {x: {image: busybox}}\n---\nservices: {y: {image: busybox}}",
	} {
		if _, err := NormalizeCompose(test, []string{allowed}); err == nil {
			t.Fatalf("unsafe/unsupported Compose accepted: %s", test)
		}
	}
}

type backend struct {
	mu         sync.Mutex
	containers []Container
	calls      []string
	gate       chan struct{}
}

func (b *backend) Containers(context.Context) ([]Container, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Container{}, b.containers...), nil
}
func (b *backend) Logs(context.Context, string) (Logs, error) { return Logs{Text: "fixture"}, nil }
func (b *backend) ContainerAction(_ context.Context, action, id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, action)
	return nil
}
func (b *backend) Compose(ctx context.Context, _ Project, data []byte, action string) error {
	if !json.Valid(data) {
		return storage.Failed("compose_invalid")
	}
	b.mu.Lock()
	b.calls = append(b.calls, action)
	b.mu.Unlock()
	if action == "pull" && b.gate != nil {
		select {
		case <-b.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
func (b *backend) BindPaths(context.Context) []string { return nil }
func waitJob(t *testing.T, m *Manager, id string, state string) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, err := m.Job(id)
		if err == nil && job.State == state {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job did not reach %s", state)
	return Job{}
}
func TestDockerQueueAndConfigProtection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	b := &backend{gate: make(chan struct{}), containers: []Container{{ID: strings.Repeat("a", 64), Name: "fixture", State: "running"}}}
	manager, err := Open(ctx, dir, b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); manager.Wait() }()
	if _, err := manager.Submit(ctx, Action{Action: "remove", ID: b.containers[0].ID, Confirmation: "fixture"}); storage.ErrorCode(err) != "container_running" {
		t.Fatal(err)
	}
	job, err := manager.Submit(ctx, Action{Action: "deploy", Name: "demo", YAML: "services: {x: {image: busybox}}"})
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, manager, job.ID, "pulling")
	if _, err := manager.Submit(ctx, Action{Action: "stop", ID: b.containers[0].ID}); storage.ErrorCode(err) != "docker_busy" {
		t.Fatal(err)
	}
	close(b.gate)
	waitJob(t, manager, job.ID, "complete")
	project := manager.Snapshot(ctx).Projects[0]
	file := filepath.Join(dir, "docker", "projects", project.ID, "compose.yaml")
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Submit(ctx, Action{Action: "project-down", ID: project.ID, Confirmation: "demo"}); storage.ErrorCode(err) != "compose_config_changed" {
		t.Fatal(err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if strings.Join(b.calls, ",") != "pull,up" {
		t.Fatal(b.calls)
	}
}
