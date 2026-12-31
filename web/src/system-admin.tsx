import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertTriangle, Clock, RefreshCw, Terminal, Usb } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogPanel,
  DialogPopup,
  DialogTitle,
  DialogTrigger,
} from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Switch } from "./components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { formatCapacity } from "./capacity";
import { ko } from "./messages";
import { InfoCard, InfoRows } from "./system-information";
import { CopyButton } from "./ui-helpers";
import { useToast } from "./toast";
import { WebTerminalCard } from "./web-terminal";

export type ConnectedClient = {
  ip: string;
  protocol: "web" | "ssh" | "smb" | "sftp" | string;
  user?: string;
  lastSeen?: string;
};

export type SSHStatus = {
  available: boolean;
  installed: boolean;
  enabled: boolean;
  active: boolean;
  port: number;
  sessions: ConnectedClient[];
  conflict: boolean;
  conflictIssue?: string;
};

export type TimeStatus = {
  available: boolean;
  timezone: string;
  timezones: string[];
  ntpEnabled: boolean;
  ntpSynchronized: boolean;
  ntpServers: string[];
  systemTime: string;
  conflict: boolean;
  conflictIssue?: string;
};

export type ExternalDevice = {
  device: string;
  model: string;
  serial: string;
  transport: string;
  sizeBytes: number | null;
  filesystem: string;
  mountPoints: string[];
  inUse: boolean;
  backupRegistered: boolean;
  partitions: { device: string; sizeBytes: number | null; filesystem: string; mountPoints: string[] }[];
};

export type ExternalDevicesSnapshot = {
  available: boolean;
  devices: ExternalDevice[];
};

const sshErrorMessages: Record<string, string> = {
  invalid_ssh_port: ko.sshErrInvalidPort,
  ssh_port_reserved: ko.sshErrReservedPort,
  ssh_config_changed: ko.sshErrConflict,
  ssh_config_invalid: ko.sshErrInvalidPort,
};

const timeErrorMessages: Record<string, string> = {
  invalid_timezone: ko.timeErrInvalidTimezone,
  invalid_ntp_server: ko.timeErrInvalidNtp,
  time_config_changed: ko.timeErrConflict,
};

async function readErrorCode(response: Response): Promise<string> {
  try {
    const data = (await response.json()) as { code?: string };
    return data.code ?? "";
  } catch {
    return "";
  }
}

export function SSHView({
  status,
  serverIp,
  loading = false,
  failed = false,
  busy = false,
  error = "",
  onRetry,
  onSave,
}: {
  status: SSHStatus | null;
  serverIp?: string;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  error?: string;
  onRetry?: () => void;
  onSave?: (payload: { enabled: boolean; port: number }) => Promise<boolean>;
}) {
  const [enabled, setEnabled] = useState(status?.enabled ?? true);
  const [port, setPort] = useState(String(status?.port ?? 22));
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [localError, setLocalError] = useState("");

  useEffect(() => {
    if (!status) return;
    setEnabled(status.enabled);
    setPort(String(status.port));
  }, [status?.enabled, status?.port]);

  if (loading && !status) {
    return (
      <InfoCard title={ko.terminal}>
        <p className="empty-copy">{ko.sshLoading}</p>
      </InfoCard>
    );
  }
  if (failed || !status) {
    return (
      <InfoCard title={ko.terminal}>
        <p className="empty-copy">{ko.sshUnavailable}</p>
        {onRetry && (
          <div className="action-row">
            <Button variant="outline" onClick={onRetry}>
              <RefreshCw size={15} />
              {ko.retry}
            </Button>
          </div>
        )}
      </InfoCard>
    );
  }

  const parsedPort = Number.parseInt(port.trim(), 10);
  const blocked = busy || !status.installed || status.conflict;

  function validateSubmit(event: FormEvent) {
    event.preventDefault();
    setLocalError("");
    if (!Number.isInteger(parsedPort) || parsedPort < 1 || parsedPort > 65535) {
      setLocalError(ko.sshErrInvalidPort);
      return;
    }
    if ([445, 2222, 5353, 8080].includes(parsedPort)) {
      setLocalError(ko.sshErrReservedPort);
      return;
    }
    setConfirmOpen(true);
  }

  async function executeSave() {
    const ok = await onSave?.({ enabled, port: parsedPort });
    if (ok) setConfirmOpen(false);
  }

  const visibleError = localError || error;

  return (
    <div className="info-stack">
      {visibleError && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertDescription>{visibleError}</AlertDescription>
        </Alert>
      )}
      {status.conflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.sshConflictTitle}</AlertTitle>
          <AlertDescription>
            {ko.networkConflictBody} {status.conflictIssue}
          </AlertDescription>
        </Alert>
      )}

      <InfoCard title={ko.sshService}>
        <div className="network-card-badges">
          <Badge variant={status.active ? "success" : "outline"}>{status.active ? ko.active : ko.inactive}</Badge>
          <Badge variant="outline">
            {ko.sshPort} {status.port}/tcp
          </Badge>
        </div>
        {status.active && (
          <div className="sx-ssh-cmd-box">
            <span className="sx-ssh-cmd-label">터미널 접속 명령 예시</span>
            <div className="inline-copy-value">
              <code>{`ssh${status.port !== 22 ? ` -p ${status.port}` : ""} 계정명@${serverIp || "<서버IP>"}`}</code>
              <CopyButton value={`ssh${status.port !== 22 ? ` -p ${status.port}` : ""} user@${serverIp || "satronix.local"}`} />
            </div>
          </div>
        )}
        <form className="network-form" onSubmit={validateSubmit}>
          <label className="network-switch-row">
            <Switch checked={enabled} onCheckedChange={setEnabled} disabled={blocked} />
            <span>{ko.sshEnableToggle}</span>
          </label>
          <label className="network-input-group">
            <span>{ko.sshPortLabel}</span>
            <Input
              type="number"
              min={1}
              max={65535}
              value={port}
              onChange={(e) => setPort(e.target.value)}
              disabled={blocked}
            />
            <small>{ko.sshPortHint}</small>
          </label>
          <div className="network-apply-row">
            <span />
            <Button type="submit" disabled={blocked}>
              <Terminal size={15} />
              {ko.sshApply}
            </Button>
          </div>
        </form>

        <Dialog open={confirmOpen} onOpenChange={setConfirmOpen}>
          <DialogPopup>
            <DialogHeader>
              <DialogTitle>{ko.sshConfirmTitle}</DialogTitle>
              <DialogDescription>{enabled ? ko.sshConfirmPort : ko.sshConfirmDisable}</DialogDescription>
            </DialogHeader>
            <DialogPanel>
              <InfoRows
                rows={[
                  { label: ko.sshService, value: enabled ? ko.active : ko.inactive },
                  { label: ko.sshPortLabel, value: `${parsedPort}/tcp` },
                ]}
              />
            </DialogPanel>
            <DialogFooter>
              <DialogClose render={<Button variant="outline" disabled={busy} />}>{ko.networkCancel}</DialogClose>
              <Button loading={busy} onClick={() => void executeSave()}>
                {ko.sshApply}
              </Button>
            </DialogFooter>
          </DialogPopup>
        </Dialog>
      </InfoCard>

      <InfoCard title={ko.sshSessionsTitle}>
        <div className="table-scroll">
          <Table variant="card" className="data-table">
            <TableHeader>
              <TableRow>
                <TableHead>{ko.ipAddress}</TableHead>
                <TableHead>{ko.status}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {status.sessions.length ? (
                status.sessions.map((session) => (
                  <TableRow key={`${session.protocol}-${session.ip}`}>
                    <TableCell>
                      <code>{session.ip}</code>
                    </TableCell>
                    <TableCell>
                      <Badge variant="success">{ko.connected}</Badge>
                    </TableCell>
                  </TableRow>
                ))
              ) : (
                <TableRow>
                  <TableCell colSpan={2} className="table-empty">
                    {ko.sshNoSessions}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </div>
      </InfoCard>
    </div>
  );
}

export function SSHManagementPage({
  serverIp,
  onSessionExpired,
}: {
  serverIp?: string;
  onSessionExpired?: () => void;
}) {
  const toast = useToast();
  const [status, setStatus] = useState<SSHStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/system/ssh", { cache: "no-store", signal: AbortSignal.timeout(6000) });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!response.ok) throw new Error();
      setStatus((await response.json()) as SSHStatus);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [onSessionExpired]);

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), 5000);
    return () => clearInterval(timer);
  }, [refresh]);

  async function save(payload: { enabled: boolean; port: number }): Promise<boolean> {
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/system/ssh", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify(payload),
        signal: AbortSignal.timeout(12000),
      });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!response.ok) {
        const code = await readErrorCode(response);
        setError(sshErrorMessages[code] ?? ko.sshErrFailed);
        return false;
      }
      setStatus((await response.json()) as SSHStatus);
      toast.success(payload.enabled ? `SSH 서비스 설정을 적용했습니다 (${payload.port}/tcp).` : "SSH 서비스를 비활성화했습니다.");
      return true;
    } catch {
      setError(ko.sshErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="info-stack">
      <WebTerminalCard onSessionExpired={onSessionExpired} />
      <SSHView status={status} serverIp={serverIp} loading={loading} failed={failed} busy={busy} error={error} onRetry={() => void refresh()} onSave={save} />
    </div>
  );
}

export function TimeRegionView({
  status,
  loading = false,
  failed = false,
  busy = false,
  error = "",
  onRetry,
  onSave,
}: {
  status: TimeStatus | null;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  error?: string;
  onRetry?: () => void;
  onSave?: (payload: { timezone: string; ntpEnabled: boolean; ntpServers: string[] }) => Promise<boolean>;
}) {
  const [timezone, setTimezone] = useState(status?.timezone ?? "Asia/Seoul");
  const [ntpEnabled, setNtpEnabled] = useState(status?.ntpEnabled ?? true);
  const [ntpServers, setNtpServers] = useState((status?.ntpServers ?? []).join(", "));

  useEffect(() => {
    if (!status) return;
    setTimezone(status.timezone);
    setNtpEnabled(status.ntpEnabled);
    setNtpServers((status.ntpServers ?? []).join(", "));
  }, [status?.timezone, status?.ntpEnabled, status?.ntpServers?.join(",")]);

  if (loading && !status) {
    return (
      <InfoCard title={ko.region}>
        <p className="empty-copy">{ko.timeLoading}</p>
      </InfoCard>
    );
  }
  if (failed || !status) {
    return (
      <InfoCard title={ko.region}>
        <p className="empty-copy">{ko.timeUnavailable}</p>
        {onRetry && (
          <div className="action-row">
            <Button variant="outline" onClick={onRetry}>
              <RefreshCw size={15} />
              {ko.retry}
            </Button>
          </div>
        )}
      </InfoCard>
    );
  }

  const blocked = busy || status.conflict;

  function submit(event: FormEvent) {
    event.preventDefault();
    const list = ntpServers
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    void onSave?.({ timezone: timezone.trim(), ntpEnabled, ntpServers: list });
  }

  return (
    <div className="info-stack">
      {error && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {status.conflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.timeConflictTitle}</AlertTitle>
          <AlertDescription>
            {ko.networkConflictBody} {status.conflictIssue}
          </AlertDescription>
        </Alert>
      )}

      <InfoCard title={ko.region}>
        <div className="network-card-badges">
          <Badge variant={status.ntpSynchronized ? "success" : "outline"}>
            {ko.timeSyncStatus}: {status.ntpSynchronized ? ko.timeSynced : ko.timeNotSynced}
          </Badge>
        </div>
        <InfoRows
          rows={[
            { label: ko.language, value: ko.korean },
            { label: ko.systemTime, value: status.systemTime || ko.pendingData },
          ]}
        />
        <p className="empty-copy">{ko.timeLanguageHint}</p>

        <form className="network-form" onSubmit={submit}>
          <label className="network-input-group">
            <span>{ko.timezone}</span>
            <Input
              list="satronix-timezones"
              value={timezone}
              onChange={(e) => setTimezone(e.target.value)}
              placeholder="Asia/Seoul"
              disabled={blocked}
            />
            <datalist id="satronix-timezones">
              {(status.timezones ?? []).map((tz) => (
                <option key={tz} value={tz} />
              ))}
            </datalist>
          </label>
          <label className="network-switch-row">
            <Switch checked={ntpEnabled} onCheckedChange={setNtpEnabled} disabled={blocked} />
            <span>{ko.timeNtpToggle}</span>
          </label>
          <label className="network-input-group">
            <span>{ko.ntpServer}</span>
            <Input
              value={ntpServers}
              onChange={(e) => setNtpServers(e.target.value)}
              placeholder="time.cloudflare.com, pool.ntp.org"
              disabled={blocked || !ntpEnabled}
            />
            <small>{ko.timeNtpServersHint}</small>
          </label>
          <div className="network-apply-row">
            <span />
            <Button type="submit" loading={busy} disabled={blocked}>
              <Clock size={15} />
              {ko.timeApply}
            </Button>
          </div>
        </form>
      </InfoCard>
    </div>
  );
}

export function TimeRegionPage({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const [status, setStatus] = useState<TimeStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/system/time", { cache: "no-store", signal: AbortSignal.timeout(6000) });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!response.ok) throw new Error();
      setStatus((await response.json()) as TimeStatus);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [onSessionExpired]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function save(payload: { timezone: string; ntpEnabled: boolean; ntpServers: string[] }): Promise<boolean> {
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/system/time", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify(payload),
        signal: AbortSignal.timeout(12000),
      });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!response.ok) {
        const code = await readErrorCode(response);
        setError(timeErrorMessages[code] ?? ko.timeErrFailed);
        return false;
      }
      setStatus((await response.json()) as TimeStatus);
      return true;
    } catch {
      setError(ko.timeErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return <TimeRegionView status={status} loading={loading} failed={failed} busy={busy} error={error} onRetry={() => void refresh()} onSave={save} />;
}

function externalDeviceMounts(dev: ExternalDevice): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const mp of [...dev.mountPoints, ...dev.partitions.flatMap((p) => p.mountPoints)]) {
    if (mp && !seen.has(mp)) {
      seen.add(mp);
      out.push(mp);
    }
  }
  return out;
}

function externalDeviceUnmountError(code?: string): string {
  switch (code) {
    case "device_protected":
      return ko.externalDeviceProtected;
    case "device_not_mounted":
      return ko.externalDeviceNotMounted;
    default:
      return ko.externalDeviceUnmountFailed;
  }
}

function ExternalDeviceManageDialog({
  dev,
  onSnapshot,
  onRetry,
}: {
  dev: ExternalDevice;
  onSnapshot?: (snapshot: ExternalDevicesSnapshot) => void;
  onRetry?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [unmounting, setUnmounting] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const mounts = externalDeviceMounts(dev);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next) {
      setError("");
      setSuccess("");
    }
  }

  async function unmountDevice() {
    if (unmounting || mounts.length === 0) return;
    setUnmounting(true);
    setError("");
    setSuccess("");
    try {
      const response = await fetch("/api/system/external-devices/unmount", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ device: dev.device }),
        signal: AbortSignal.timeout(20000),
      });
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(externalDeviceUnmountError(data.code));
      }
      const next = (await response.json()) as ExternalDevicesSnapshot;
      setSuccess(ko.externalDeviceUnmountSuccess);
      onSnapshot?.(next);
      if (!onSnapshot) onRetry?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.externalDeviceUnmountFailed);
    } finally {
      setUnmounting(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>{ko.manageAction}</DialogTrigger>
      <DialogPopup>
        <DialogHeader>
          <DialogTitle>{dev.device} · {ko.externalDeviceManageTitle}</DialogTitle>
          <DialogDescription>{dev.model || ko.unavailable} · {formatCapacity(dev.sizeBytes, "GB")} GB</DialogDescription>
        </DialogHeader>
        <DialogPanel>
          <div className="info-stack">
            <InfoRows
              rows={[
                { label: ko.name, value: <code>{dev.device}</code> },
                { label: ko.model, value: dev.model || ko.unavailable },
                { label: ko.serialNumber, value: dev.serial || "—" },
                { label: ko.externalDeviceTransport, value: dev.transport ? dev.transport.toUpperCase() : "—" },
                { label: ko.filesystem, value: dev.filesystem || dev.partitions.map((p) => p.filesystem).filter(Boolean).join(", ") || "—" },
                { label: ko.mountPoint, value: mounts.length ? mounts.join(", ") : "—" },
                { label: ko.status, value: dev.backupRegistered ? ko.externalDeviceBackupRegistered : dev.inUse ? ko.externalDeviceInUse : ko.externalDeviceStandby },
              ]}
            />
            {mounts.length > 0 ? (
              <Alert><AlertDescription>{ko.externalDeviceUnmountHint}</AlertDescription></Alert>
            ) : (
              <p className="empty-copy">{ko.externalDeviceNotMounted}</p>
            )}
            {success && <Alert variant="success"><AlertDescription>{success}</AlertDescription></Alert>}
            {error && <p role="alert" className="volume-error">{error}</p>}
            <div className="action-row">
              <Button variant="outline" loading={unmounting} disabled={unmounting || mounts.length === 0} onClick={() => void unmountDevice()}>
                {ko.externalDeviceUnmountAction}
              </Button>
              <Button size="sm" variant="outline" render={<a href="#/maintenance/data-backup" />}>{ko.externalDeviceGoBackup}</Button>
            </div>
          </div>
        </DialogPanel>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

export function ExternalDevicesView({
  snapshot,
  loading = false,
  failed = false,
  onRetry,
  onSnapshot,
}: {
  snapshot: ExternalDevicesSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  onSnapshot?: (snapshot: ExternalDevicesSnapshot) => void;
}) {
  if (loading && !snapshot) {
    return (
      <InfoCard title={ko.externalDeviceList}>
        <p className="empty-copy">{ko.externalDevicesLoading}</p>
      </InfoCard>
    );
  }
  if (failed || !snapshot) {
    return (
      <InfoCard title={ko.externalDeviceList}>
        <p className="empty-copy">{ko.externalDevicesUnavailable}</p>
        {onRetry && (
          <div className="action-row">
            <Button variant="outline" onClick={onRetry}>
              <RefreshCw size={15} />
              {ko.retry}
            </Button>
          </div>
        )}
      </InfoCard>
    );
  }

  return (
    <InfoCard title={ko.externalDeviceList}>
      <div className="firewall-section-head">
        <span />
        {onRetry && (
          <Button variant="outline" size="sm" onClick={onRetry}>
            <RefreshCw size={14} />
            {ko.refreshStorage}
          </Button>
        )}
      </div>
      <div className="table-scroll">
        <Table variant="card" className="data-table">
          <TableHeader>
            <TableRow>
              <TableHead>{ko.name}</TableHead>
              <TableHead>{ko.model}</TableHead>
              <TableHead>{ko.externalDeviceTransport}</TableHead>
              <TableHead>{ko.capacityGB}</TableHead>
              <TableHead>{ko.filesystem}</TableHead>
              <TableHead>{ko.mountPoint}</TableHead>
              <TableHead>{ko.status}</TableHead>
              <TableHead>{ko.manageAction}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {snapshot.devices.length ? (
              snapshot.devices.map((dev) => (
                <TableRow key={dev.device}>
                  <TableCell>
                    <div className="storage-device">
                      <Usb size={16} />
                      <code>{dev.device}</code>
                    </div>
                  </TableCell>
                  <TableCell>{dev.model || ko.unavailable}</TableCell>
                  <TableCell>{dev.transport ? dev.transport.toUpperCase() : "—"}</TableCell>
                  <TableCell>{formatCapacity(dev.sizeBytes, "GB")} GB</TableCell>
                  <TableCell>{dev.filesystem || dev.partitions.map((p) => p.filesystem).filter(Boolean).join(", ") || "—"}</TableCell>
                  <TableCell>
                    {dev.mountPoints.length
                      ? dev.mountPoints.join(", ")
                      : dev.partitions.flatMap((p) => p.mountPoints).join(", ") || "—"}
                  </TableCell>
                  <TableCell>
                    <Badge variant={dev.backupRegistered ? "success" : dev.inUse ? "info" : "outline"}>
                      {dev.backupRegistered
                        ? ko.externalDeviceBackupRegistered
                        : dev.inUse
                          ? ko.externalDeviceInUse
                          : ko.externalDeviceStandby}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <ExternalDeviceManageDialog dev={dev} onSnapshot={onSnapshot} onRetry={onRetry} />
                  </TableCell>
                </TableRow>
              ))
            ) : (
              <TableRow>
                <TableCell colSpan={8} className="table-empty">
                  {ko.noDevices}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </InfoCard>
  );
}

export function ExternalDevicesPage({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const [snapshot, setSnapshot] = useState<ExternalDevicesSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const response = await fetch("/api/system/external-devices", { cache: "no-store", signal: AbortSignal.timeout(6000) });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!response.ok) throw new Error();
      setSnapshot((await response.json()) as ExternalDevicesSnapshot);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [onSessionExpired]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return <ExternalDevicesView snapshot={snapshot} loading={loading} failed={failed} onRetry={() => void refresh()} onSnapshot={setSnapshot} />;
}
