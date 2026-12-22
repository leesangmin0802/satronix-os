import { useCallback, useEffect, useState } from "react";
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
  X,
} from "lucide-react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import {
  Dialog,
  DialogClose,
  DialogPopup,
  DialogHeader,
  DialogTitle,
  DialogPanel,
  DialogDescription,
  DialogFooter,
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
  manage: (action: PackageAction, pkg?: ManagedPackage) => void;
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
  const response = await fetch(`/api/package-admin${path}`, {
    method,
    cache: "no-store",
    ...(body
      ? {
          headers: {
            "X-Satronix-Request": "1",
            "Content-Type": external
              ? "application/octet-stream"
              : "application/json",
          },
          body: external ? body : JSON.stringify(body),
        }
      : {}),
  });
  if (!response.ok)
    throw new Error(failure((await response.json().catch(() => ({}))).code));
  return (await response.json()) as T;
}

export function PackageActions({
  pkg,
  control,
}: {
  pkg: ManagedPackage;
  control: PackageControl;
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
  const [versions, setVersions] = useState<string[]>(pkg?.versions ?? []);

  useEffect(() => {
    if ((action === "manage" || action === "change") && pkg) {
      request<ManagedPackage>(`/versions?name=${encodeURIComponent(pkg.name)}`)
        .then((data) => {
          setVersions(data.versions ?? []);
          setVersion(data.candidate ?? data.versions?.[0] ?? "");
        })
        .catch((err) => setError(err.message));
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

export function PackageJobs({ jobs }: { jobs: PackageJob[] }) {
  if (!jobs.length) return null;
  return (
    <Card className="mt-4">
      <CardHeader>
        <CardTitle>최근 패키지 작업</CardTitle>
      </CardHeader>
      <CardPanel>
        {jobs.slice(0, 8).map((job) => (
          <div className="package-job" key={job.id}>
            <div>
              <strong>
                {labels[job.action] ?? job.action} {job.name}
              </strong>
              {job.error && <p className="file-hint">{failure(job.error)}</p>}
            </div>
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
          </div>
        ))}
      </CardPanel>
    </Card>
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
  const refresh = useCallback(async () => {
    try {
      const data = await request<{
        installed: ManagedPackage[];
        jobs: PackageJob[];
      }>("");
      setInstalled(data.installed);
      setJobs(data.jobs);
      setReady("ready");
    } catch {
      setReady("unavailable");
    }
  }, []);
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
      if (job.state === "complete" || job.state === "failed") void refresh();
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
  const control: PackageControl = {
    busy: !!active,
    manage: (action, pkg) => setDialog({ action, pkg }),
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
        ...(action === "change" ? { version } : {}),
        ...(action === "remove" || action === "change"
          ? { confirmation: pkg?.name }
          : {}),
      }),
    );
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
  };
}

export function PackageRefresh({ control }: { control: PackageControl }) {
  return (
    <Button
      variant="outline"
      disabled={control.busy}
      onClick={() => control.manage("refresh")}
    >
      <RefreshCw size={15} />
      {labels.refresh}
    </Button>
  );
}
