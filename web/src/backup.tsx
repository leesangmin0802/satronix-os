import {
  useCallback,
  useEffect,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import { SectionNav } from "./section-nav";
import {
  Archive,
  Download,
  HardDrive,
  KeyRound,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Trash2,
  Upload,
} from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import {
  Dialog,
  DialogPopup,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogPanel,
  DialogFooter,
} from "./components/ui/dialog";
import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
} from "./components/ui/empty";
import { Field, FieldLabel } from "./components/ui/field";
import { Input } from "./components/ui/input";
import { Progress } from "./components/ui/progress";
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectPopup,
  SelectItem,
} from "./components/ui/select";
import { Spinner } from "./components/ui/spinner";
import { Switch } from "./components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "./components/ui/table";
import { Tabs, TabsList, TabsTab, TabsPanel } from "./components/ui/tabs";
import { ko } from "./messages";

type DiskIdentity = {
  device: string;
  majorMinor: string;
  diskSequence: string;
  sizeBytes: number;
  serial: string;
  wwn: string;
};
type Target = {
  disk: DiskIdentity;
  device: string;
  majorMinor: string;
  sizeBytes: number;
  filesystem: string;
  uuid: string;
  external: boolean;
};
type Share = { id: string; name: string; volumeId: string; volumeName: string };
type Snapshot = {
  id: string;
  shareId: string;
  shareName: string;
  time: string;
  path: string;
  totalBytes?: number;
  files?: number;
};
type Repository = {
  id: string;
  name: string;
  fsUuid: string;
  filesystem: string;
  ready: boolean;
  error?: string;
  connected: boolean;
  device?: string;
  capacityBytes?: number;
  availableBytes?: number;
  snapshots: Snapshot[];
  updatedAt: string;
};
type Plan = {
  id: string;
  name: string;
  repositoryId: string;
  shareId: string;
  schedule: "manual" | "daily" | "weekly";
  hour: number;
  minute: number;
  weekday: number;
  nextRun: string;
  lastRun: string;
};
type Job = {
  id: string;
  action: string;
  repositoryId?: string;
  planId?: string;
  shareName?: string;
  name?: string;
  snapshotId?: string;
  destination?: string;
  state: string;
  error?: string;
  progress: number;
  bytesDone: number;
  totalBytes: number;
  scheduled: boolean;
  updatedAt: string;
};
type Status = {
  enabled: boolean;
  timezone: string;
  repositories: Repository[];
  plans: Plan[];
  jobs: Job[];
  targets: Target[];
  shares: Share[];
};
type Action = {
  action: string;
  repositoryId?: string;
  planId?: string;
  name?: string;
  target?: Target;
  confirmation?: string;
  key?: string;
  snapshotId?: string;
  shareId?: string;
  destination?: string;
};
type DialogState =
  | { kind: "prepare" | "import" }
  | { kind: "plan"; plan?: Plan }
  | { kind: "restore"; repo: Repository; snapshot: Snapshot }
  | { kind: "key"; repo: Repository }
  | { kind: "delete-plan"; plan: Plan }
  | { kind: "disconnect"; repo: Repository };
const phases: Record<string, string> = {
  queued: ko.backupQueued,
  checking: ko.backupChecking,
  formatting: ko.backupFormatting,
  initializing: ko.backupInitializing,
  snapshotting: ko.backupSnapshotting,
  "backing-up": ko.backupRunning,
  restoring: ko.backupRestoring,
  publishing: ko.backupPublishing,
  verifying: ko.backupVerifying,
  complete: ko.completed,
  failed: ko.backupFailed,
};
const kinds: Record<string, string> = {
  prepare: ko.backupPrepare,
  "retry-prepare": ko.backupRetryPrepare,
  import: ko.backupImport,
  backup: ko.backupNow,
  restore: ko.backupRestore,
  refresh: ko.backupRefresh,
  verify: ko.backupVerify,
};
const errors: Record<string, string> = {
  backup_disabled: ko.backupDisabled,
  backup_busy: ko.backupBusy,
  backup_disconnected: ko.backupDisconnected,
  backup_disk_changed: ko.backupDiskChanged,
  protected_disk: ko.backupProtected,
  disk_in_use: ko.backupDiskInUse,
  disk_not_empty: ko.backupDiskNotEmpty,
  backup_invalid_key: ko.backupInvalidKey,
  backup_repository_exists: ko.backupRepoExists,
  backup_repository_changed: ko.backupRepoChanged,
  backup_invalid_repository: ko.backupInvalidRepo,
  backup_unsupported_filesystem: ko.backupUnsupportedFS,
  backup_multidevice: ko.backupMultiDevice,
  backup_not_found: ko.backupNotFound,
  backup_not_ready: ko.backupNotReady,
  backup_repository_in_use: ko.backupRepoInUse,
  backup_key_remove_failed: ko.backupKeyRemoveFailed,
  backup_destination_exists: ko.backupDestinationExists,
  backup_source_unavailable: ko.backupSourceUnavailable,
  backup_destination_changed: ko.backupDestinationChanged,
  backup_unsafe_path: ko.backupUnsafePath,
  backup_nested_mount: ko.backupNestedMount,
  backup_nested_subvolume: ko.backupNestedSubvolume,
  backup_snapshot_failed: ko.backupSnapshotFailed,
  backup_incomplete: ko.backupIncomplete,
  backup_engine_failed: ko.backupEngineFailed,
  backup_mount_failed: ko.backupMountFailed,
  backup_unmount_failed: ko.backupUnmountFailed,
  backup_interrupted: ko.backupInterrupted,
  confirmation_required: ko.backupConfirm,
  backup_scratch_exists: ko.backupScratch,
  backup_restore_failed: ko.backupRestoreFailed,
};
function failure(code?: string) {
  return errors[code ?? ""] ?? ko.backupUnavailable;
}
async function request<T>(
  route: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(`/api/backup${route}`, {
    method,
    cache: "no-store",
    signal: signal ?? AbortSignal.timeout(12000),
    ...(body !== undefined
      ? {
          headers: {
            "Content-Type": "application/json",
            "X-Satronix-Request": "1",
          },
          body: JSON.stringify(body),
        }
      : {}),
  });
  if (!response.ok)
    throw new Error(failure((await response.json().catch(() => ({}))).code));
  return (await response.json()) as T;
}
function timeLabel(value?: string) {
  if (!value || value.startsWith("0001-")) return "—";
  return new Date(value).toLocaleString("ko-KR", {
    dateStyle: "medium",
    timeStyle: "short",
  });
}
function capacity(bytes?: number) {
  if (bytes === undefined) return "—";
  if (bytes > 0 && bytes < 10_000_000) return "< 0.01 GB";
  return `${(bytes / 1_000_000_000).toLocaleString("ko-KR", { maximumFractionDigits: 2 })} GB`;
}
function scheduleLabel(plan: Plan) {
  const time = `${String(plan.hour).padStart(2, "0")}:${String(plan.minute).padStart(2, "0")}`;
  return plan.schedule === "manual"
    ? ko.backupManual
    : plan.schedule === "daily"
      ? `${ko.backupDaily} ${time}`
      : `${ko.backupWeekly} ${weekdays[plan.weekday]} ${time}`;
}
const weekdays = [
  "일요일",
  "월요일",
  "화요일",
  "수요일",
  "목요일",
  "금요일",
  "토요일",
];
function EmptyState({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children?: ReactNode;
}) {
  return (
    <Empty className="min-h-44">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Archive />
        </EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        {description && <EmptyDescription>{description}</EmptyDescription>}
      </EmptyHeader>
      {children}
    </Empty>
  );
}
function SelectField({
  label,
  value,
  onChange,
  choices,
  placeholder,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  choices: { value: string; label: string }[];
  placeholder?: string;
}) {
  return (
    <Field>
      <FieldLabel>{label}</FieldLabel>
      <Select
        items={choices}
        value={value}
        onValueChange={(value) => onChange(value ?? "")}
      >
        <SelectTrigger>
          <SelectValue placeholder={placeholder ?? "선택"} />
        </SelectTrigger>
        <SelectPopup>
          {choices.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectPopup>
      </Select>
    </Field>
  );
}
function FormDialog({
  title,
  description,
  close,
  submit,
  children,
  valid,
  label = ko.save,
  destructive = false,
}: {
  title: string;
  description?: string;
  close: () => void;
  submit: () => Promise<void>;
  children: ReactNode;
  valid: boolean;
  label?: string;
  destructive?: boolean;
}) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function handle(event: FormEvent) {
    event.preventDefault();
    if (!valid) return;
    setBusy(true);
    setError("");
    try {
      await submit();
      close();
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.backupUnavailable);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <DialogPopup showCloseButton={!busy}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>
        <form className="flex min-h-0 flex-col" onSubmit={handle}>
          <DialogPanel className="grid gap-4">
            {children}
            {error && (
              <Alert variant="error">
                <AlertTitle>{error}</AlertTitle>
              </Alert>
            )}
          </DialogPanel>
          <DialogFooter className="shrink-0">
            <Button variant="outline" disabled={busy} onClick={close}>
              {ko.close}
            </Button>
            <Button
              type="submit"
              variant={destructive ? "destructive" : "default"}
              loading={busy}
              disabled={!valid}
            >
              {label}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}
function RepositoryDialog({
  kind,
  data,
  close,
  submit,
}: {
  kind: "prepare" | "import";
  data: Status;
  close: () => void;
  submit: (a: Action) => Promise<void>;
}) {
  const available = data.targets.filter(
    (target) =>
      !data.repositories.some(
        (repo) => repo.fsUuid === target.uuid && target.uuid,
      ) && !(kind === "import" && !target.filesystem),
  );
  const [selected, setSelected] = useState(available[0]?.device ?? "");
  const [name, setName] = useState("");
  const [key, setKey] = useState("");
  const [confirm, setConfirm] = useState("");
  const target = available.find((item) => item.device === selected);
  const blank = target && !target.filesystem;
  return (
    <FormDialog
      title={kind === "import" ? ko.backupImport : ko.backupPrepare}
      description={ko.backupTargetDescription}
      close={close}
      submit={async () => {
        if (target)
          await submit({
            action: kind,
            name,
            target,
            confirmation: confirm,
            ...(kind === "import" ? { key } : {}),
          });
      }}
      valid={
        !!target &&
        !!name.trim() &&
        confirm === target?.device &&
        (kind !== "import" || key.length === 43)
      }
      label={kind === "import" ? ko.backupImport : ko.backupPrepare}
      destructive={!!blank}
    >
      <SelectField
        label={ko.backupDisk}
        value={selected}
        onChange={(value) => {
          setSelected(value);
          setConfirm("");
        }}
        choices={available.map((item) => ({
          value: item.device,
          label: `${item.device} · ${capacity(item.sizeBytes)} · ${item.filesystem || ko.backupBlank}${item.external ? ` · ${ko.backupExternal}` : ""}`,
        }))}
      />
      {!available.length && (
        <Alert variant="warning">
          <AlertTitle>{ko.backupNoDisk}</AlertTitle>
          <AlertDescription>{ko.backupDiskHint}</AlertDescription>
        </Alert>
      )}
      <Field>
        <FieldLabel>{ko.backupRepositoryName}</FieldLabel>
        <Input
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder="External Backup"
          maxLength={128}
          required
        />
      </Field>
      {target && (
        <Alert variant={blank ? "warning" : "default"}>
          <AlertTitle>
            {blank
              ? ko.backupFormatWarning
              : kind === "import"
                ? ko.backupImportWarning
                : ko.backupExistingWarning}
          </AlertTitle>
          <AlertDescription>
            {target.device} · {capacity(target.sizeBytes)}
            {blank ? " · Btrfs" : ` · ${target.filesystem}`}
          </AlertDescription>
        </Alert>
      )}
      {kind === "import" && (
        <Field>
          <FieldLabel>{ko.backupRecoveryKey}</FieldLabel>
          <Input
            type="password"
            autoComplete="off"
            value={key}
            onChange={(event) => setKey(event.target.value.trim())}
          />
        </Field>
      )}
      {target && (
        <Field>
          <FieldLabel>{ko.backupTypeDisk}</FieldLabel>
          <Input
            placeholder={target.device}
            value={confirm}
            onChange={(event) => setConfirm(event.target.value)}
            required
          />
        </Field>
      )}
    </FormDialog>
  );
}
function PlanDialog({
  plan,
  data,
  close,
  refresh,
}: {
  plan?: Plan;
  data: Status;
  close: () => void;
  refresh: () => Promise<void>;
}) {
  const repos = data.repositories.filter((repo) => repo.ready);
  const [name, setName] = useState(plan?.name ?? "");
  const [repositoryId, setRepo] = useState(
    plan?.repositoryId ?? repos[0]?.id ?? "",
  );
  const [shareId, setShare] = useState(
    plan?.shareId ?? data.shares[0]?.id ?? "",
  );
  const [schedule, setSchedule] = useState<Plan["schedule"]>(
    plan?.schedule ?? "manual",
  );
  const [hour, setHour] = useState(plan?.hour ?? 2);
  const [minute, setMinute] = useState(plan?.minute ?? 0);
  const [weekday, setWeekday] = useState(plan?.weekday ?? 1);
  return (
    <FormDialog
      title={plan ? ko.backupEditPlan : ko.backupNewPlan}
      description={`${ko.backupScheduleHint} (${data.timezone})`}
      close={close}
      submit={async () => {
        await request("/plans", "POST", {
          id: plan?.id ?? "",
          name,
          repositoryId,
          shareId,
          schedule,
          hour,
          minute,
          weekday,
        });
        await refresh();
      }}
      valid={
        !!name.trim() &&
        repos.some((r) => r.id === repositoryId) &&
        data.shares.some((s) => s.id === shareId) &&
        Number.isInteger(hour) &&
        hour >= 0 &&
        hour < 24 &&
        Number.isInteger(minute) &&
        minute >= 0 &&
        minute < 60
      }
    >
      <Field>
        <FieldLabel>{ko.backupPlanName}</FieldLabel>
        <Input
          value={name}
          onChange={(event) => setName(event.target.value)}
          required
          placeholder="Daily backup"
        />
      </Field>
      <SelectField
        label={ko.backupRepository}
        value={repositoryId}
        onChange={setRepo}
        choices={repos.map((repo) => ({ value: repo.id, label: repo.name }))}
      />
      <SelectField
        label={ko.backupSource}
        value={shareId}
        onChange={setShare}
        choices={data.shares.map((share) => ({
          value: share.id,
          label: `${share.name} · ${share.volumeName}`,
        }))}
      />
      <SelectField
        label={ko.backupSchedule}
        value={schedule}
        onChange={(value) => setSchedule(value as Plan["schedule"])}
        choices={[
          { value: "manual", label: ko.backupManual },
          { value: "daily", label: ko.backupDaily },
          { value: "weekly", label: ko.backupWeekly },
        ]}
      />
      {schedule !== "manual" && (
        <Field>
          <FieldLabel>{ko.backupTime}</FieldLabel>
          <Input
            type="time"
            value={`${String(hour).padStart(2, "0")}:${String(minute).padStart(2, "0")}`}
            onChange={(event) => {
              const [h, m] = event.target.value.split(":").map(Number);
              setHour(h);
              setMinute(m);
            }}
          />
        </Field>
      )}
      {schedule === "weekly" && (
        <SelectField
          label={ko.backupWeekday}
          value={String(weekday)}
          onChange={(value) => setWeekday(Number(value))}
          choices={weekdays.map((label, index) => ({
            value: String(index),
            label,
          }))}
        />
      )}
    </FormDialog>
  );
}
function RestoreDialog({
  repo,
  snapshot,
  data,
  close,
  submit,
}: {
  repo: Repository;
  snapshot: Snapshot;
  data: Status;
  close: () => void;
  submit: (a: Action) => Promise<void>;
}) {
  const [shareId, setShare] = useState(
    data.shares.find((s) => s.id === snapshot.shareId)?.id ??
      data.shares[0]?.id ??
      "",
  );
  const [name, setName] = useState(
    `Restored-${snapshot.time.slice(0, 10).replaceAll("-", "")}-${snapshot.id.slice(0, 6)}`,
  );
  const [confirm, setConfirm] = useState("");
  return (
    <FormDialog
      title={ko.backupRestore}
      description={`${snapshot.shareName} · ${timeLabel(snapshot.time)}`}
      close={close}
      submit={() =>
        submit({
          action: "restore",
          repositoryId: repo.id,
          snapshotId: snapshot.id,
          shareId,
          destination: name,
          confirmation: confirm,
        })
      }
      valid={!!shareId && !!name.trim() && name === confirm}
      label={ko.backupRestore}
    >
      <Alert>
        <AlertTitle>{ko.backupRestoreHint}</AlertTitle>
        <AlertDescription>{ko.backupRestoreVerifyHint}</AlertDescription>
      </Alert>
      <SelectField
        label={ko.backupRestoreTarget}
        value={shareId}
        onChange={setShare}
        choices={data.shares.map((share) => ({
          value: share.id,
          label: `${share.name} · ${share.volumeName}`,
        }))}
      />
      <Field>
        <FieldLabel>{ko.backupRestoreName}</FieldLabel>
        <Input
          value={name}
          onChange={(event) => {
            setName(event.target.value);
            setConfirm("");
          }}
          required
        />
      </Field>
      <Field>
        <FieldLabel>{ko.backupConfirmFolder}</FieldLabel>
        <Input
          value={confirm}
          onChange={(event) => setConfirm(event.target.value)}
          placeholder={name}
        />
      </Field>
    </FormDialog>
  );
}
function KeyDialog({ repo, close }: { repo: Repository; close: () => void }) {
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function reveal() {
    setBusy(true);
    try {
      setKey(
        (await request<{ key: string }>(`/repositories/${repo.id}/key`)).key,
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.backupUnavailable);
    } finally {
      setBusy(false);
    }
  }
  function download() {
    const url = URL.createObjectURL(
      new Blob([key + "\n"], { type: "text/plain" }),
    );
    const link = document.createElement("a");
    link.href = url;
    link.download = `satronix-backup-${repo.id}-recovery-key.txt`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogPopup>
        <DialogHeader>
          <DialogTitle>{ko.backupRecoveryKey}</DialogTitle>
          <DialogDescription>{repo.name}</DialogDescription>
        </DialogHeader>
        <DialogPanel className="grid gap-3">
          <Alert variant="warning">
            <AlertTitle>{ko.backupKeyWarning}</AlertTitle>
            <AlertDescription>{ko.backupKeyHint}</AlertDescription>
          </Alert>
          {key ? (
            <Field>
              <FieldLabel>{ko.backupRecoveryKey}</FieldLabel>
              <Input
                value={key}
                readOnly
                className="font-mono"
                onFocus={(event) => event.target.select()}
              />
            </Field>
          ) : (
            <Button loading={busy} onClick={reveal}>
              <KeyRound />
              {ko.backupRevealKey}
            </Button>
          )}
          {error && (
            <Alert variant="error">
              <AlertTitle>{error}</AlertTitle>
            </Alert>
          )}
        </DialogPanel>
        <DialogFooter>
          <Button variant="outline" onClick={close}>
            {ko.close}
          </Button>
          <Button disabled={!key} onClick={download}>
            <Download />
            {ko.backupDownloadKey}
          </Button>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}
function DisconnectDialog({
  repo,
  close,
  refresh,
}: {
  repo: Repository;
  close: () => void;
  refresh: () => Promise<void>;
}) {
  const [confirmation, setConfirmation] = useState("");
  return (
    <FormDialog
      title={ko.backupDisconnect}
      description={repo.name}
      close={close}
      valid={confirmation === repo.name}
      label={ko.backupDisconnect}
      destructive
      submit={async () => {
        await request(`/repositories/${repo.id}`, "DELETE", { confirmation });
        await refresh();
      }}
    >
      <Alert variant="warning">
        <AlertTitle>{ko.backupDisconnectHint}</AlertTitle>
        <AlertDescription>{ko.backupKeyWarning}</AlertDescription>
      </Alert>
      <Field>
        <FieldLabel>{ko.backupDisconnectConfirm}</FieldLabel>
        <Input
          value={confirmation}
          onChange={(event) => setConfirmation(event.target.value)}
          placeholder={repo.name}
        />
      </Field>
    </FormDialog>
  );
}
function Jobs({ jobs }: { jobs: Job[] }) {
  return jobs.length ? (
    <Card>
      <CardHeader>
        <CardTitle>{ko.backupJobs}</CardTitle>
      </CardHeader>
      <CardPanel className="grid gap-2">
        {jobs.slice(0, 20).map((job) => (
          <div className="backup-job" key={job.id}>
            <div className="backup-job-head">
              <div>
                <strong>
                  {kinds[job.action] ?? job.action}{" "}
                  {job.name || job.shareName || ""}
                </strong>
                <small>
                  {timeLabel(job.updatedAt)}
                  {job.scheduled ? ` · ${ko.backupScheduled}` : ""}
                </small>
              </div>
              <Badge
                variant={
                  job.state === "complete"
                    ? "success"
                    : job.state === "failed"
                      ? "error"
                      : "outline"
                }
              >
                {phases[job.state] ?? job.state}
              </Badge>
            </div>
            {job.state !== "complete" && job.state !== "failed" && (
              <>
                <Progress
                  value={job.progress * 100}
                  aria-label={phases[job.state]}
                />
                <small>
                  {job.totalBytes
                    ? `${capacity(job.bytesDone)} / ${capacity(job.totalBytes)} · ${Math.round(job.progress * 100)}%`
                    : ko.backupWorking}
                </small>
              </>
            )}
            {job.error && <p className="volume-error">{failure(job.error)}</p>}
          </div>
        ))}
      </CardPanel>
    </Card>
  ) : (
    <Card>
      <EmptyState title={ko.backupNoJobs} />
    </Card>
  );
}
export function BackupPage() {
  const [data, setData] = useState<Status | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [dialog, setDialog] = useState<DialogState | null>(null);
  const [tab, setTab] = useState("repositories");
  const refresh = useCallback(async () => {
    try {
      setData(await request<Status>(""));
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.backupUnavailable);
    }
  }, []);
  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), 10000);
    return () => clearInterval(timer);
  }, [refresh]);
  const active = data?.jobs.find(
    (job) => job.state !== "complete" && job.state !== "failed",
  );
  useEffect(() => {
    if (!active) return;
    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    const socket = new WebSocket(
      `${protocol}//${window.location.host}/api/backup/jobs/${active.id}/events`,
    );
    socket.onmessage = (event) => {
      const job = JSON.parse(event.data) as Job;
      setData((current) =>
        current
          ? {
              ...current,
              jobs: current.jobs.map((old) => (old.id === job.id ? job : old)),
            }
          : current,
      );
      if (job.state === "complete" || job.state === "failed") void refresh();
    };
    const timer = setInterval(() => void refresh(), 4000);
    return () => {
      socket.close();
      clearInterval(timer);
    };
  }, [active?.id, refresh]);
  async function submit(a: Action) {
    const job = await request<Job>("/actions", "POST", a);
    setData((current) =>
      current
        ? {
            ...current,
            jobs: [job, ...current.jobs.filter((old) => old.id !== job.id)],
          }
        : current,
    );
    await refresh();
  }
  async function run(a: Action) {
    setBusy(true);
    setError("");
    try {
      await submit(a);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.backupUnavailable);
    } finally {
      setBusy(false);
    }
  }
  async function toggle(enabled: boolean) {
    setBusy(true);
    setError("");
    try {
      await request("/settings", "PUT", { enabled });
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.backupUnavailable);
    } finally {
      setBusy(false);
    }
  }
  const disabled = !data?.enabled || !!active || busy;
  const close = () => setDialog(null);
  return (
    <>
      <div className="page-heading">
        <div>
          <h1>{ko.dataBackup}</h1>
          <p>{ko.backupDescription}</p>
        </div>
        <Button variant="outline" onClick={refresh}>
          <RefreshCw />
          {ko.refreshStorage}
        </Button>
      </div>
      <SectionNav page="data-backup" />
      {error && (
        <Alert variant="error" className="mb-4">
          <AlertTitle>{error}</AlertTitle>
        </Alert>
      )}
      {!data ? (
        <Card>
          <div className="file-preview-loading">
            <Spinner />
            {ko.backupLoading}
          </div>
        </Card>
      ) : (
        <div className="info-stack">
          <Card>
            <CardPanel className="backup-service">
              <div className="volume-job-icon">
                <Archive size={20} />
              </div>
              <div className="file-setting-copy">
                <strong>{ko.backupService}</strong>
                <p>{ko.backupServiceHint}</p>
              </div>
              <Badge variant={data.enabled ? "success" : "outline"}>
                {data.enabled ? ko.active : ko.inactive}
              </Badge>
              <Switch
                aria-label={ko.backupService}
                checked={data.enabled}
                disabled={busy}
                onCheckedChange={toggle}
              />
            </CardPanel>
          </Card>
          <div className="backup-summary">
            <Card>
              <CardPanel>
                <span>{ko.backupRepositories}</span>
                <strong>
                  {data.repositories.filter((r) => r.ready).length}
                </strong>
                <small>
                  {data.repositories.filter((r) => r.connected).length}{" "}
                  {ko.backupConnected}
                </small>
              </CardPanel>
            </Card>
            <Card>
              <CardPanel>
                <span>{ko.backupPlans}</span>
                <strong>{data.plans.length}</strong>
                <small>
                  {data.plans.filter((p) => p.schedule !== "manual").length}{" "}
                  {ko.backupScheduled}
                </small>
              </CardPanel>
            </Card>
            <Card>
              <CardPanel>
                <span>{ko.backupSnapshots}</span>
                <strong>
                  {data.repositories.reduce(
                    (sum, repo) => sum + repo.snapshots.length,
                    0,
                  )}
                </strong>
                <small>{ko.backupEncrypted}</small>
              </CardPanel>
            </Card>
          </div>
          {!data.enabled && (
            <Alert>
              <AlertTitle>{ko.backupDisabled}</AlertTitle>
              <AlertDescription>{ko.backupEnableHint}</AlertDescription>
            </Alert>
          )}
          {active && <Jobs jobs={[active]} />}
          <Tabs
            value={tab}
            onValueChange={(value) => setTab(value as string)}
            className="system-tabs"
          >
            <div className="tabs-scroll">
              <TabsList variant="underline">
                <TabsTab value="repositories">{ko.backupRepositories}</TabsTab>
                <TabsTab value="plans">{ko.backupPlans}</TabsTab>
                <TabsTab value="restore">{ko.backupRestore}</TabsTab>
                <TabsTab value="history">{ko.backupHistory}</TabsTab>
              </TabsList>
            </div>
            <TabsPanel value="repositories">
              <Card>
                <CardHeader className="flex-row items-center justify-between gap-2 flex-wrap">
                  <CardTitle>{ko.backupRepositories}</CardTitle>
                  <div className="backup-actions">
                    <Button
                      variant="outline"
                      disabled={disabled}
                      onClick={() => setDialog({ kind: "import" })}
                    >
                      <Upload />
                      {ko.backupImport}
                    </Button>
                    <Button
                      disabled={disabled}
                      onClick={() => setDialog({ kind: "prepare" })}
                    >
                      <Plus />
                      {ko.backupPrepare}
                    </Button>
                  </div>
                </CardHeader>
                <CardPanel>
                  {data.repositories.length ? (
                    <div className="backup-repositories">
                      {data.repositories.map((repo) => (
                        <div className="backup-repo" key={repo.id}>
                          <div className="backup-repo-head">
                            <div className="volume-job-icon">
                              <HardDrive />
                            </div>
                            <div>
                              <strong>{repo.name}</strong>
                              <small>
                                {repo.device || ko.backupOffline} ·{" "}
                                {repo.filesystem.toUpperCase()}
                              </small>
                            </div>
                            <Badge
                              variant={
                                repo.ready && repo.connected
                                  ? "success"
                                  : repo.error
                                    ? "error"
                                    : "outline"
                              }
                            >
                              {repo.error
                                ? ko.backupFailed
                                : !repo.ready
                                  ? ko.backupInitializing
                                  : repo.connected
                                    ? ko.backupConnected
                                    : ko.backupOffline}
                            </Badge>
                          </div>
                          {repo.capacityBytes !== undefined && (
                            <>
                              <div className="backup-space">
                                <span>
                                  {capacity(repo.availableBytes)}{" "}
                                  {ko.backupAvailable}
                                </span>
                                <span>{capacity(repo.capacityBytes)}</span>
                              </div>
                              <Progress
                                value={
                                  repo.capacityBytes
                                    ? Math.max(
                                        0,
                                        Math.min(
                                          100,
                                          100 *
                                            (1 -
                                              (repo.availableBytes ?? 0) /
                                                repo.capacityBytes),
                                        ),
                                      )
                                    : 0
                                }
                                aria-label={ko.backupUsed}
                              />
                            </>
                          )}
                          {repo.error && (
                            <Alert variant="error">
                              <AlertTitle>{failure(repo.error)}</AlertTitle>
                            </Alert>
                          )}
                          <div className="backup-actions">
                            {repo.ready ? (
                              <>
                                <Button
                                  size="sm"
                                  variant="outline"
                                  onClick={() =>
                                    setDialog({ kind: "key", repo })
                                  }
                                >
                                  <KeyRound />
                                  {ko.backupRecoveryKey}
                                </Button>
                                <Button
                                  size="sm"
                                  variant="outline"
                                  disabled={disabled || !repo.connected}
                                  onClick={() =>
                                    run({
                                      action: "refresh",
                                      repositoryId: repo.id,
                                    })
                                  }
                                >
                                  <RefreshCw />
                                  {ko.backupRefresh}
                                </Button>
                                <Button
                                  size="sm"
                                  variant="outline"
                                  disabled={disabled || !repo.connected}
                                  onClick={() =>
                                    run({
                                      action: "verify",
                                      repositoryId: repo.id,
                                    })
                                  }
                                >
                                  <ShieldCheck />
                                  {ko.backupVerify}
                                </Button>
                              </>
                            ) : (
                              <Button
                                variant="outline"
                                disabled={disabled}
                                onClick={() =>
                                  run({
                                    action: "retry-prepare",
                                    repositoryId: repo.id,
                                  })
                                }
                              >
                                {ko.backupRetryPrepare}
                              </Button>
                            )}
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={!!active || busy}
                              onClick={() =>
                                setDialog({ kind: "disconnect", repo })
                              }
                            >
                              {ko.backupDisconnect}
                            </Button>
                          </div>
                        </div>
                      ))}
                    </div>
                  ) : (
                    <EmptyState
                      title={ko.backupNoRepository}
                      description={ko.backupRepoHint}
                    />
                  )}
                </CardPanel>
              </Card>
            </TabsPanel>
            <TabsPanel value="plans">
              <Card>
                <CardHeader className="flex-row items-center justify-between gap-2 flex-wrap">
                  <CardTitle>{ko.backupPlans}</CardTitle>
                  <Button
                    disabled={
                      disabled ||
                      !data.repositories.some((r) => r.ready) ||
                      !data.shares.length
                    }
                    onClick={() => setDialog({ kind: "plan" })}
                  >
                    <Plus />
                    {ko.backupNewPlan}
                  </Button>
                </CardHeader>
                <CardPanel>
                  {data.plans.length ? (
                    <div className="table-scroll">
                      <Table className="backup-table">
                        <TableHeader>
                          <TableRow>
                            <TableHead>{ko.name}</TableHead>
                            <TableHead>{ko.backupSource}</TableHead>
                            <TableHead>{ko.backupRepository}</TableHead>
                            <TableHead>{ko.backupSchedule}</TableHead>
                            <TableHead>{ko.backupNextRun}</TableHead>
                            <TableHead>{ko.backupLastRun}</TableHead>
                            <TableHead>{ko.fileManagerActions}</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {data.plans.map((plan) => {
                            const repo = data.repositories.find(
                              (r) => r.id === plan.repositoryId,
                            );
                            const share = data.shares.find(
                              (s) => s.id === plan.shareId,
                            );
                            return (
                              <TableRow key={plan.id}>
                                <TableCell className="font-medium">
                                  {plan.name}
                                </TableCell>
                                <TableCell>
                                  {share?.name ?? ko.backupSourceUnavailable}
                                </TableCell>
                                <TableCell>
                                  {repo?.name ?? ko.unavailable}
                                </TableCell>
                                <TableCell>{scheduleLabel(plan)}</TableCell>
                                <TableCell>{timeLabel(plan.nextRun)}</TableCell>
                                <TableCell>{timeLabel(plan.lastRun)}</TableCell>
                                <TableCell>
                                  <div className="backup-actions">
                                    <Button
                                      size="sm"
                                      disabled={
                                        disabled || !repo?.connected || !share
                                      }
                                      onClick={() =>
                                        run({
                                          action: "backup",
                                          planId: plan.id,
                                        })
                                      }
                                    >
                                      {ko.backupNow}
                                    </Button>
                                    <Button
                                      variant="outline"
                                      size="sm"
                                      disabled={!!active}
                                      onClick={() =>
                                        setDialog({ kind: "plan", plan })
                                      }
                                    >
                                      {ko.edit}
                                    </Button>
                                    <Button
                                      variant="ghost"
                                      size="icon-sm"
                                      aria-label={`${plan.name} ${ko.delete}`}
                                      disabled={!!active}
                                      onClick={() =>
                                        setDialog({ kind: "delete-plan", plan })
                                      }
                                    >
                                      <Trash2 />
                                    </Button>
                                  </div>
                                </TableCell>
                              </TableRow>
                            );
                          })}
                        </TableBody>
                      </Table>
                    </div>
                  ) : (
                    <EmptyState
                      title={ko.backupNoPlan}
                      description={ko.backupPlanHint}
                    />
                  )}
                </CardPanel>
              </Card>
            </TabsPanel>
            <TabsPanel value="restore">
              <Card>
                <CardHeader>
                  <CardTitle>{ko.backupSnapshots}</CardTitle>
                </CardHeader>
                <CardPanel>
                  {data.repositories.some((r) => r.snapshots.length) ? (
                    <div className="table-scroll">
                      <Table className="backup-table">
                        <TableHeader>
                          <TableRow>
                            <TableHead>{ko.backupSource}</TableHead>
                            <TableHead>{ko.backupRepository}</TableHead>
                            <TableHead>{ko.backupSnapshotTime}</TableHead>
                            <TableHead>{ko.backupDataSize}</TableHead>
                            <TableHead>{ko.fileManagerActions}</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {data.repositories
                            .flatMap((repo) =>
                              repo.snapshots.map((snapshot) => ({
                                repo,
                                snapshot,
                              })),
                            )
                            .sort((a, b) =>
                              b.snapshot.time.localeCompare(a.snapshot.time),
                            )
                            .map(({ repo, snapshot }) => (
                              <TableRow key={`${repo.id}-${snapshot.id}`}>
                                <TableCell>
                                  <strong>{snapshot.shareName}</strong>
                                  <small className="block text-muted-foreground font-mono">
                                    {snapshot.id.slice(0, 12)}
                                  </small>
                                </TableCell>
                                <TableCell>{repo.name}</TableCell>
                                <TableCell>
                                  {timeLabel(snapshot.time)}
                                </TableCell>
                                <TableCell>
                                  {capacity(snapshot.totalBytes)}
                                </TableCell>
                                <TableCell>
                                  <Button
                                    size="sm"
                                    variant="outline"
                                    disabled={
                                      disabled ||
                                      !repo.connected ||
                                      !data.shares.length
                                    }
                                    onClick={() =>
                                      setDialog({
                                        kind: "restore",
                                        repo,
                                        snapshot,
                                      })
                                    }
                                  >
                                    <RotateCcw />
                                    {ko.backupRestore}
                                  </Button>
                                </TableCell>
                              </TableRow>
                            ))}
                        </TableBody>
                      </Table>
                    </div>
                  ) : (
                    <EmptyState
                      title={ko.backupNoSnapshot}
                      description={ko.backupSnapshotHint}
                    />
                  )}
                </CardPanel>
              </Card>
            </TabsPanel>
            <TabsPanel value="history">
              <Jobs jobs={data.jobs} />
            </TabsPanel>
          </Tabs>
          {dialog &&
            (dialog.kind === "prepare" || dialog.kind === "import") && (
              <RepositoryDialog
                kind={dialog.kind}
                data={data}
                close={close}
                submit={submit}
              />
            )}
          {dialog?.kind === "plan" && (
            <PlanDialog
              plan={dialog.plan}
              data={data}
              close={close}
              refresh={refresh}
            />
          )}
          {dialog?.kind === "restore" && (
            <RestoreDialog
              repo={dialog.repo}
              snapshot={dialog.snapshot}
              data={data}
              close={close}
              submit={submit}
            />
          )}
          {dialog?.kind === "key" && (
            <KeyDialog repo={dialog.repo} close={close} />
          )}
          {dialog?.kind === "disconnect" && (
            <DisconnectDialog
              repo={dialog.repo}
              close={close}
              refresh={refresh}
            />
          )}
          {dialog?.kind === "delete-plan" && (
            <FormDialog
              title={ko.backupDeletePlan}
              description={ko.backupDeletePlanHint}
              valid
              close={close}
              label={ko.delete}
              destructive
              submit={async () => {
                await request(`/plans/${dialog.plan.id}`, "DELETE", {});
                await refresh();
              }}
            >
              <strong>{dialog.plan.name}</strong>
            </FormDialog>
          )}
        </div>
      )}
    </>
  );
}
