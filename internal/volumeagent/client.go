package volumeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/leesangmin0802/satronix-os/internal/backupadmin"
	"github.com/leesangmin0802/satronix-os/internal/configadmin"
	"github.com/leesangmin0802/satronix-os/internal/dockeradmin"
	"github.com/leesangmin0802/satronix-os/internal/filemanager"
	"github.com/leesangmin0802/satronix-os/internal/firewalladmin"
	"github.com/leesangmin0802/satronix-os/internal/networkadmin"
	"github.com/leesangmin0802/satronix-os/internal/packageadmin"
	"github.com/leesangmin0802/satronix-os/internal/securityadmin"
	"github.com/leesangmin0802/satronix-os/internal/sharing"
	"github.com/leesangmin0802/satronix-os/internal/smartadmin"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/systemadmin"
	"github.com/leesangmin0802/satronix-os/internal/tlsadmin"
	"github.com/leesangmin0802/satronix-os/internal/webserveradmin"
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
	limit := int64(1 << 20)
	if strings.HasPrefix(path, "/backup") {
		limit = 32 << 20
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, limit))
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
func (c *Client) RaidVolumes(ctx context.Context) ([]storage.Job, error) {
	var jobs []storage.Job
	err := c.request(ctx, http.MethodGet, "/raid", nil, &jobs)
	return jobs, err
}
func (c *Client) SubmitRaid(ctx context.Context, request storage.RaidRequest) (storage.Job, error) {
	var job storage.Job
	err := c.request(ctx, http.MethodPost, "/raid", request, &job)
	return job, err
}
func (c *Client) SubmitRepair(ctx context.Context, request storage.RaidRepairRequest) (storage.Job, error) {
	var job storage.Job
	err := c.request(ctx, http.MethodPost, "/raid/repair", request, &job)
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
func (c *Client) WipeDisk(ctx context.Context, req storage.WipeDiskRequest) error {
	var ack struct{}
	return c.request(ctx, http.MethodPost, "/disks/wipe", req, &ack)
}
func (c *Client) ScrubVolume(ctx context.Context, mount string, start bool) (storage.VolumeScrubResult, error) {
	var res storage.VolumeScrubResult
	var err error
	if start {
		err = c.request(ctx, http.MethodPost, "/volumes/scrub", storage.VolumeScrubRequest{MountPoint: mount}, &res)
	} else {
		err = c.request(ctx, http.MethodGet, "/volumes/scrub?mount="+url.QueryEscape(mount), nil, &res)
	}
	return res, err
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
func (c *Client) SetSFTP(ctx context.Context, enabled *bool, port *int) (filemanager.SFTPStatus, error) {
	var result filemanager.SFTPStatus
	err := c.request(ctx, http.MethodPut, "/sftp/settings", struct {
		Enabled *bool `json:"enabled,omitempty"`
		Port    *int  `json:"port,omitempty"`
	}{enabled, port}, &result)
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

func (c *Client) BackupStatus(ctx context.Context) (backupadmin.Status, error) {
	var data backupadmin.Status
	err := c.request(ctx, http.MethodGet, "/backup", nil, &data)
	return data, err
}
func (c *Client) BackupEnabled(ctx context.Context, enabled bool) error {
	return c.request(ctx, http.MethodPut, "/backup/settings", struct {
		Enabled bool `json:"enabled"`
	}{enabled}, &struct{}{})
}
func (c *Client) BackupPlan(ctx context.Context, plan backupadmin.Plan) (backupadmin.Plan, error) {
	var result backupadmin.Plan
	err := c.request(ctx, http.MethodPost, "/backup/plans", plan, &result)
	return result, err
}
func (c *Client) BackupDeletePlan(ctx context.Context, id string) error {
	if !storage.ValidJobID(id) {
		return storage.Failed("backup_not_found")
	}
	return c.request(ctx, http.MethodDelete, "/backup/plans/"+id, nil, &struct{}{})
}
func (c *Client) BackupAction(ctx context.Context, a backupadmin.Action) (backupadmin.Job, error) {
	var job backupadmin.Job
	err := c.request(ctx, http.MethodPost, "/backup/actions", a, &job)
	return job, err
}
func (c *Client) BackupJob(ctx context.Context, id string) (backupadmin.Job, error) {
	var job backupadmin.Job
	if !storage.ValidJobID(id) {
		return job, storage.Failed("backup_not_found")
	}
	err := c.request(ctx, http.MethodGet, "/backup/jobs/"+id, nil, &job)
	return job, err
}
func (c *Client) BackupKey(ctx context.Context, id string) (string, error) {
	var result struct {
		Key string `json:"key"`
	}
	if !storage.ValidJobID(id) {
		return "", storage.Failed("backup_not_found")
	}
	err := c.request(ctx, http.MethodGet, "/backup/repositories/"+id+"/key", nil, &result)
	return result.Key, err
}

func (c *Client) BackupDisconnect(ctx context.Context, id, confirmation string) error {
	if !storage.ValidJobID(id) {
		return storage.Failed("backup_not_found")
	}
	return c.request(ctx, http.MethodDelete, "/backup/repositories/"+id, struct {
		Confirmation string `json:"confirmation"`
	}{confirmation}, &struct{}{})
}

func (c *Client) Smart(ctx context.Context) (smartadmin.Snapshot, error) {
	var snapshot smartadmin.Snapshot
	err := c.request(ctx, http.MethodGet, "/smart", nil, &snapshot)
	return snapshot, err
}
func (c *Client) SmartAction(ctx context.Context, request smartadmin.Request) (smartadmin.Job, error) {
	var job smartadmin.Job
	err := c.request(ctx, http.MethodPost, "/smart/actions", request, &job)
	return job, err
}

func (c *Client) Network(ctx context.Context) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodGet, "/network", nil, &snapshot)
	return snapshot, err
}
func (c *Client) ApplyNetworkInterface(ctx context.Context, req networkadmin.ApplyInterfaceRequest) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/network/interface", req, &snapshot)
	return snapshot, err
}
func (c *Client) ConfirmNetwork(ctx context.Context) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/network/confirm", struct{}{}, &snapshot)
	return snapshot, err
}
func (c *Client) RollbackNetwork(ctx context.Context) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/network/rollback", struct{}{}, &snapshot)
	return snapshot, err
}
func (c *Client) SetNetworkMDNS(ctx context.Context, req networkadmin.MDNSRequest) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodPut, "/network/mdns", req, &snapshot)
	return snapshot, err
}
func (c *Client) AddNetworkTrafficRule(ctx context.Context, req networkadmin.TrafficRuleRequest) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/network/traffic", req, &snapshot)
	return snapshot, err
}
func (c *Client) ToggleNetworkTrafficRule(ctx context.Context, req networkadmin.ToggleTrafficRuleRequest) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodPut, "/network/traffic/toggle", req, &snapshot)
	return snapshot, err
}
func (c *Client) DeleteNetworkTrafficRule(ctx context.Context, id string) (networkadmin.Snapshot, error) {
	var snapshot networkadmin.Snapshot
	err := c.request(ctx, http.MethodDelete, "/network/traffic/"+id, struct{}{}, &snapshot)
	return snapshot, err
}

func (c *Client) Firewall(ctx context.Context) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodGet, "/security/firewall", nil, &snapshot)
	return snapshot, err
}
func (c *Client) ApplyFirewallPolicy(ctx context.Context, req firewalladmin.PolicyRequest) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/policy", req, &snapshot)
	return snapshot, err
}
func (c *Client) ConfirmFirewall(ctx context.Context) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/confirm", struct{}{}, &snapshot)
	return snapshot, err
}
func (c *Client) RollbackFirewall(ctx context.Context) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/rollback", struct{}{}, &snapshot)
	return snapshot, err
}
func (c *Client) SyncFirewall(ctx context.Context) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/sync", struct{}{}, &snapshot)
	return snapshot, err
}
func (c *Client) AddFirewallRule(ctx context.Context, req firewalladmin.RuleRequest) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/rules", req, &snapshot)
	return snapshot, err
}
func (c *Client) ToggleFirewallRule(ctx context.Context, req firewalladmin.ToggleRuleRequest) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPut, "/security/firewall/rules/toggle", req, &snapshot)
	return snapshot, err
}
func (c *Client) DeleteFirewallRule(ctx context.Context, id string) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodDelete, "/security/firewall/rules/"+id, struct{}{}, &snapshot)
	return snapshot, err
}
func (c *Client) MoveFirewallRule(ctx context.Context, req firewalladmin.MoveRuleRequest) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/rules/move", req, &snapshot)
	return snapshot, err
}
func (c *Client) SetFirewallAutoBlock(ctx context.Context, req firewalladmin.AutoBlockPolicy) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPut, "/security/firewall/autoblock", req, &snapshot)
	return snapshot, err
}
func (c *Client) AddFirewallBlockIP(ctx context.Context, req firewalladmin.BlockIPRequest) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/blocks", req, &snapshot)
	return snapshot, err
}
func (c *Client) RemoveFirewallBlockIP(ctx context.Context, req firewalladmin.UnblockIPRequest) (firewalladmin.Snapshot, error) {
	var snapshot firewalladmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/firewall/blocks/remove", req, &snapshot)
	return snapshot, err
}
func (c *Client) RecordFirewallAuthFailure(ctx context.Context, ip string) error {
	return c.request(ctx, http.MethodPost, "/security/firewall/auth-failure", struct {
		IP string `json:"ip"`
	}{ip}, &struct{}{})
}

func (c *Client) SystemOverview(ctx context.Context) (systemadmin.Overview, error) {
	var overview systemadmin.Overview
	err := c.request(ctx, http.MethodGet, "/system/overview", nil, &overview)
	return overview, err
}
func (c *Client) SystemSSH(ctx context.Context) (systemadmin.SSHStatus, error) {
	var status systemadmin.SSHStatus
	err := c.request(ctx, http.MethodGet, "/system/ssh", nil, &status)
	return status, err
}
func (c *Client) ApplySystemSSH(ctx context.Context, req systemadmin.SSHRequest) (systemadmin.SSHStatus, error) {
	var status systemadmin.SSHStatus
	err := c.request(ctx, http.MethodPut, "/system/ssh", req, &status)
	return status, err
}
func (c *Client) SystemTime(ctx context.Context) (systemadmin.TimeStatus, error) {
	var status systemadmin.TimeStatus
	err := c.request(ctx, http.MethodGet, "/system/time", nil, &status)
	return status, err
}
func (c *Client) ApplySystemTime(ctx context.Context, req systemadmin.TimeRequest) (systemadmin.TimeStatus, error) {
	var status systemadmin.TimeStatus
	err := c.request(ctx, http.MethodPut, "/system/time", req, &status)
	return status, err
}
func (c *Client) ExternalDevices(ctx context.Context) (systemadmin.ExternalDevicesSnapshot, error) {
	var snap systemadmin.ExternalDevicesSnapshot
	err := c.request(ctx, http.MethodGet, "/system/external-devices", nil, &snap)
	return snap, err
}
func (c *Client) UnmountExternalDevice(ctx context.Context, req systemadmin.UnmountDeviceRequest) (systemadmin.ExternalDevicesSnapshot, error) {
	var snap systemadmin.ExternalDevicesSnapshot
	err := c.request(ctx, http.MethodPost, "/system/external-devices/unmount", req, &snap)
	return snap, err
}
func (c *Client) SystemLogs(ctx context.Context, q systemadmin.LogQuery) (systemadmin.LogsSnapshot, error) {
	vals := url.Values{}
	if q.Source != "" {
		vals.Set("source", q.Source)
	}
	if q.Level != "" {
		vals.Set("level", q.Level)
	}
	if q.Limit > 0 {
		vals.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Query != "" {
		vals.Set("q", q.Query)
	}
	path := "/system/logs"
	if enc := vals.Encode(); enc != "" {
		path += "?" + enc
	}
	var snap systemadmin.LogsSnapshot
	err := c.request(ctx, http.MethodGet, path, nil, &snap)
	return snap, err
}
func (c *Client) SystemPower(ctx context.Context, req systemadmin.PowerRequest) error {
	var ack map[string]any
	return c.request(ctx, http.MethodPost, "/system/power", req, &ack)
}
func (c *Client) SystemServices(ctx context.Context) (systemadmin.ManagedServicesSnapshot, error) {
	var snap systemadmin.ManagedServicesSnapshot
	err := c.request(ctx, http.MethodGet, "/system/services", nil, &snap)
	return snap, err
}
func (c *Client) ControlSystemService(ctx context.Context, unit string, req systemadmin.ServiceActionRequest) (systemadmin.ManagedServicesSnapshot, error) {
	var snap systemadmin.ManagedServicesSnapshot
	err := c.request(ctx, http.MethodPost, "/system/services/"+url.PathEscape(unit), req, &snap)
	return snap, err
}
func (c *Client) DialSystemTerminal(ctx context.Context) (*websocket.Conn, error) {
	streamClient := &http.Client{Transport: c.http.Transport}
	conn, _, err := websocket.Dial(ctx, "ws://satronix-agent/system/terminal/ws", &websocket.DialOptions{
		HTTPClient: streamClient,
	})
	return conn, err
}

func (c *Client) TLS(ctx context.Context) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodGet, "/security/tls", nil, &snap)
	return snap, err
}
func (c *Client) ApplyTLSPolicy(ctx context.Context, req tlsadmin.PolicyRequest) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/policy", req, &snap)
	return snap, err
}
func (c *Client) ConfirmTLS(ctx context.Context) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/confirm", struct{}{}, &snap)
	return snap, err
}
func (c *Client) RollbackTLS(ctx context.Context) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/rollback", struct{}{}, &snap)
	return snap, err
}
func (c *Client) GenerateSelfSignedTLS(ctx context.Context, req tlsadmin.SelfSignedRequest) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/self-signed", req, &snap)
	return snap, err
}
func (c *Client) UploadCustomTLS(ctx context.Context, req tlsadmin.CustomCertRequest) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/custom", req, &snap)
	return snap, err
}
func (c *Client) SetACMEConfig(ctx context.Context, req tlsadmin.ACMEConfigRequest) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPut, "/security/tls/acme/config", req, &snap)
	return snap, err
}
func (c *Client) IssueACME(ctx context.Context, req tlsadmin.ACMEIssueRequest) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/acme/issue", req, &snap)
	return snap, err
}
func (c *Client) SetDefaultTLSCertificate(ctx context.Context, id string) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/security/tls/certs/default", tlsadmin.SetDefaultCertRequest{ID: id}, &snap)
	return snap, err
}
func (c *Client) DeleteTLSCertificate(ctx context.Context, id string) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodDelete, "/security/tls/certs/"+id, struct{}{}, &snap)
	return snap, err
}
func (c *Client) ExportTLSCertificate(ctx context.Context, id string) (tlsadmin.ExportCertResult, error) {
	var res tlsadmin.ExportCertResult
	err := c.request(ctx, http.MethodGet, "/security/tls/certs/"+id+"/export", nil, &res)
	return res, err
}
func (c *Client) CreateTLSCSR(ctx context.Context, req tlsadmin.CSRRequest) (tlsadmin.CSRResult, error) {
	var res tlsadmin.CSRResult
	err := c.request(ctx, http.MethodPost, "/security/tls/csr", req, &res)
	return res, err
}
func (c *Client) DeleteTLSCSR(ctx context.Context, id string) (tlsadmin.Snapshot, error) {
	var snap tlsadmin.Snapshot
	err := c.request(ctx, http.MethodDelete, "/security/tls/csr/"+id, struct{}{}, &snap)
	return snap, err
}
func (c *Client) TLSChallenge(ctx context.Context, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://satronix-agent/security/tls/challenge/"+token, nil)
	if err != nil {
		return "", err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", storage.Failed("not_found")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (c *Client) SecurityAudit(ctx context.Context) (securityadmin.AuditSnapshot, error) {
	var snap securityadmin.AuditSnapshot
	err := c.request(ctx, http.MethodGet, "/security/audit", nil, &snap)
	return snap, err
}
func (c *Client) RunSecurityAudit(ctx context.Context, target securityadmin.AuditTarget) (securityadmin.AuditSnapshot, error) {
	var snap securityadmin.AuditSnapshot
	err := c.request(ctx, http.MethodPost, "/security/audit/run", securityadmin.AuditRunRequest{Target: target}, &snap)
	return snap, err
}
func (c *Client) SystemUpdates(ctx context.Context) (securityadmin.UpdatesSnapshot, error) {
	var snap securityadmin.UpdatesSnapshot
	err := c.request(ctx, http.MethodGet, "/system/updates", nil, &snap)
	return snap, err
}
func (c *Client) ApplySystemUpdatesPolicy(ctx context.Context, req securityadmin.UpdatesPolicy) (securityadmin.UpdatesSnapshot, error) {
	var snap securityadmin.UpdatesSnapshot
	err := c.request(ctx, http.MethodPut, "/system/updates/policy", req, &snap)
	return snap, err
}
func (c *Client) CheckSystemUpdates(ctx context.Context) (securityadmin.UpdatesSnapshot, error) {
	var snap securityadmin.UpdatesSnapshot
	err := c.request(ctx, http.MethodPost, "/system/updates/check", struct{}{}, &snap)
	return snap, err
}
func (c *Client) ApplySystemSecurityUpdates(ctx context.Context) (securityadmin.UpdatesSnapshot, error) {
	var snap securityadmin.UpdatesSnapshot
	err := c.request(ctx, http.MethodPost, "/system/updates/apply", struct{}{}, &snap)
	return snap, err
}
func (c *Client) RebootSystem(ctx context.Context) error {
	var ack map[string]any
	return c.request(ctx, http.MethodPost, "/system/updates/reboot", struct{}{}, &ack)
}

func (c *Client) ConfigSummary(ctx context.Context) (configadmin.ConfigSummary, error) {
	var sum configadmin.ConfigSummary
	err := c.request(ctx, http.MethodGet, "/system/config/summary", nil, &sum)
	return sum, err
}
func (c *Client) ConfigExport(ctx context.Context) (configadmin.ConfigBundle, error) {
	var bundle configadmin.ConfigBundle
	err := c.request(ctx, http.MethodGet, "/system/config/export", nil, &bundle)
	return bundle, err
}
func (c *Client) ConfigValidate(ctx context.Context, req configadmin.ValidateRequest) (configadmin.ValidateResult, error) {
	var res configadmin.ValidateResult
	err := c.request(ctx, http.MethodPost, "/system/config/validate", req, &res)
	return res, err
}
func (c *Client) ConfigRestore(ctx context.Context, req configadmin.RestoreRequest) (configadmin.RestoreResult, error) {
	var res configadmin.RestoreResult
	err := c.request(ctx, http.MethodPost, "/system/config/restore", req, &res)
	return res, err
}
func (c *Client) SystemReset(ctx context.Context, req configadmin.ResetRequest) (configadmin.ResetResult, error) {
	var res configadmin.ResetResult
	err := c.request(ctx, http.MethodPost, "/system/reset", req, &res)
	return res, err
}

func (c *Client) WebServer(ctx context.Context) (webserveradmin.Snapshot, error) {
	var snap webserveradmin.Snapshot
	err := c.request(ctx, http.MethodGet, "/webserver", nil, &snap)
	return snap, err
}
func (c *Client) ApplyWebServerConfig(ctx context.Context, req webserveradmin.Config) (webserveradmin.Snapshot, error) {
	var snap webserveradmin.Snapshot
	err := c.request(ctx, http.MethodPut, "/webserver/config", req, &snap)
	return snap, err
}
func (c *Client) ControlWebServerService(ctx context.Context, req webserveradmin.ServiceActionRequest) (webserveradmin.Snapshot, error) {
	var snap webserveradmin.Snapshot
	err := c.request(ctx, http.MethodPost, "/webserver/service", req, &snap)
	return snap, err
}
func (c *Client) InitWebServerRoot(ctx context.Context, req webserveradmin.InitRootRequest) (string, error) {
	var res struct {
		File string `json:"file"`
	}
	err := c.request(ctx, http.MethodPost, "/webserver/init-root", req, &res)
	return res.File, err
}
func (c *Client) WebServerLogs(ctx context.Context) (webserveradmin.LogsResponse, error) {
	var res webserveradmin.LogsResponse
	err := c.request(ctx, http.MethodGet, "/webserver/logs", nil, &res)
	return res, err
}
