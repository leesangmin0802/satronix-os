package volumeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/dockeradmin"
	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/packageadmin"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const SocketPath = "/run/satronix-agent/agent.sock"

type Client struct{ http *http.Client }

func NewClient(socketPath string) *Client {
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
	}}
	return &Client{http: &http.Client{Transport: transport, Timeout: 10 * time.Second}}
}
func (c *Client) request(ctx context.Context, method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://satronix-agent"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return storage.Failed("agent_unavailable")
	}
	defer response.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode >= 400 {
		var failure storage.OperationError
		if err := decoder.Decode(&failure); err != nil || failure.Code == "" {
			return storage.Failed("agent_unavailable")
		}
		return failure
	}
	return decoder.Decode(result)
}
func (c *Client) Submit(ctx context.Context, request storage.CreateVolumeRequest) (storage.Job, error) {
	var job storage.Job
	err := c.request(ctx, http.MethodPost, "/volumes", request, &job)
	return job, err
}
func (c *Client) Jobs(ctx context.Context) ([]storage.Job, error) {
	var jobs []storage.Job
	err := c.request(ctx, http.MethodGet, "/jobs", nil, &jobs)
	return jobs, err
}
func (c *Client) Job(ctx context.Context, id string) (storage.Job, error) {
	if !storage.ValidJobID(id) {
		return storage.Job{}, storage.Failed("job_not_found")
	}
	var job storage.Job
	err := c.request(ctx, http.MethodGet, "/jobs/"+id, nil, &job)
	return job, err
}
func (c *Client) Retry(ctx context.Context, id string) (storage.Job, error) {
	if !storage.ValidJobID(id) {
		return storage.Job{}, storage.Failed("job_not_found")
	}
	var job storage.Job
	err := c.request(ctx, http.MethodPost, "/jobs/"+id+"/retry", struct{}{}, &job)
	return job, err
}

func (c *Client) Sharing(ctx context.Context) (sharing.Snapshot, error) {
	var result sharing.Snapshot
	err := c.request(ctx, http.MethodGet, "/sharing", nil, &result)
	return result, err
}
func (c *Client) SharingAction(ctx context.Context, action sharing.Action) (sharing.Snapshot, error) {
	var result sharing.Snapshot
	err := c.request(ctx, http.MethodPost, "/sharing/actions", action, &result)
	return result, err
}

func (c *Client) Docker(ctx context.Context) (dockeradmin.Snapshot, error) {
	var result dockeradmin.Snapshot
	err := c.request(ctx, http.MethodGet, "/docker", nil, &result)
	return result, err
}
func (c *Client) DockerAction(ctx context.Context, action dockeradmin.Action) (dockeradmin.Job, error) {
	var result dockeradmin.Job
	err := c.request(ctx, http.MethodPost, "/docker/actions", action, &result)
	return result, err
}
func (c *Client) DockerJob(ctx context.Context, id string) (dockeradmin.Job, error) {
	if !storage.ValidJobID(id) {
		return dockeradmin.Job{}, storage.Failed("job_not_found")
	}
	var result dockeradmin.Job
	err := c.request(ctx, http.MethodGet, "/docker/jobs/"+id, nil, &result)
	return result, err
}
func (c *Client) DockerLogs(ctx context.Context, id string) (dockeradmin.Logs, error) {
	if !dockeradmin.ValidContainerID(id) {
		return dockeradmin.Logs{}, storage.Failed("invalid_request")
	}
	var result dockeradmin.Logs
	err := c.request(ctx, http.MethodGet, "/docker/containers/"+id+"/logs", nil, &result)
	return result, err
}

func (c *Client) AuthenticateFileUser(ctx context.Context, name, password string) (sharing.Identity, error) {
	var id sharing.Identity
	err := c.request(ctx, http.MethodPost, "/sharing/authenticate", struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{name, password}, &id)
	return id, err
}

func (c *Client) SFTP(ctx context.Context) (filemanager.SFTPStatus, error) {
	var result filemanager.SFTPStatus
	err := c.request(ctx, http.MethodGet, "/sftp", nil, &result)
	return result, err
}
func (c *Client) SetSFTP(ctx context.Context, enabled bool) (filemanager.SFTPStatus, error) {
	var result filemanager.SFTPStatus
	err := c.request(ctx, http.MethodPut, "/sftp/settings", struct {
		Enabled bool `json:"enabled"`
	}{enabled}, &result)
	return result, err
}

func (c *Client) PackageJob(ctx context.Context, id string) (packageadmin.Job, error) {
	if !storage.ValidJobID(id) {
		return packageadmin.Job{}, storage.Failed("package_not_found")
	}
	var job packageadmin.Job
	err := c.request(ctx, http.MethodGet, "/package-admin/jobs/"+id, nil, &job)
	return job, err
}
