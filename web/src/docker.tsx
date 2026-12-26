import {
  useCallback,
  useEffect,
  useState,
  type ReactNode,
  type FormEvent,
} from "react";
import { PackageSectionNav } from "./section-nav";
import {
  ArrowLeft,
  Box,
  Download,
  FileCode2,
  Play,
  Square,
  RotateCw,
  Trash2,
  Terminal,
  RefreshCw,
  Plus,
  Layers,
  CircleAlert,
  CheckCircle2,
  HardDrive,
  X,
} from "lucide-react";
import { formatStorageCapacity } from "./capacity";
import { StatusKpiStrip } from "./ui-helpers";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { Card, CardHeader, CardTitle, CardPanel } from "./components/ui/card";
import {
  Dialog,
  DialogTrigger,
  DialogPopup,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogPanel,
  DialogFooter,
  DialogClose,
} from "./components/ui/dialog";
import { Field, FieldLabel } from "./components/ui/field";
import { Input } from "./components/ui/input";
import { Textarea } from "./components/ui/textarea";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "./components/ui/table";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
} from "./components/ui/empty";
import { Tabs, TabsList, TabsTab, TabsPanel } from "./components/ui/tabs";
import { Spinner } from "./components/ui/spinner";
import { Skeleton } from "./components/ui/skeleton";
import { ko } from "./messages";

type Container = {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  ports: string;
  project: string;
};
type Project = {
  id: string;
  name: string;
  composeName: string;
  createdAt: string;
  digest: string;
  observedDigest?: string;
  configurationChanged?: boolean;
};
type Job = {
  id: string;
  action: string;
  targetId: string;
  targetName: string;
  state: string;
  error?: string;
  updatedAt: string;
};
type Image = {
  id: string;
  reference: string;
  tag: string;
  sizeBytes: number;
  createdAt: string;
  inUse: boolean;
};
type Snapshot = {
  available: boolean;
  containers: Container[];
  images?: Image[];
  projects: Project[];
  jobs: Job[];
  bindPaths: string[];
};
type Action = {
  action: string;
  id?: string;
  name?: string;
  yaml?: string;
  confirmation?: string;
};
type Submit = (action: Action) => Promise<void>;
const terminal = (job: Job) =>
  job.state === "complete" || job.state === "failed";
const errorMessages: Record<string, string> = {
  docker_unavailable: ko.dockerUnavailable,
  agent_unavailable: ko.dockerUnavailable,
  docker_busy: ko.dockerBusy,
  container_not_found: ko.dockerContainerMissing,
  project_not_found: ko.dockerProjectMissing,
  container_running: ko.dockerStopFirst,
  confirmation_required: ko.dockerConfirmName,
  compose_invalid: ko.dockerInvalidCompose,
  compose_unsupported: ko.dockerUnsupportedCompose,
  compose_invalid_name: ko.dockerInvalidName,
  compose_invalid_port: ko.dockerInvalidPort,
  compose_unsafe_volume: ko.dockerUnsafeVolume,
  compose_exists: ko.dockerNameExists,
  compose_config_changed: ko.dockerConfigChanged,
  compose_pull_failed: ko.dockerPullFailed,
  compose_operation_failed: ko.dockerOperationFailed,
  docker_logs_unavailable: ko.dockerLogsUnavailable,
  image_not_found: "Docker 이미지를 찾을 수 없습니다.",
  image_in_use: "컨테이너에서 사용 중인 이미지는 삭제할 수 없습니다.",
  image_pull_failed: "Docker 이미지를 내려받지 못했습니다. 이미지 이름과 네트워크를 확인하세요.",
  operation_interrupted: ko.volumeInterrupted,
};
const stateLabels: Record<string, string> = {
  queued: ko.volumeQueued,
  checking: ko.dockerChecking,
  pulling: ko.dockerPulling,
  running: ko.dockerApplying,
  complete: ko.completed,
  failed: ko.volumeFailed,
};
const actionLabels: Record<string, string> = {
  start: ko.dockerStart,
  stop: ko.dockerStop,
  restart: ko.dockerRestart,
  remove: ko.delete,
  "project-up": ko.dockerDeploy,
  "project-down": ko.dockerDown,
  "image-pull": ko.dockerPullImage,
  "image-remove": ko.delete,
};
const containerStates: Record<string, string> = {
  running: ko.active,
  exited: ko.inactive,
  created: ko.dockerCreated,
  paused: ko.dockerPaused,
  restarting: ko.dockerRestarting,
  dead: ko.volumeFailed,
};
const errorText = (code?: string) =>
  errorMessages[code ?? ""] ?? ko.dockerOperationFailed;

export function useDockerStatus(poll = false) {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/docker", {
        cache: "no-store",
        signal: AbortSignal.timeout(8000),
      });
      if (!response.ok) throw new Error();
      const result = (await response.json()) as Snapshot;
      if (
        !Array.isArray(result.containers) ||
        !Array.isArray(result.projects) ||
        !Array.isArray(result.jobs) ||
        !Array.isArray(result.bindPaths)
      )
        throw new Error();
      setSnapshot((previous) => {
        if (!previous) return result;
        // Keep a newer WebSocket response when the status request was in flight.
        const jobs = result.jobs.map((job) => {
          const current = previous.jobs.find((item) => item.id === job.id);
          return current && current.updatedAt > job.updatedAt ? current : job;
        });
        return { ...result, jobs };
      });
      setError("");
    } catch {
      setError(ko.dockerUnavailable);
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    void refresh();
    if (poll) {
      const timer = setInterval(refresh, 3000);
      return () => clearInterval(timer);
    }
  }, [poll, refresh]);
  const activeID = snapshot?.jobs.find((job) => !terminal(job))?.id;
  useEffect(() => {
    if (!activeID) return;
    const socket = new WebSocket(
      `${location.protocol === "https:" ? "wss:" : "ws:"}//${location.host}/api/docker/jobs/${activeID}/events`,
    );
    socket.onmessage = (event) => {
      try {
        const job = JSON.parse(event.data) as Job;
        setSnapshot((previous) =>
          previous
            ? {
                ...previous,
                jobs: previous.jobs.map((value) =>
                  value.id === job.id && value.updatedAt <= job.updatedAt
                    ? job
                    : value,
                ),
              }
            : previous,
        );
        if (terminal(job)) void refresh();
      } catch {
        /* polling continues */
      }
    };
    return () => socket.close();
  }, [activeID, refresh]);
  const submit: Submit = async (action) => {
    const response = await fetch("/api/docker/actions", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Satronix-Request": "1",
      },
      body: JSON.stringify(action),
      signal: AbortSignal.timeout(15000),
    });
    if (!response.ok) {
      const value = await response.json().catch(() => ({}));
      throw new Error(errorText(value.code));
    }
    const job = (await response.json()) as Job;
    setSnapshot((previous) =>
      previous
        ? {
            ...previous,
            jobs: [
              job,
              ...previous.jobs.filter((value) => value.id !== job.id),
            ],
          }
        : previous,
    );
    void refresh();
  };
  return { snapshot, loading, error, refresh, submit, activeID };
}

function ActionDialog({
  title,
  description,
  trigger,
  disabled,
  valid = true,
  submitLabel = ko.save,
  children,
  onSubmit,
  primary = false,
}: {
  title: string;
  description: string;
  trigger: ReactNode;
  disabled: boolean;
  valid?: boolean;
  submitLabel?: string;
  children?: ReactNode;
  onSubmit: () => Promise<void>;
  primary?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function run(event: FormEvent) {
    event.preventDefault();
    if (!valid || busy) return;
    setBusy(true);
    setError("");
    try {
      await onSubmit();
      setOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.dockerOperationFailed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (!busy) {
          setOpen(value);
          setError("");
        }
      }}
    >
      <DialogTrigger
        render={
          <Button
            disabled={disabled}
            variant={primary ? "default" : "outline"}
          />
        }
      >
        {trigger}
      </DialogTrigger>
      <DialogPopup
        className="max-w-2xl"
        closeProps={{ disabled: busy, "aria-label": ko.close }}
      >
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <form onSubmit={run} className="volume-form">
          <DialogPanel className="grid gap-4">
            {children}
            {error && (
              <Alert variant="error">
                <CircleAlert />
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}
          </DialogPanel>
          <DialogFooter>
            <DialogClose render={<Button variant="outline" disabled={busy} />}>
              {ko.close}
            </DialogClose>
            <Button type="submit" disabled={!valid || busy} loading={busy}>
              {submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}
function DeployDialog({
  disabled,
  paths,
  submit,
}: {
  disabled: boolean;
  paths: string[];
  submit: Submit;
}) {
  const [name, setName] = useState("");
  const [yaml, setYAML] = useState("");
  return (
    <ActionDialog
      title={ko.dockerDeploy}
      primary
      description={ko.dockerComposeDescription}
      trigger={
        <>
          <Plus size={16} />
          {ko.dockerDeploy}
        </>
      }
      disabled={disabled}
      valid={
        /^[a-z][a-z0-9_-]{0,31}$/.test(name) &&
        yaml.trim().length > 0 &&
        new TextEncoder().encode(yaml).length <= 65536
      }
      submitLabel={ko.dockerDeploy}
      onSubmit={async () => {
        await submit({ action: "deploy", name, yaml });
        setName("");
        setYAML("");
      }}
    >
      <Field>
        <FieldLabel>{ko.dockerProjectName}</FieldLabel>
        <Input
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder="web-app"
          autoComplete="off"
          maxLength={32}
        />
      </Field>
      <Field>
        <FieldLabel>Compose YAML</FieldLabel>
        <Textarea
          className="font-mono min-h-52"
          value={yaml}
          onChange={(event) => setYAML(event.target.value)}
          placeholder={
            'services:\n  web:\n    image: nginx:alpine\n    ports:\n      - "8081:80"'
          }
          spellCheck={false}
        />
      </Field>
      <Alert variant="info">
        <FileCode2 />
        <AlertDescription>{ko.dockerComposeSupported}</AlertDescription>
      </Alert>
      {!!paths.length && (
        <div className="storage-cell-stack">
          <strong>{ko.dockerBindPaths}</strong>
          {paths.map((path) => (
            <code className="break-all text-xs" key={path}>
              {path}
            </code>
          ))}
        </div>
      )}
    </ActionDialog>
  );
}
function ConfirmAction({
  name,
  title,
  description,
  trigger,
  action,
  disabled,
  submit,
}: {
  name: string;
  title: string;
  description: string;
  trigger: ReactNode;
  action: Action;
  disabled: boolean;
  submit: Submit;
}) {
  const [confirmation, setConfirmation] = useState("");
  return (
    <ActionDialog
      title={title}
      description={description}
      trigger={trigger}
      disabled={disabled}
      valid={confirmation === name}
      submitLabel={title}
      onSubmit={async () => {
        await submit({ ...action, confirmation });
        setConfirmation("");
      }}
    >
      <label className="volume-field">
        {ko.dockerConfirmName}
        <Input
          value={confirmation}
          placeholder={name}
          onChange={(event) => setConfirmation(event.target.value)}
          autoComplete="off"
        />
      </label>
    </ActionDialog>
  );
}
function LogDialog({ container }: { container: Container }) {
  const [open, setOpen] = useState(false);
  const [logs, setLogs] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [truncated, setTruncated] = useState(false);
  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const response = await fetch(
        `/api/docker/containers/${container.id}/logs`,
        { cache: "no-store", signal: AbortSignal.timeout(8000) },
      );
      if (!response.ok) throw new Error();
      const data = await response.json();
      setLogs(data.text);
      setTruncated(data.truncated);
    } catch {
      setError(ko.dockerLogsUnavailable);
    } finally {
      setLoading(false);
    }
  }, [container.id]);
  useEffect(() => {
    if (open) void load();
  }, [open, load]);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>
        <Terminal size={15} />
        {ko.dockerLogs}
      </DialogTrigger>
      <DialogPopup
        className="max-w-3xl"
        closeProps={{ "aria-label": ko.close }}
      >
        <DialogHeader>
          <DialogTitle>
            {ko.dockerLogs} · {container.name}
          </DialogTitle>
          <DialogDescription>{ko.dockerLogDescription}</DialogDescription>
        </DialogHeader>
        <DialogPanel>
          {error ? (
            <Alert variant="error">
              <CircleAlert />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : (
            <pre className="docker-logs">
              {loading ? ko.dockerLoading : logs || ko.dockerNoLogs}
            </pre>
          )}
          {truncated && <p className="empty-copy">{ko.dockerLogTruncated}</p>}
        </DialogPanel>
        <DialogFooter>
          <Button
            variant="outline"
            loading={loading}
            onClick={() => void load()}
          >
            <RefreshCw size={15} />
            {ko.refreshStorage}
          </Button>
          <DialogClose render={<Button />}>{ko.close}</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}
function ContainerList({
  containers,
  disabled,
  submit,
}: {
  containers: Container[];
  disabled: boolean;
  submit: Submit;
}) {
  const [query, setQuery] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const filtered = containers.filter((item) =>
    [item.name, item.image, item.id, item.project]
      .join(" ")
      .toLowerCase()
      .includes(query.toLowerCase()),
  );
  async function run(action: Action) {
    setBusy(true);
    setError("");
    try {
      await submit(action);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.dockerOperationFailed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card className="info-card">
      <CardHeader>
        <CardTitle render={<h2 />}>{ko.dockerContainers}</CardTitle>
      </CardHeader>
      <CardPanel>
        <div className="sharing-toolbar">
          <Input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={ko.dockerSearch}
            aria-label={ko.dockerSearch}
            className="max-w-64"
          />
          <span>
            {filtered.length}
            {ko.itemCount}
          </span>
        </div>
        {error && (
          <Alert variant="error">
            <CircleAlert />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {filtered.length ? (
          <Table variant="card">
            <TableHeader>
              <TableRow>
                {[
                  ko.name,
                  ko.dockerImage,
                  ko.status,
                  ko.dockerPorts,
                  ko.shareManagement,
                ].map((label) => (
                  <TableHead key={label}>{label}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {filtered.map((container) => (
                <TableRow key={container.id}>
                  <TableCell>
                    <div className="storage-cell-stack">
                      <strong>{container.name}</strong>
                      <small>{container.id.slice(0, 12)}</small>
                    </div>
                  </TableCell>
                  <TableCell>{container.image}</TableCell>
                  <TableCell>
                    <div className="storage-cell-stack">
                      <Badge
                        variant={
                          container.state === "running" ? "success" : "outline"
                        }
                      >
                        {containerStates[container.state] ?? container.state}
                      </Badge>
                      <small>{container.status}</small>
                    </div>
                  </TableCell>
                  <TableCell className="max-w-52 whitespace-normal break-all">
                    {container.ports || "—"}
                  </TableCell>
                  <TableCell>
                    <div className="sharing-actions">
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={disabled || busy}
                        onClick={() =>
                          void run({
                            action:
                              container.state === "running" ? "stop" : "start",
                            id: container.id,
                          })
                        }
                      >
                        {container.state === "running" ? (
                          <>
                            <Square size={14} />
                            {ko.dockerStop}
                          </>
                        ) : (
                          <>
                            <Play size={14} />
                            {ko.dockerStart}
                          </>
                        )}
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={
                          disabled || busy || container.state !== "running"
                        }
                        onClick={() =>
                          void run({ action: "restart", id: container.id })
                        }
                      >
                        <RotateCw size={14} />
                        {ko.dockerRestart}
                      </Button>
                      <LogDialog container={container} />
                      <ConfirmAction
                        name={container.name}
                        title={ko.delete}
                        description={ko.dockerRemoveHint}
                        trigger={
                          <>
                            <Trash2 size={14} />
                            {ko.delete}
                          </>
                        }
                        action={{ action: "remove", id: container.id }}
                        disabled={
                          disabled ||
                          busy ||
                          !["exited", "created", "dead"].includes(
                            container.state,
                          )
                        }
                        submit={submit}
                      />
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Box />
              </EmptyMedia>
              <EmptyTitle>
                {query ? ko.noPackageResults : ko.dockerNoContainers}
              </EmptyTitle>
              <EmptyDescription>
                {query ? ko.dockerTrySearch : ko.dockerNoContainerHint}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        )}
      </CardPanel>
    </Card>
  );
}
function Projects({
  snapshot,
  disabled,
  submit,
}: {
  snapshot: Snapshot;
  disabled: boolean;
  submit: Submit;
}) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function deploy(id: string) {
    setBusy(true);
    setError("");
    try {
      await submit({ action: "project-up", id });
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.dockerOperationFailed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card className="info-card">
      <CardHeader>
        <CardTitle render={<h2 />}>{ko.dockerProjects}</CardTitle>
      </CardHeader>
      <CardPanel>
        {error && (
          <Alert variant="error">
            <CircleAlert />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {snapshot.projects.length ? (
          <Table variant="card">
            <TableHeader>
              <TableRow>
                {[
                  ko.name,
                  ko.dockerContainers,
                  ko.status,
                  ko.shareManagement,
                ].map((label) => (
                  <TableHead key={label}>{label}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {snapshot.projects.map((project) => {
                const containers = snapshot.containers.filter(
                  (c) => c.project === project.composeName,
                );
                const active = containers.some((c) => c.state === "running");
                return (
                  <TableRow key={project.id}>
                    <TableCell>
                      <strong>{project.name}</strong>
                    </TableCell>
                    <TableCell>
                      {containers.length}
                      {ko.itemCount}
                    </TableCell>
                    <TableCell>
                      <div className="storage-cell-stack">
                        <Badge
                          variant={
                            project.configurationChanged
                              ? "warning"
                              : active
                                ? "success"
                                : "outline"
                          }
                        >
                          {project.configurationChanged
                            ? ko.dockerConfigChanged
                            : active
                              ? ko.active
                              : ko.inactive}
                        </Badge>
                        {project.configurationChanged && (
                          <small className="break-all">
                            SHA256 {project.digest.slice(0, 12)} →{" "}
                            {project.observedDigest?.slice(0, 12) ?? "—"}
                          </small>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="sharing-actions">
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={
                            disabled || busy || project.configurationChanged
                          }
                          onClick={() => void deploy(project.id)}
                        >
                          <Play size={14} />
                          {ko.dockerDeploy}
                        </Button>
                        <ConfirmAction
                          name={project.name}
                          title={ko.dockerDown}
                          description={ko.dockerDownHint}
                          trigger={ko.dockerDown}
                          action={{ action: "project-down", id: project.id }}
                          disabled={
                            disabled || busy || !!project.configurationChanged
                          }
                          submit={submit}
                        />
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        ) : (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Layers />
              </EmptyMedia>
              <EmptyTitle>{ko.dockerNoProjects}</EmptyTitle>
              <EmptyDescription>{ko.dockerNoContainerHint}</EmptyDescription>
            </EmptyHeader>
          </Empty>
        )}
      </CardPanel>
    </Card>
  );
}
function Jobs({ jobs }: { jobs: Job[] }) {
  if (!jobs.length) return null;
  return (
    <Card className="info-card">
      <CardHeader>
        <CardTitle render={<h2 />}>{ko.dockerJobs}</CardTitle>
      </CardHeader>
      <CardPanel>
        <div className="volume-job-list">
          {jobs.slice(0, 8).map((job) => (
            <div className="volume-job" key={job.id} role="status">
              <div className="volume-job-head">
                <div className="volume-job-icon">
                  {job.state === "complete" ? (
                    <CheckCircle2 size={18} />
                  ) : job.state === "failed" ? (
                    <CircleAlert size={18} />
                  ) : (
                    <Spinner />
                  )}
                </div>
                <div className="volume-job-title">
                  <strong>{job.targetName}</strong>
                  <small>{actionLabels[job.action] ?? job.action}</small>
                </div>
                <Badge
                  variant={
                    job.state === "failed"
                      ? "error"
                      : job.state === "complete"
                        ? "success"
                        : "outline"
                  }
                >
                  {stateLabels[job.state] ?? job.state}
                </Badge>
              </div>
              {job.error && (
                <p className="volume-error">{errorText(job.error)}</p>
              )}
            </div>
          ))}
        </div>
      </CardPanel>
    </Card>
  );
}
function PullImageDialog({
  disabled,
  submit,
}: {
  disabled: boolean;
  submit: Submit;
}) {
  const [open, setOpen] = useState(false);
  const [imageRef, setImageRef] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const valid = /^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,255}$/.test(imageRef.trim());

  async function run(event: FormEvent) {
    event.preventDefault();
    if (!valid || busy) return;
    setBusy(true);
    setError("");
    try {
      await submit({ action: "image-pull", name: imageRef.trim() });
      setOpen(false);
      setImageRef("");
    } catch (err) {
      setError(errorText(err instanceof Error ? err.message : ""));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button variant="outline" disabled={disabled} />}>
        <Download size={15} />
        {ko.dockerPullImage}
      </DialogTrigger>
      <DialogPopup className="max-w-md">
        <DialogHeader>
          <DialogTitle>{ko.dockerPullImage}</DialogTitle>
          <DialogDescription>예: nginx:alpine, redis:7, postgres:17</DialogDescription>
        </DialogHeader>
        <form onSubmit={(e) => void run(e)}>
          <DialogPanel className="grid gap-3">
            <Field>
              <FieldLabel>이미지 이름 및 태그</FieldLabel>
              <Input
                value={imageRef}
                onChange={(e) => setImageRef(e.target.value)}
                placeholder="nginx:alpine"
                disabled={busy}
                required
              />
            </Field>
            {error && (
              <Alert variant="error">
                <CircleAlert size={16} />
                <AlertTitle>{error}</AlertTitle>
              </Alert>
            )}
          </DialogPanel>
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={busy} />}>
              {ko.close}
            </DialogClose>
            <Button type="submit" disabled={!valid || busy} loading={busy}>
              <Download size={15} />
              {ko.dockerPullImage}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}

function ImageList({
  images,
  submit,
  disabled,
}: {
  images: Image[];
  submit: Submit;
  disabled: boolean;
}) {
  return (
    <Card className="info-card">
      <CardHeader className="flex-row items-center justify-between gap-2">
        <CardTitle render={<h2 />}>{ko.dockerImages}</CardTitle>
        <PullImageDialog disabled={disabled} submit={submit} />
      </CardHeader>
      <CardPanel>
        {images.length ? (
          <Table variant="card">
            <TableHeader>
              <TableRow>
                <TableHead>이미지</TableHead>
                <TableHead>ID</TableHead>
                <TableHead>{ko.capacityAuto}</TableHead>
                <TableHead>{ko.status}</TableHead>
                <TableHead className="text-right">{ko.shareManagement}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {images.map((img) => {
                const targetName = img.reference || img.id;
                const shortId = img.id.replace(/^sha256:/, "").slice(0, 12);
                return (
                  <TableRow key={img.id + ":" + img.reference}>
                    <TableCell>
                      <span className="storage-device">
                        <HardDrive size={16} aria-hidden="true" />
                        <strong>{targetName}</strong>
                      </span>
                    </TableCell>
                    <TableCell><code>{shortId}</code></TableCell>
                    <TableCell>{formatStorageCapacity(img.sizeBytes)}</TableCell>
                    <TableCell>
                      <Badge variant={img.inUse ? "success" : "outline"}>
                        {img.inUse ? "사용 중" : "미사용"}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      <div className="sharing-actions justify-end">
                        <ConfirmAction
                          name={targetName}
                          title="Docker 이미지 삭제"
                          description="로컬에 저장된 이미지를 삭제합니다."
                          trigger={ko.delete}
                          action={{ action: "image-remove", id: img.id }}
                          disabled={disabled || img.inUse}
                          submit={submit}
                        />
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        ) : (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <HardDrive />
              </EmptyMedia>
              <EmptyTitle>{ko.dockerNoImages}</EmptyTitle>
            </EmptyHeader>
          </Empty>
        )}
      </CardPanel>
    </Card>
  );
}

function DockerWorkspace({
  snapshot,
  loading,
  error,
  submit,
  disabled,
}: {
  snapshot: Snapshot | null;
  loading: boolean;
  error: string;
  submit: Submit;
  disabled: boolean;
}) {
  const images = snapshot?.images ?? [];
  return (
    <>
      {error || (snapshot && !snapshot.available) ? (
        <Alert variant="warning" className="mb-4">
          <CircleAlert />
          <AlertTitle>{ko.dockerUnavailable}</AlertTitle>
          <AlertDescription>{ko.dockerServiceHint}</AlertDescription>
        </Alert>
      ) : null}
      {loading && !snapshot ? (
        <Skeleton className="h-60" />
      ) : (
        snapshot && (
          <>
            <StatusKpiStrip
              items={[
                { label: ko.dockerContainers, value: snapshot.containers.length },
                {
                  label: ko.dockerRunning,
                  value: snapshot.containers.filter((c) => c.state === "running").length,
                },
                { label: ko.dockerImages, value: images.length },
                { label: ko.dockerProjects, value: snapshot.projects.length },
              ]}
            />
            <Tabs defaultValue="containers" className="system-tabs">
              <div className="tabs-scroll">
                <TabsList variant="underline">
                  <TabsTab value="containers">{ko.dockerContainers}</TabsTab>
                  <TabsTab value="projects">{ko.dockerProjects}</TabsTab>
                  <TabsTab value="images">{ko.dockerImages}</TabsTab>
                </TabsList>
              </div>
              <TabsPanel value="containers">
                <ContainerList
                  containers={snapshot.containers}
                  submit={submit}
                  disabled={disabled}
                />
              </TabsPanel>
              <TabsPanel value="projects">
                <Projects
                  snapshot={snapshot}
                  submit={submit}
                  disabled={disabled}
                />
              </TabsPanel>
              <TabsPanel value="images">
                <ImageList
                  images={images}
                  submit={submit}
                  disabled={disabled}
                />
              </TabsPanel>
            </Tabs>
            <Jobs jobs={snapshot.jobs} />
          </>
        )
      )}
    </>
  );
}

function ContainersDialogBody() {
  const { snapshot, loading, error, refresh, submit, activeID } =
    useDockerStatus(true);
  const disabled = !!activeID || !snapshot?.available || !!error;
  return (
    <>
      <DialogHeader className="flex-row flex-wrap items-center justify-between gap-3 border-b border-border pb-4">
        <div className="grid gap-1">
          <DialogTitle>{ko.containersTitle}</DialogTitle>
          <DialogDescription>{ko.containersDescription}</DialogDescription>
        </div>
        <div className="containers-dialog-actions">
          <Button
            variant="outline"
            onClick={() => void refresh()}
            loading={loading}
          >
            <RefreshCw size={15} />
            {ko.refreshStorage}
          </Button>
          <DeployDialog
            disabled={disabled}
            paths={snapshot?.bindPaths ?? []}
            submit={submit}
          />
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={19} />
          </DialogClose>
        </div>
      </DialogHeader>
      <DialogPanel className="containers-dialog-panel">
        <DockerWorkspace
          snapshot={snapshot}
          loading={loading}
          error={error}
          submit={submit}
          disabled={disabled}
        />
      </DialogPanel>
    </>
  );
}

export function ContainersDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="containers-dialog-popup" showCloseButton={false}>
        {open ? <ContainersDialogBody /> : null}
      </DialogPopup>
    </Dialog>
  );
}

export function DockerPage({
  embedded = false,
  onBackToPackages,
}: {
  embedded?: boolean;
  onBackToPackages?: () => void;
}) {
  const { snapshot, loading, error, refresh, submit, activeID } =
    useDockerStatus(true);
  const disabled = !!activeID || !snapshot?.available || !!error;
  const actions = (
    <div className="toolbar-actions">
      {onBackToPackages && (
        <Button variant="outline" onClick={onBackToPackages}>
          <ArrowLeft size={16} />
          {ko.backToPackages}
        </Button>
      )}
      <Button
        variant="outline"
        onClick={() => void refresh()}
        loading={loading}
      >
        <RefreshCw size={16} />
        {ko.refreshStorage}
      </Button>
      <DeployDialog
        disabled={disabled}
        paths={snapshot?.bindPaths ?? []}
        submit={submit}
      />
    </div>
  );
  return (
    <>
      {embedded ? (
        <div className="sharing-toolbar">
          <span>{ko.containersDescription}</span>
          {actions}
        </div>
      ) : (
        <>
          <div className="page-heading">
            <div>
              <h1>{ko.containersTitle}</h1>
              <p>{ko.containersDescription}</p>
            </div>
            {actions}
          </div>
          <PackageSectionNav active="containers" />
        </>
      )}
      <DockerWorkspace
        snapshot={snapshot}
        loading={loading}
        error={error}
        submit={submit}
        disabled={disabled}
      />
    </>
  );
}
