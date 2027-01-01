import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import {
  Download,
  Package,
  RefreshCw,
  Trash2,
  RotateCcw,
  Settings2,
  Upload,
  Search,
  CheckCircle2,
  History,
  X,
} from "lucide-react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import {
  Dialog,
  DialogClose,
  DialogPopup,
  DialogHeader,
  DialogTitle,
  DialogPanel,
  DialogDescription,
  DialogFooter,
  DialogTrigger,
} from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Field, FieldLabel } from "./components/ui/field";
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectPopup,
  SelectItem,
} from "./components/ui/select";
import { Spinner } from "./components/ui/spinner";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";

export type ManagedPackage = {
  application?: string;
  name: string;
  version: string;
  candidate?: string;
  versions?: string[];
  description?: string;
};
export type PackageJob = {
  id: string;
  action: string;
  name: string;
  version?: string;
  state: string;
  error?: string;
  updatedAt: string;
};
export type PackageAction =
  | "install"
  | "remove"
  | "update"
  | "reinstall"
  | "change"
  | "refresh"
  | "manage";
export type PackageControl = {
  busy: boolean;
  refreshing?: boolean;
  manage: (action: PackageAction, pkg?: ManagedPackage) => void;
  refreshNow?: () => Promise<void>;
  installQueue?: (names: string[]) => Promise<void>;
  external: (file: File) => Promise<void>;
};
const labels: Record<string, string> = {
  install: "설치",
  remove: "제거",
  update: "업데이트",
  reinstall: "재설치",
  change: "버전 변경",
  refresh: "업데이트 확인",
  external: "외부 패키지 설치",
  manage: ko.packageManageTitle,
};
const failures: Record<string, string> = {
  package_protected: "시스템 필수 패키지는 여기서 변경할 수 없습니다.",
  package_busy: "다른 패키지 작업이 진행 중입니다.",
  package_exists: "이미 설치된 패키지입니다.",
  package_version_unavailable: "선택한 버전을 저장소에서 찾을 수 없습니다.",
  package_up_to_date: ko.packageUpToDate,
  package_operation_failed:
    "패키지 작업에 실패했습니다. 의존성과 저장소 상태를 확인하세요.",
  package_interrupted: "패키지 작업이 중단되었습니다.",
  package_invalid_deb: "올바른 Debian 패키지 파일을 선택하세요.",
  package_not_found: "패키지를 찾을 수 없습니다.",
};
const failure = (code?: string) =>
  failures[code ?? ""] ?? "패키지 관리 서비스에 연결할 수 없습니다.";

export function isPackageLatest(pkg?: ManagedPackage): boolean {
  if (!pkg) return false;
  return !pkg.candidate || pkg.candidate === pkg.version;
}

async function request<T>(
  path: string,
  method = "GET",
  body?: object | File,
): Promise<T> {
  const external = typeof File !== "undefined" && body instanceof File;
  const mutating = method !== "GET" && method !== "HEAD";
  const headers: Record<string, string> = {};
  if (mutating) headers["X-Satronix-Request"] = "1";
  if (body) {
    headers["Content-Type"] = external ? "application/octet-stream" : "application/json";
  }
  const response = await fetch(`/api/package-admin${path}`, {
    method,
    cache: "no-store",
    ...(Object.keys(headers).length ? { headers } : {}),
    ...(body ? { body: external ? body : JSON.stringify(body) } : {}),
  });
  if (!response.ok)
    throw new Error(failure((await response.json().catch(() => ({}))).code));
  return (await response.json()) as T;
}

export function PackageActions({
  pkg,
  control,
  extra,
}: {
  pkg: ManagedPackage;
  control: PackageControl;
  extra?: ReactNode;
}) {
  return (
    <div className="package-management-actions">
      <Button
        size="sm"
        variant="outline"
        disabled={control.busy}
        onClick={() => control.manage("manage", pkg)}
      >
        <Settings2 size={14} />
        {ko.packageManage}
      </Button>
      {extra}
    </div>
  );
}

export function RepositorySearch({ control }: { control: PackageControl }) {
  const [q, setQ] = useState("");
  const [results, setResults] = useState<ManagedPackage[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    if (q.trim().length < 2) {
      setResults([]);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    const timer = setTimeout(() => {
      request<ManagedPackage[]>(`/search?q=${encodeURIComponent(q)}`)
        .then((items) => {
          if (!cancelled) {
            setResults(items);
            setError("");
          }
        })
        .catch((err) => {
          if (!cancelled) setError(err.message);
        })
        .finally(() => {
          if (!cancelled) setLoading(false);
        });
    }, 300);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [q]);
  return (
    <div className="grid gap-2">
      <div className="package-search">
        <Search size={17} />
        <Input
          unstyled
          type="search"
          placeholder="Debian 저장소 패키지 검색"
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
      </div>
      {loading && <Spinner />}
      {error && (
        <Alert variant="warning">
          <AlertTitle>{error}</AlertTitle>
        </Alert>
      )}
      {results.map((pkg) => (
        <div key={pkg.name} className="catalog-item">
          <Package size={20} />
          <div className="catalog-description">
            <strong>{pkg.name}</strong>
            <p>{pkg.description}</p>
          </div>
          {pkg.version ? (
            <Badge variant="success">{ko.installed}</Badge>
          ) : (
            <Button
              variant="outline"
              disabled={control.busy}
              onClick={() => control.manage("install", pkg)}
            >
              {ko.install}
            </Button>
          )}
        </div>
      ))}
    </div>
  );
}

export function ExternalInstall({ control }: { control: PackageControl }) {
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <div className="grid gap-3">
      <Field>
        <FieldLabel>Debian 패키지 파일 (.deb)</FieldLabel>
        <Input
          type="file"
          accept=".deb,application/vnd.debian.binary-package"
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
      </Field>
      <Alert variant="warning">
        <AlertTitle>신뢰하는 패키지 파일만 설치하세요.</AlertTitle>
        <AlertDescription>
          패키지 설치 스크립트는 서버에서 관리자 권한으로 실행됩니다.
        </AlertDescription>
      </Alert>
      {error && (
        <Alert variant="warning">
          <AlertTitle>{error}</AlertTitle>
        </Alert>
      )}
      <Button
        disabled={
          !file || !file.name.toLowerCase().endsWith(".deb") || control.busy
        }
        loading={busy}
        onClick={async () => {
          if (!file) return;
          setBusy(true);
          setError("");
          try {
            await control.external(file);
            setFile(null);
          } catch (err) {
            setError(err instanceof Error ? err.message : failure());
          } finally {
            setBusy(false);
          }
        }}
      >
        <Upload />
        {labels.external}
      </Button>
    </div>
  );
}

export function PackageControlDialog({
  action,
  pkg,
  close,
  submit,
}: {
  action: PackageAction;
  pkg?: ManagedPackage;
  close: () => void;
  submit: (
    action: PackageAction,
    pkg?: ManagedPackage,
    version?: string,
  ) => Promise<void>;
}) {
  const [tab, setTab] = useState<"update" | "change" | "reinstall" | "remove">(
    action === "change" || action === "reinstall" || action === "remove"
      ? action
      : "update",
  );
  const [confirmation, setConfirmation] = useState("");
  const [version, setVersion] = useState(
    pkg?.candidate ?? pkg?.versions?.[0] ?? "",
  );
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [loadingVersions, setLoadingVersions] = useState(false);
  const [versions, setVersions] = useState<string[]>(pkg?.versions ?? []);

  useEffect(() => {
    if ((action === "manage" || action === "change" || action === "install") && pkg) {
      setLoadingVersions(true);
      request<ManagedPackage>(`/versions?name=${encodeURIComponent(pkg.name)}`)
        .then((data) => {
          setVersions(data.versions ?? []);
          setVersion(data.candidate ?? data.versions?.[0] ?? "");
        })
        .catch((err) => setError(err.message))
        .finally(() => setLoadingVersions(false));
    }
  }, [action, pkg?.name]);

  const effectiveAction: PackageAction =
    action === "manage" ? tab : action;
  const latest = isPackageLatest(pkg);
  const disableSubmit =
    (effectiveAction === "update" && latest) ||
    ((effectiveAction === "remove" || effectiveAction === "change") &&
      confirmation !== pkg?.name) ||
    (effectiveAction === "change" && !version);

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <DialogPopup className={action === "manage" ? "max-w-lg" : undefined} showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>
              {action === "manage"
                ? `${ko.packageManageTitle} · ${pkg?.name ?? ""}`
                : labels[action]}
            </DialogTitle>
            <DialogDescription>
              {pkg?.name ?? "Debian 저장소의 패키지 정보를 갱신합니다."}
            </DialogDescription>
          </div>
          <DialogClose
            render={<Button variant="ghost" size="icon" disabled={busy} aria-label={ko.close} />}
          >
            <X size={18} />
          </DialogClose>
        </DialogHeader>

        <DialogPanel className="grid gap-3">
          {action === "manage" && pkg && (
            <>
              <div className="package-version-summary">
                <div>
                  <span>{ko.packageCurrentVersion}</span>
                  <strong>{pkg.version}</strong>
                </div>
                <div>
                  <span>{ko.packageCandidateVersion}</span>
                  <div className="package-candidate-line">
                    <strong>{pkg.candidate || pkg.version}</strong>
                    <Badge variant={latest ? "success" : "info"}>
                      {latest ? ko.packageLatestBadge : ko.packageNewVersionBadge}
                    </Badge>
                  </div>
                </div>
              </div>

              <Tabs
                value={tab}
                onValueChange={(value) => {
                  setTab(value as typeof tab);
                  setConfirmation("");
                  setError("");
                }}
                className="package-manage-tabs"
              >
                <TabsList variant="underline">
                  <TabsTab value="update">
                    <Download size={14} />
                    {labels.update}
                  </TabsTab>
                  <TabsTab value="change">
                    <Settings2 size={14} />
                    {labels.change}
                  </TabsTab>
                  <TabsTab value="reinstall">
                    <RotateCcw size={14} />
                    {labels.reinstall}
                  </TabsTab>
                  <TabsTab value="remove">
                    <Trash2 size={14} />
                    {labels.remove}
                  </TabsTab>
                </TabsList>

                <TabsPanel value="update" className="package-manage-panel">
                  {latest ? (
                    <Alert variant="success">
                      <CheckCircle2 size={16} />
                      <AlertTitle>{ko.packageAlreadyLatest}</AlertTitle>
                      <AlertDescription>
                        {pkg.name} ({pkg.version})은(는) 저장소의 최신 버전입니다.
                      </AlertDescription>
                    </Alert>
                  ) : (
                    <p className="empty-copy">
                      {pkg.version} → {pkg.candidate} 버전으로 업데이트합니다.
                    </p>
                  )}
                </TabsPanel>

                <TabsPanel value="change" className="package-manage-panel">
                  <div className="grid gap-3">
                    <Field>
                      <FieldLabel>설치할 버전</FieldLabel>
                      <Select
                        value={version}
                        onValueChange={(value) => setVersion(value ?? "")}
                      >
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectPopup>
                          {versions.map((value) => (
                            <SelectItem key={value} value={value}>
                              {value}
                            </SelectItem>
                          ))}
                        </SelectPopup>
                      </Select>
                    </Field>
                    <Field>
                      <FieldLabel>패키지 이름을 입력하여 확인하세요.</FieldLabel>
                      <Input
                        placeholder={pkg.name}
                        value={confirmation}
                        onChange={(e) => setConfirmation(e.target.value)}
                      />
                    </Field>
                  </div>
                </TabsPanel>

                <TabsPanel value="reinstall" className="package-manage-panel">
                  <p className="empty-copy">
                    {pkg.name} ({pkg.version}) 패키지를 현재 버전으로 다시 설치합니다.
                  </p>
                </TabsPanel>

                <TabsPanel value="remove" className="package-manage-panel">
                  <div className="grid gap-3">
                    <Alert variant="warning">
                      <AlertTitle>패키지를 제거합니다.</AlertTitle>
                      <AlertDescription>
                        다른 패키지가 의존하는 경우 제거를 중단합니다.
                      </AlertDescription>
                    </Alert>
                    <Field>
                      <FieldLabel>패키지 이름을 입력하여 확인하세요.</FieldLabel>
                      <Input
                        placeholder={pkg.name}
                        value={confirmation}
                        onChange={(e) => setConfirmation(e.target.value)}
                      />
                    </Field>
                  </div>
                </TabsPanel>
              </Tabs>
            </>
          )}

          {action === "install" && pkg && (
            <div className="grid gap-3">
              {pkg.description && <p className="empty-copy">{pkg.description}</p>}
              {loadingVersions ? (
                <div className="flex items-center gap-2 text-sm text-muted-foreground">
                  <Spinner className="size-4" />
                  <span>설치 가능한 버전을 조회하는 중...</span>
                </div>
              ) : versions.length > 0 ? (
                <Field>
                  <FieldLabel>설치할 버전</FieldLabel>
                  <Select
                    value={version}
                    onValueChange={(value) => setVersion(value ?? "")}
                  >
                    <SelectTrigger className="w-full min-w-0">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectPopup>
                      {versions.map((value) => (
                        <SelectItem key={value} value={value}>
                          {value}
                        </SelectItem>
                      ))}
                    </SelectPopup>
                  </Select>
                </Field>
              ) : (
                <p className="empty-copy">저장소 기본 버전으로 설치합니다.</p>
              )}
            </div>
          )}

          {action !== "manage" && action === "update" && (
            latest ? (
              <Alert variant="success">
                <CheckCircle2 size={16} />
                <AlertTitle>{ko.packageAlreadyLatest}</AlertTitle>
              </Alert>
            ) : (
              <p>
                {pkg?.version} → {pkg?.candidate || "저장소 최신 버전"}
              </p>
            )
          )}

          {error && (
            <Alert variant="warning">
              <AlertTitle>{error}</AlertTitle>
            </Alert>
          )}
        </DialogPanel>

        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={close}>
            {ko.close}
          </Button>
          <Button
            variant={effectiveAction === "remove" ? "destructive" : "default"}
            loading={busy}
            disabled={disableSubmit}
            onClick={async () => {
              setBusy(true);
              setError("");
              try {
                await submit(effectiveAction, pkg, version);
                close();
              } catch (err) {
                setError(err instanceof Error ? err.message : failure());
              } finally {
                setBusy(false);
              }
            }}
          >
            {labels[effectiveAction]}
          </Button>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

export function PackageJobs({
  jobs,
  onDeleteJob,
  deletingId,
}: {
  jobs: PackageJob[];
  onDeleteJob?: (id: string) => Promise<void>;
  deletingId?: string | null;
}) {
  if (!jobs.length) {
    return <p className="empty-copy">{ko.noRecentPackageJobs}</p>;
  }
  return (
    <div className="grid gap-1">
      {jobs.slice(0, 12).map((job) => {
        const isTerminal = job.state === "complete" || job.state === "failed";
        return (
          <div className="package-job" key={job.id}>
            <div>
              <strong>
                {labels[job.action] ?? job.action} {job.name}
              </strong>
              {job.error && <p className="file-hint">{failure(job.error)}</p>}
            </div>
            <div className="package-job-actions">
              <Badge
                variant={
                  job.state === "complete"
                    ? "success"
                    : job.state === "failed"
                      ? "warning"
                      : "outline"
                }
              >
                {job.state === "complete"
                  ? "완료"
                  : job.state === "failed"
                    ? "실패"
                    : job.state === "queued"
                      ? "대기 중"
                      : "적용 중"}
              </Badge>
              {isTerminal && onDeleteJob && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  disabled={deletingId === job.id}
                  aria-label={`${labels[job.action] ?? job.action} ${job.name} ${ko.deleteJobRecord}`}
                  onClick={() => void onDeleteJob(job.id)}
                >
                  <Trash2 size={14} aria-hidden="true" />
                </Button>
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function PackageJobsDialog({
  jobs,
  onDeleteJob,
  onClearJobs,
}: {
  jobs: PackageJob[];
  onDeleteJob?: (id: string) => Promise<void>;
  onClearJobs?: () => Promise<void>;
}) {
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [clearing, setClearing] = useState(false);
  const [error, setError] = useState("");
  const activeCount = jobs.filter((job) => job.state !== "complete" && job.state !== "failed").length;
  const clearableCount = jobs.filter((job) => job.state === "complete" || job.state === "failed").length;

  async function handleDelete(id: string) {
    if (!onDeleteJob) return;
    setDeletingId(id);
    setError("");
    try {
      await onDeleteJob(id);
    } catch (err) {
      setError(err instanceof Error ? err.message : failure());
    } finally {
      setDeletingId(null);
    }
  }

  async function handleClear() {
    if (!onClearJobs) return;
    setClearing(true);
    setError("");
    try {
      await onClearJobs();
    } catch (err) {
      setError(err instanceof Error ? err.message : failure());
    } finally {
      setClearing(false);
    }
  }

  return (
    <Dialog onOpenChange={(open) => { if (!open) setError(""); }}>
      <DialogTrigger render={<Button type="button" variant="outline" />}>
        {activeCount > 0 ? <Spinner className="size-4" /> : <History size={15} aria-hidden="true" />}
        <span>{ko.recentPackageJobs}</span>
        {jobs.length > 0 && <Badge variant={activeCount > 0 ? "info" : "outline"}>{activeCount > 0 ? activeCount : jobs.length}</Badge>}
      </DialogTrigger>
      <DialogPopup className="max-w-xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>{ko.recentPackageJobs}</DialogTitle>
            <DialogDescription>패키지 설치, 업데이트, 버전 변경, 제거 작업 기록입니다.</DialogDescription>
          </div>
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={19} />
          </DialogClose>
        </DialogHeader>
        <DialogPanel className="grid gap-3">
          {error && (
            <Alert variant="warning">
              <AlertTitle>{error}</AlertTitle>
            </Alert>
          )}
          <PackageJobs jobs={jobs} onDeleteJob={onDeleteJob ? handleDelete : undefined} deletingId={deletingId} />
        </DialogPanel>
        <DialogFooter className={clearableCount > 0 && onClearJobs ? "items-center justify-between" : undefined}>
          {clearableCount > 0 && onClearJobs && (
            <Button
              type="button"
              variant="outline"
              loading={clearing}
              disabled={clearing || deletingId !== null}
              onClick={() => void handleClear()}
            >
              <Trash2 size={14} aria-hidden="true" />
              {ko.clearCompletedJobs}
            </Button>
          )}
          <DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

export function AvailableUpdatesDialog({
  open,
  onOpenChange,
  packages,
  control,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  packages: ManagedPackage[];
  control?: PackageControl;
}) {
  const updatable = packages.filter((pkg) => !isPackageLatest(pkg));
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="max-w-xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>업데이트 가능한 패키지 ({updatable.length})</DialogTitle>
            <DialogDescription>새로운 버전이 확인된 패키지입니다. 원하는 항목을 바로 업데이트할 수 있습니다.</DialogDescription>
          </div>
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={19} />
          </DialogClose>
        </DialogHeader>
        <DialogPanel>
          {updatable.length ? (
            <div className="grid gap-1">
              {updatable.map((pkg) => (
                <div className="package-job" key={pkg.name}>
                  <div>
                    <strong>{pkg.name}</strong>
                    <p className="file-hint">{pkg.version} → {pkg.candidate}</p>
                  </div>
                  <div className="package-job-actions">
                    <Button
                      size="sm"
                      disabled={!control || control.busy}
                      onClick={() => {
                        onOpenChange(false);
                        control?.manage("update", pkg);
                      }}
                    >
                      <Download size={14} aria-hidden="true" />
                      {labels.update}
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <p className="empty-copy">모든 패키지가 최신 버전입니다.</p>
          )}
        </DialogPanel>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

export function usePackageControl() {
  const [installed, setInstalled] = useState<ManagedPackage[]>([]);
  const [jobs, setJobs] = useState<PackageJob[]>([]);
  const [ready, setReady] = useState<"pending" | "ready" | "unavailable">(
    "pending",
  );
  const [dialog, setDialog] = useState<{
    action: PackageAction;
    pkg?: ManagedPackage;
  } | null>(null);
  const [updatesOpen, setUpdatesOpen] = useState(false);
  const [refreshFeedback, setRefreshFeedback] = useState<{
    variant: "success" | "warning";
    message: string;
  } | null>(null);
  const pendingRefreshJobId = useRef<string | null>(null);
  const queuedInstallNames = useRef<string[]>([]);

  const finalizeRefreshCheck = useCallback((snapshotInstalled: ManagedPackage[], snapshotJobs: PackageJob[]) => {
    const trackedId = pendingRefreshJobId.current;
    if (!trackedId) return;
    const tracked = snapshotJobs.find((item) => item.id === trackedId);
    if (!tracked || (tracked.state !== "complete" && tracked.state !== "failed")) return;
    pendingRefreshJobId.current = null;
    if (tracked.state === "failed") {
      setRefreshFeedback({ variant: "warning", message: failure(tracked.error) });
      return;
    }
    const updatable = snapshotInstalled.filter((item) => !isPackageLatest(item));
    if (updatable.length > 0) {
      setRefreshFeedback(null);
      setUpdatesOpen(true);
    } else {
      setRefreshFeedback({ variant: "success", message: "모든 패키지가 최신 버전입니다." });
    }
  }, []);

  const refresh = useCallback(async () => {
    try {
      const data = await request<{
        installed: ManagedPackage[];
        jobs: PackageJob[];
      }>("");
      setInstalled(data.installed);
      setJobs(data.jobs);
      setReady("ready");
      finalizeRefreshCheck(data.installed, data.jobs);
    } catch {
      setReady("unavailable");
    }
  }, [finalizeRefreshCheck]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const active = jobs.find(
    (job) => job.state !== "complete" && job.state !== "failed",
  );
  useEffect(() => {
    if (!active) return;
    const protocol = location.protocol === "https:" ? "wss:" : "ws:";
    const socket = new WebSocket(
      `${protocol}//${location.host}/api/package-admin/jobs/${active.id}/events`,
    );
    socket.onmessage = (event) => {
      const job = JSON.parse(event.data) as PackageJob;
      setJobs((old) => old.map((item) => (item.id === job.id ? job : item)));
      if (job.state === "complete" || job.state === "failed") {
        void refresh();
        if (job.state === "complete" && queuedInstallNames.current.length > 0) {
          const [nextName, ...rest] = queuedInstallNames.current;
          queuedInstallNames.current = rest;
          void request<PackageJob>("/actions", "POST", { action: "install", name: nextName })
            .then((nextJob) => add(nextJob))
            .catch(() => {
              queuedInstallNames.current = [];
            });
        } else if (job.state === "failed") {
          queuedInstallNames.current = [];
        }
      }
    };
    const timer = setInterval(() => void refresh(), 3000);
    return () => {
      socket.close();
      clearInterval(timer);
    };
  }, [active?.id, refresh]);
  function add(job: PackageJob) {
    setJobs((old) => [job, ...old.filter((item) => item.id !== job.id)]);
  }
  async function refreshNow() {
    setRefreshFeedback(null);
    try {
      const job = await request<PackageJob>("/actions", "POST", {
        action: "refresh",
        name: "",
      });
      pendingRefreshJobId.current = job.id;
      add(job);
    } catch (err) {
      setRefreshFeedback({
        variant: "warning",
        message: err instanceof Error ? err.message : failure(),
      });
    }
  }
  async function installQueue(names: string[]) {
    const needed = names.filter(
      (n) => n && !installed.some((pkg) => pkg.name === n),
    );
    if (needed.length === 0) return;
    const [first, ...rest] = needed;
    queuedInstallNames.current = rest;
    const job = await request<PackageJob>("/actions", "POST", {
      action: "install",
      name: first,
    });
    add(job);
  }
  const control: PackageControl = {
    busy: !!active,
    refreshing: active?.action === "refresh",
    manage: (action, pkg) => setDialog({ action, pkg }),
    refreshNow,
    installQueue,
    external: async (file) => {
      add(await request<PackageJob>("/external", "PUT", file));
    },
  };
  async function submit(
    action: PackageAction,
    pkg?: ManagedPackage,
    version?: string,
  ) {
    add(
      await request<PackageJob>("/actions", "POST", {
        action,
        name: pkg?.name ?? "",
        ...((action === "change" || action === "install") && version ? { version } : {}),
        ...(action === "remove" || action === "change"
          ? { confirmation: pkg?.name }
          : {}),
      }),
    );
  }
  async function removeJob(id: string) {
    const remaining = await request<PackageJob[]>(`/jobs/${encodeURIComponent(id)}`, "DELETE");
    setJobs(remaining);
  }
  async function clearJobs() {
    const remaining = await request<PackageJob[]>("/jobs", "DELETE");
    setJobs(remaining);
  }
  return {
    installed,
    jobs,
    ready,
    refresh,
    control,
    dialog,
    setDialog,
    submit,
    removeJob,
    clearJobs,
    updatesOpen,
    setUpdatesOpen,
    refreshFeedback,
    setRefreshFeedback,
  };
}

export function PackageRefresh({ control }: { control: PackageControl }) {
  return (
    <Button
      variant="outline"
      loading={Boolean(control.refreshing)}
      disabled={control.busy}
      onClick={() => {
        if (control.refreshNow) void control.refreshNow();
        else control.manage("refresh");
      }}
    >
      <RefreshCw size={15} />
      {labels.refresh}
    </Button>
  );
}
