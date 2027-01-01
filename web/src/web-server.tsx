import { useCallback, useEffect, useState } from "react";
import {
  AlertTriangle,
  Check,
  Code,
  ExternalLink,
  FileCode2,
  FolderOpen,
  Globe,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Save,
  Server,
  Square,
  Trash2,
  X,
} from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import {
  Dialog,
  DialogClose,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogPanel,
  DialogPopup,
  DialogTitle,
} from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "./components/ui/select";
import { Switch } from "./components/ui/switch";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";
import type { ManagedPackage, PackageControl, PackageJob } from "./package-controls";
import { useToast } from "./toast";
import { CopyButton, PageSkeleton, StatusKpiStrip } from "./ui-helpers";

export type WebEngineId = "nginx" | "apache2" | "caddy" | "lighttpd";

export type WebEngineStatus = {
  id: WebEngineId;
  label: string;
  packageName: string;
  unit: string;
  installed: boolean;
  active: boolean;
  version?: string;
};

export type WebPHPStatus = {
  installed: boolean;
  active: boolean;
  version?: string;
  unit?: string;
  socketPath?: string;
};

export type WebShareRoot = {
  id: string;
  name: string;
  volumeName: string;
  path: string;
};

export type WebSite = {
  id: string;
  name: string;
  enabled: boolean;
  port: number;
  serverName: string;
  mode: "static" | "proxy";
  documentRoot: string;
  indexFiles: string;
  phpEnabled: boolean;
  autoIndex: boolean;
  corsEnabled: boolean;
  proxyTarget?: string;
};

export type WebServerConfig = {
  enabled: boolean;
  engine: WebEngineId;
  maxUploadMB: number;
  compression: boolean;
  securityHeaders: boolean;
  accessLog: boolean;
  sites: WebSite[];
};

export type WebServerSnapshot = {
  available: boolean;
  anyEngine: boolean;
  serviceUp: boolean;
  config: WebServerConfig;
  engines: WebEngineStatus[];
  php: WebPHPStatus;
  shareRoots: WebShareRoot[];
  hostIps: string[];
  updatedAt?: string;
  lastError?: string;
  revision: number;
};

export const WEB_ENGINE_CATALOG: {
  id: WebEngineId;
  label: string;
  packageName: string;
  recommended?: boolean;
  summary: string;
}[] = [
  {
    id: "nginx",
    label: "Nginx",
    packageName: "nginx",
    recommended: true,
    summary: "고성능 이벤트 기반 경량 웹 서버 · 정적 파일, PHP-FPM, 리버스 프록시에 모두 적합합니다.",
  },
  {
    id: "apache2",
    label: "Apache HTTP Server",
    packageName: "apache2",
    summary: ".htaccess 규칙 호환성과 풍부한 모듈 생태계를 갖춘 전통 표준 웹 서버입니다.",
  },
  {
    id: "caddy",
    label: "Caddy",
    packageName: "caddy",
    summary: "간결한 구조와 현대적인 HTTP/프록시 처리에 특화된 모던 웹 서버입니다.",
  },
  {
    id: "lighttpd",
    label: "Lighttpd",
    packageName: "lighttpd",
    summary: "메모리 점유율이 매우 낮아 저사양 환경의 정적·FastCGI 호스팅에 최적화된 경량 서버입니다.",
  },
];

const webErrorMessages: Record<string, string> = {
  invalid_web_engine: "지원하지 않는 웹 서버 엔진입니다.",
  engine_not_installed: "선택한 웹 서버 엔진 패키지가 아직 설치되지 않았습니다. 엔진 관리 탭에서 먼저 설치하세요.",
  php_not_installed: "PHP 사이트를 실행하려면 PHP-FPM 런타임 설치가 필요합니다.",
  invalid_web_port: "포트 번호는 1~65535 범위여야 합니다.",
  web_port_reserved: "해당 포트는 SatronixOS 시스템 서비스(8080, SSH, SMB, SFTP, HTTPS 등)에서 사용 중입니다.",
  duplicate_site_binding: "동일한 포트와 도메인 조합을 사용하는 활성 사이트가 중복되어 있습니다.",
  invalid_server_name: "도메인(호스트명) 형식이 올바르지 않습니다. 전체 허용 시 _ 를 입력하세요.",
  invalid_document_root: "웹 파일 경로 형식이 올바르지 않거나 폴더를 생성할 수 없습니다.",
  document_root_not_allowed: "보안을 위해 웹 파일 경로는 /var/www/... 또는 공유 폴더(/srv/satronix/volumes/...) 하위만 지정할 수 있습니다.",
  invalid_index_files: "인덱스 파일 이름을 공백으로 구분해 올바르게 입력하세요. (예: index.php index.html)",
  invalid_proxy_target: "리버스 프록시 대상 주소는 http:// 또는 https:// 로 시작하는 올바른 URL이어야 합니다.",
  invalid_max_upload: "최대 업로드 크기는 1~2048 MB 사이로 지정하세요.",
  sample_index_exists: "해당 경로에 이미 index 파일이 존재합니다. 기존 파일을 보호하기 위해 덮어쓰지 않았습니다.",
  webserver_config_invalid: "웹 서버 설정 문법 검증에 실패했습니다. 입력 항목을 다시 확인하세요.",
  webserver_service_failed: "웹 서버 서비스를 시작하지 못했습니다. 다른 프로세스가 해당 포트를 사용 중인지 확인하세요.",
};

function explainWebError(code?: string): string {
  return webErrorMessages[code ?? ""] ?? "웹 서버 요청을 처리하지 못했습니다.";
}

export function WebServerSetupDialog({
  open,
  onOpenChange,
  installed,
  control,
  onOpenSettings,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  installed: (ManagedPackage & { application?: string })[];
  control?: PackageControl;
  onOpenSettings?: () => void;
}) {
  const toast = useToast();
  const [selectedEngine, setSelectedEngine] = useState<WebEngineId>("nginx");
  const [withPhp, setWithPhp] = useState(true);
  const [submitting, setSubmitting] = useState(false);

  const isPkgInstalled = (pkgName: string) =>
    installed.some((p) => p.name === pkgName || (pkgName === "php-fpm" && p.application === "php"));

  const engineInstalled = isPkgInstalled(selectedEngine);
  const phpInstalled = isPkgInstalled("php-fpm");

  const packagesToInstall = [
    ...(!engineInstalled ? [selectedEngine] : []),
    ...(withPhp && !phpInstalled ? ["php-fpm"] : []),
  ];

  async function handleConfirm() {
    if (packagesToInstall.length === 0) {
      onOpenChange(false);
      onOpenSettings?.();
      return;
    }
    if (!control) return;
    setSubmitting(true);
    try {
      if (control.installQueue) {
        await control.installQueue(packagesToInstall);
      } else {
        control.manage("install", { name: packagesToInstall[0], version: "" });
      }
      toast.info(`웹 서버 구성 설치를 시작했습니다: ${packagesToInstall.join(" + ")}`);
      onOpenChange(false);
      onOpenSettings?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "패키지 설치 요청에 실패했습니다.");
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="max-w-2xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>웹 서버 엔진 및 PHP 구성 선택</DialogTitle>
            <DialogDescription>
              사용 목적에 맞는 HTTP 웹 서버 엔진(Nginx, Apache 등)과 동적 PHP 스크립트 서버 연동 여부를 선택하세요.
            </DialogDescription>
          </div>
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={19} />
          </DialogClose>
        </DialogHeader>

        <DialogPanel className="grid gap-4">
          <div className="grid gap-2">
            <span className="text-xs font-semibold text-muted-foreground">1. 웹 서버 엔진 선택</span>
            <div className="sx-web-engine-grid" role="radiogroup" aria-label="웹 서버 엔진 선택">
              {WEB_ENGINE_CATALOG.map((eng) => {
                const inst = isPkgInstalled(eng.packageName);
                const checked = selectedEngine === eng.id;
                return (
                  <button
                    key={eng.id}
                    type="button"
                    role="radio"
                    aria-checked={checked}
                    className={`sx-web-engine-option${checked ? " selected" : ""}`}
                    onClick={() => setSelectedEngine(eng.id)}
                  >
                    <div className="sx-web-engine-option-head">
                      <div className="flex items-center gap-2 flex-wrap">
                        <strong>{eng.label}</strong>
                        <Badge variant="outline">{eng.packageName}</Badge>
                        {eng.recommended && <Badge variant="info">추천</Badge>}
                      </div>
                      {inst ? (
                        <Badge variant="success">{ko.installed}</Badge>
                      ) : checked ? (
                        <span className="sx-web-radio-check" aria-hidden="true">
                          <Check size={13} strokeWidth={2.6} />
                        </span>
                      ) : null}
                    </div>
                    <p>{eng.summary}</p>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="grid gap-2">
            <span className="text-xs font-semibold text-muted-foreground">2. PHP 스크립트 서버 연동 (선택)</span>
            <label className={`sx-web-php-toggle-card${withPhp ? " selected" : ""}`}>
              <div className="sx-web-php-copy">
                <div className="flex items-center gap-2 flex-wrap">
                  <Code size={16} aria-hidden="true" />
                  <strong>PHP-FPM 동적 웹 서버 런타임 함께 설치</strong>
                  <Badge variant="outline">php-fpm</Badge>
                  {phpInstalled && <Badge variant="success">{ko.installed}</Badge>}
                </div>
                <p>
                  WordPress, 그누보드, 라라벨 등 PHP 기반 웹사이트를 구동하려면 켜두세요. 정적 HTML/JS 사이트나 리버스 프록시만 사용할 경우 끌 수 있습니다.
                </p>
              </div>
              <Switch checked={withPhp} onCheckedChange={(v) => setWithPhp(Boolean(v))} />
            </label>
          </div>
        </DialogPanel>

        <DialogFooter className="items-center justify-between gap-2 flex-wrap">
          <span className="text-xs text-muted-foreground">
            {packagesToInstall.length > 0
              ? `설치 예정 패키지: ${packagesToInstall.join(", ")}`
              : "선택한 구성이 이미 모두 설치되어 있습니다."}
          </span>
          <div className="flex items-center gap-2">
            <DialogClose render={<Button type="button" variant="outline" />}>{ko.close}</DialogClose>
            <Button
              type="button"
              loading={submitting}
              disabled={submitting || (packagesToInstall.length > 0 && (!control || control.busy))}
              onClick={() => void handleConfirm()}
            >
              <Globe size={15} aria-hidden="true" />
              {packagesToInstall.length > 0 ? "선택한 구성으로 설치" : "웹 서버 설정 열기"}
            </Button>
          </div>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

function makeNewSite(index: number, existingPorts: number[]): WebSite {
  let nextPort = 8081 + index;
  while (existingPorts.includes(nextPort) || nextPort === 8080) {
    nextPort++;
  }
  return {
    id: `site-${Date.now().toString(36)}-${index}`,
    name: `가상 호스트 ${index + 1}`,
    enabled: true,
    port: nextPort,
    serverName: "_",
    mode: "static",
    documentRoot: `/var/www/site-${index + 1}`,
    indexFiles: "index.php index.html index.htm",
    phpEnabled: false,
    autoIndex: false,
    corsEnabled: false,
    proxyTarget: "",
  };
}

export function WebServerManagementView({
  snapshot,
  loading = false,
  failed = false,
  saving = false,
  serviceBusy = false,
  logs = "",
  logsLoading = false,
  activeJob = null,
  control,
  onRetry,
  onSaveConfig,
  onServiceAction,
  onInitRoot,
  onRefreshLogs,
  onOpenSetupWizard,
}: {
  snapshot: WebServerSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  saving?: boolean;
  serviceBusy?: boolean;
  logs?: string;
  logsLoading?: boolean;
  activeJob?: PackageJob | null;
  control?: PackageControl;
  onRetry?: () => void;
  onSaveConfig?: (cfg: WebServerConfig) => Promise<boolean>;
  onServiceAction?: (action: "start" | "stop" | "restart" | "reload") => Promise<void>;
  onInitRoot?: (docRoot: string, withPhp: boolean) => Promise<void>;
  onRefreshLogs?: () => void;
  onOpenSetupWizard?: () => void;
}) {
  const [draft, setDraft] = useState<WebServerConfig | null>(snapshot?.config ?? null);
  const [subpathInputs, setSubpathInputs] = useState<Record<string, string>>({});
  const [initBusyId, setInitBusyId] = useState<string | null>(null);

  useEffect(() => {
    if (snapshot?.config) {
      setDraft(snapshot.config);
    }
  }, [snapshot?.revision, snapshot?.config?.engine]);

  if (loading && !snapshot) {
    return <PageSkeleton cards={2} kpis={3} />;
  }

  if (failed || !snapshot || !draft) {
    return (
      <Card className="info-card">
        <CardPanel className="network-empty">
          <p>웹 서버 관리 정보를 불러오지 못했습니다.</p>
          {onRetry && (
            <Button variant="outline" size="sm" onClick={onRetry}>
              <RefreshCw size={14} /> {ko.retry}
            </Button>
          )}
        </CardPanel>
      </Card>
    );
  }

  const engines = snapshot.engines;
  const activeEngineMeta = engines.find((e) => e.id === draft.engine) ?? engines[0];
  const hostIp = snapshot.hostIps[0] || (typeof window !== "undefined" ? window.location.hostname : "127.0.0.1");
  const enabledSites = draft.sites.filter((s) => s.enabled);

  const engineSelectItems = WEB_ENGINE_CATALOG.map((item) => {
    const st = engines.find((e) => e.id === item.id);
    return {
      value: item.id,
      label: `${item.label}${st?.installed ? " (설치됨)" : " (미설치)"}`,
    };
  });

  const shareSelectItems = [
    { value: "__custom__", label: "직접 서버 경로 입력 (/var/www/...)" },
    ...snapshot.shareRoots.map((sh) => ({
      value: sh.path,
      label: `공유 폴더: ${sh.name}${sh.volumeName ? ` (${sh.volumeName})` : ""}`,
    })),
  ];

  function updateSite(idx: number, patch: Partial<WebSite>) {
    setDraft((prev) => {
      if (!prev) return prev;
      const nextSites = prev.sites.map((s, i) => (i === idx ? { ...s, ...patch } : s));
      return { ...prev, sites: nextSites };
    });
  }

  function matchedShareRoot(docRoot: string): WebShareRoot | undefined {
    return snapshot?.shareRoots.find(
      (sh) => docRoot === sh.path || docRoot.startsWith(`${sh.path}/`),
    );
  }

  return (
    <div className="sx-webserver-console">
      {activeJob && (
        <div data-slot="card" className="info-card sx-update-progress-card" role="status">
          <div data-slot="card-panel" className="sx-update-progress-body">
            <div className="sx-update-progress-head">
              <div className="sx-update-progress-title">
                <span className="sx-update-spinner-badge" aria-hidden="true">
                  <RefreshCw size={16} className="sx-spin-icon" />
                </span>
                <div>
                  <strong>웹 서버 패키지 작업 진행 중: {activeJob.name}</strong>
                  <p>설치가 완료되면 웹 서버 엔진 및 PHP 상태가 자동으로 갱신됩니다...</p>
                </div>
              </div>
            </div>
            <div className="sx-update-progress-track is-indeterminate" role="progressbar">
              <div className="sx-update-progress-fill" />
            </div>
          </div>
        </div>
      )}

      <StatusKpiStrip
        items={[
          {
            label: "선택된 웹 서버 엔진",
            value: activeEngineMeta
              ? `${activeEngineMeta.label}`
              : draft.engine,
            hint: !activeEngineMeta?.installed
              ? "미설치 · 엔진 설치 필요"
              : snapshot.serviceUp
                ? `실행 중${activeEngineMeta.version ? ` · v${activeEngineMeta.version}` : ""}`
                : "중지됨",
          },
          {
            label: "PHP 스크립트 런타임",
            value: snapshot.php.installed
              ? `PHP ${snapshot.php.version?.split("-")[0] || "FPM"}`
              : "미설치",
            hint: snapshot.php.installed
              ? snapshot.php.socketPath || "FastCGI 연동 준비됨"
              : "동적 PHP 구동 시 설치",
          },
          {
            label: "활성 사이트 · 포트",
            value: `${enabledSites.length}개 사이트`,
            hint:
              enabledSites.length > 0
                ? enabledSites.map((s) => `${s.port}/tcp`).join(", ")
                : "활성 포트 없음",
          },
        ]}
      />

      {!snapshot.anyEngine && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>설치된 웹 서버 엔진이 없습니다</AlertTitle>
          <AlertDescription>
            <p>Nginx, Apache, Caddy, Lighttpd 중 원하는 웹 서버 엔진과 PHP 연동 구성을 먼저 설치하세요.</p>
            {onOpenSetupWizard && (
              <div className="mt-2">
                <Button type="button" size="sm" onClick={onOpenSetupWizard}>
                  <Plus size={14} /> 웹 서버 엔진 · PHP 선택 설치
                </Button>
              </div>
            )}
          </AlertDescription>
        </Alert>
      )}

      <Tabs defaultValue="sites" className="system-tabs">
        <div className="tabs-scroll">
          <TabsList variant="underline" aria-label="웹 서버 관리 탭">
            <TabsTab value="sites">웹 설정 및 가상 호스트</TabsTab>
            <TabsTab value="engines">엔진 · PHP 설치 관리</TabsTab>
            <TabsTab value="logs" onClick={() => onRefreshLogs?.()}>
              웹 서버 로그
            </TabsTab>
          </TabsList>
        </div>

        <TabsPanel value="sites" className="grid gap-4 pt-2">
          {/* Global Web Engine & HTTP Options */}
          <Card className="info-card">
            <CardHeader className="sx-widget-card-header flex-wrap">
              <CardTitle render={<h2 />}>기본 엔진 및 공통 웹 설정</CardTitle>
              <div className="flex items-center gap-2 flex-wrap">
                {activeEngineMeta?.installed && (
                  <>
                    {snapshot.serviceUp ? (
                      <>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={serviceBusy || saving}
                          onClick={() => void onServiceAction?.("restart")}
                        >
                          <RotateCw size={13} /> 재시작
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={serviceBusy || saving}
                          onClick={() => void onServiceAction?.("stop")}
                        >
                          <Square size={13} /> 중지
                        </Button>
                      </>
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={serviceBusy || saving}
                        onClick={() => void onServiceAction?.("start")}
                      >
                        <Play size={13} /> 시작
                      </Button>
                    )}
                  </>
                )}
                {onOpenSetupWizard && (
                  <Button type="button" size="sm" variant="outline" onClick={onOpenSetupWizard}>
                    <Plus size={13} /> 엔진 · PHP 추가 설치
                  </Button>
                )}
              </div>
            </CardHeader>
            <CardPanel className="grid gap-4">
              <div className="network-static-grid">
                <label className="network-input-group">
                  <span>사용할 웹 서버 엔진</span>
                  <Select
                    items={engineSelectItems}
                    value={draft.engine}
                    onValueChange={(v) => v && setDraft({ ...draft, engine: v as WebEngineId })}
                  >
                    <SelectTrigger className="w-full min-w-0">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectPopup>
                      {engineSelectItems.map((opt) => (
                        <SelectItem key={opt.value} value={opt.value}>
                          {opt.label}
                        </SelectItem>
                      ))}
                    </SelectPopup>
                  </Select>
                  <small>엔진을 변경해 적용하면 기존 엔진의 포트 충돌을 자동으로 중지하고 전환합니다.</small>
                </label>

                <label className="network-input-group">
                  <span>최대 요청 / 파일 업로드 크기 (MB)</span>
                  <Input
                    type="number"
                    min={1}
                    max={2048}
                    value={String(draft.maxUploadMB)}
                    onChange={(e) =>
                      setDraft({ ...draft, maxUploadMB: Number.parseInt(e.target.value || "64", 10) || 64 })
                    }
                  />
                  <small>웹 폼 및 PHP 업로드 본문 최대 허용 용량 (1~2048 MB)</small>
                </label>
              </div>

              <div className="sx-web-toggles-grid">
                <label className="network-switch-row">
                  <Switch
                    checked={draft.enabled}
                    onCheckedChange={(v) => setDraft({ ...draft, enabled: Boolean(v) })}
                  />
                  <span>웹 서버 서비스 활성화 (부팅 시 자동 시작)</span>
                </label>
                <label className="network-switch-row">
                  <Switch
                    checked={draft.compression}
                    onCheckedChange={(v) => setDraft({ ...draft, compression: Boolean(v) })}
                  />
                  <span>Gzip 전송 압축 사용 (텍스트·CSS·JS·JSON)</span>
                </label>
                <label className="network-switch-row">
                  <Switch
                    checked={draft.securityHeaders}
                    onCheckedChange={(v) => setDraft({ ...draft, securityHeaders: Boolean(v) })}
                  />
                  <span>보안 응답 헤더 및 숨김 폴더(.git, .env, .recycle) 차단</span>
                </label>
                <label className="network-switch-row">
                  <Switch
                    checked={draft.accessLog}
                    onCheckedChange={(v) => setDraft({ ...draft, accessLog: Boolean(v) })}
                  />
                  <span>HTTP 접속 로그 기록</span>
                </label>
              </div>
            </CardPanel>
          </Card>

          {/* Sites / Virtual Hosts */}
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <div>
              <h3 className="text-base font-bold m-0">사이트 및 웹 파일 경로 (가상 호스트)</h3>
              <p className="text-xs text-muted-foreground m-0 mt-0.5">
                포트 또는 도메인별로 여러 웹사이트와 공유 폴더 경로, PHP 사용 여부, 리버스 프록시를 개별 지정할 수 있습니다.
              </p>
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={draft.sites.length >= 24}
              onClick={() =>
                setDraft({
                  ...draft,
                  sites: [
                    ...draft.sites,
                    makeNewSite(
                      draft.sites.length,
                      draft.sites.map((s) => s.port),
                    ),
                  ],
                })
              }
            >
              <Plus size={14} /> 가상 호스트 추가
            </Button>
          </div>

          {draft.sites.map((site, idx) => {
            const matchedShare = matchedShareRoot(site.documentRoot);
            const shareSelectValue = matchedShare ? matchedShare.path : "__custom__";
            const relativeSub =
              matchedShare && site.documentRoot.startsWith(`${matchedShare.path}/`)
                ? site.documentRoot.slice(matchedShare.path.length + 1)
                : subpathInputs[site.id] ?? "";
            const previewHost = site.serverName && site.serverName !== "_" && !site.serverName.startsWith("*")
              ? site.serverName
              : hostIp;
            const previewUrl = `http://${previewHost}:${site.port}`;

            const modeItems = [
              { value: "static", label: "웹 파일 서버 (정적 HTML · PHP)" },
              { value: "proxy", label: "리버스 프록시 (내부 서비스 포트 연결)" },
            ];

            return (
              <Card key={site.id} className="info-card sx-web-site-card">
                <CardHeader className="sx-widget-card-header flex-wrap">
                  <div className="flex items-center gap-2.5 flex-wrap">
                    <Globe size={17} aria-hidden="true" />
                    <Input
                      className="w-48"
                      value={site.name}
                      aria-label="사이트 이름"
                      placeholder="사이트 이름"
                      onChange={(e) => updateSite(idx, { name: e.target.value })}
                    />
                    <Badge variant={site.enabled ? "success" : "outline"}>
                      {site.enabled ? `${site.port}/tcp 활성` : "비활성"}
                    </Badge>
                  </div>
                  <div className="flex items-center gap-3 flex-wrap">
                    {site.enabled && snapshot.serviceUp && (
                      <a
                        href={previewUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="sx-widget-link"
                      >
                        {previewUrl} <ExternalLink size={12} />
                      </a>
                    )}
                    <label className="network-switch-row text-xs">
                      <Switch
                        checked={site.enabled}
                        onCheckedChange={(v) => updateSite(idx, { enabled: Boolean(v) })}
                      />
                      <span>사용</span>
                    </label>
                    {draft.sites.length > 1 && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-label={`${site.name} 사이트 삭제`}
                        onClick={() =>
                          setDraft({
                            ...draft,
                            sites: draft.sites.filter((_, i) => i !== idx),
                          })
                        }
                      >
                        <Trash2 size={14} />
                      </Button>
                    )}
                  </div>
                </CardHeader>

                <CardPanel className="grid gap-4">
                  <div className="sx-web-site-top-grid">
                    <label className="network-input-group">
                      <span>접속 포트 (HTTP)</span>
                      <Input
                        type="number"
                        min={1}
                        max={65535}
                        value={String(site.port)}
                        onChange={(e) =>
                          updateSite(idx, { port: Number.parseInt(e.target.value || "8081", 10) || 8081 })
                        }
                      />
                      <small>8080(관리 콘솔), SSH, SMB 외 사용 가능한 포트 · 방화벽 자동 허용</small>
                    </label>

                    <label className="network-input-group">
                      <span>도메인 / 호스트 이름 (Server Name)</span>
                      <Input
                        value={site.serverName}
                        placeholder="_ (모든 호스트 허용) 또는 example.com"
                        onChange={(e) => updateSite(idx, { serverName: e.target.value })}
                      />
                      <small>IP로 바로 접속하려면 기본값 _ 로 두세요.</small>
                    </label>

                    <label className="network-input-group">
                      <span>사이트 운영 방식</span>
                      <Select
                        items={modeItems}
                        value={site.mode}
                        onValueChange={(v) => v && updateSite(idx, { mode: v as "static" | "proxy" })}
                      >
                        <SelectTrigger className="w-full min-w-0">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectPopup>
                          {modeItems.map((m) => (
                            <SelectItem key={m.value} value={m.value}>
                              {m.label}
                            </SelectItem>
                          ))}
                        </SelectPopup>
                      </Select>
                      <small>파일 직접 호스팅 또는 내부 컨테이너/앱 프록시 선택</small>
                    </label>
                  </div>

                  {site.mode === "static" ? (
                    <>
                      <div className="sx-web-docroot-box">
                        <div className="network-static-grid">
                          <label className="network-input-group">
                            <span>
                              <FolderOpen size={13} className="inline mr-1" aria-hidden="true" />
                              웹 파일 위치 선택 (공유 폴더 연동)
                            </span>
                            <Select
                              items={shareSelectItems}
                              value={shareSelectValue}
                              onValueChange={(val) => {
                                if (!val) return;
                                if (val === "__custom__") {
                                  updateSite(idx, { documentRoot: "/var/www/html" });
                                } else {
                                  const sub = (subpathInputs[site.id] ?? "").trim().replace(/^\/+|\/+$/g, "");
                                  updateSite(idx, { documentRoot: sub ? `${val}/${sub}` : val });
                                }
                              }}
                            >
                              <SelectTrigger className="w-full min-w-0">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectPopup>
                                {shareSelectItems.map((sh) => (
                                  <SelectItem key={sh.value} value={sh.value}>
                                    {sh.label}
                                  </SelectItem>
                                ))}
                              </SelectPopup>
                            </Select>
                            <small>
                              공유 폴더를 선택하면 파일 관리자·SMB·FTP로 웹 파일을 바로 올릴 수 있습니다.
                            </small>
                          </label>

                          {matchedShare ? (
                            <label className="network-input-group">
                              <span>공유 폴더 내 하위 폴더 (선택)</span>
                              <Input
                                value={relativeSub}
                                placeholder="예: www 또는 public_html (비워두면 공유 폴더 루트)"
                                onChange={(e) => {
                                  const cleanSub = e.target.value.replace(/^\/+/, "");
                                  setSubpathInputs((p) => ({ ...p, [site.id]: cleanSub }));
                                  const trimmed = cleanSub.trim().replace(/\/+$/g, "");
                                  updateSite(idx, {
                                    documentRoot: trimmed ? `${matchedShare.path}/${trimmed}` : matchedShare.path,
                                  });
                                }}
                              />
                              <small>공유 폴더 안의 특정 하위 디렉터리만 웹에 공개할 때 입력합니다.</small>
                            </label>
                          ) : (
                            <label className="network-input-group">
                              <span>기본 인덱스 문서 우선순위</span>
                              <Input
                                value={site.indexFiles}
                                placeholder="index.php index.html index.htm"
                                onChange={(e) => updateSite(idx, { indexFiles: e.target.value })}
                              />
                              <small>공백으로 구분하여 우선 찾을 파일명을 지정합니다.</small>
                            </label>
                          )}
                        </div>

                        <div className="sx-web-docroot-direct-row">
                          <label className="network-input-group flex-1">
                            <span>실제 서버 웹 파일 경로 (Document Root)</span>
                            <Input
                              value={site.documentRoot}
                              placeholder="/var/www/html 또는 /srv/satronix/volumes/..."
                              onChange={(e) => updateSite(idx, { documentRoot: e.target.value })}
                            />
                          </label>
                          {onInitRoot && (
                            <Button
                              type="button"
                              variant="outline"
                              loading={initBusyId === site.id}
                              disabled={!site.documentRoot.trim() || initBusyId !== null}
                              onClick={async () => {
                                setInitBusyId(site.id);
                                try {
                                  await onInitRoot(site.documentRoot.trim(), site.phpEnabled);
                                } finally {
                                  setInitBusyId(null);
                                }
                              }}
                            >
                              <FileCode2 size={14} />
                              {site.phpEnabled ? "테스트 index.php 생성" : "테스트 index.html 생성"}
                            </Button>
                          )}
                        </div>

                        {matchedShare && (
                          <label className="network-input-group">
                            <span>기본 인덱스 문서 우선순위</span>
                            <Input
                              value={site.indexFiles}
                              placeholder="index.php index.html index.htm"
                              onChange={(e) => updateSite(idx, { indexFiles: e.target.value })}
                            />
                          </label>
                        )}
                      </div>

                      <div className="sx-web-toggles-grid">
                        <div className="flex items-center gap-3 flex-wrap">
                          <label className="network-switch-row">
                            <Switch
                              checked={site.phpEnabled}
                              onCheckedChange={(v) => updateSite(idx, { phpEnabled: Boolean(v) })}
                            />
                            <span>PHP 스크립트 처리 (PHP-FPM 연동)</span>
                          </label>
                          {site.phpEnabled && !snapshot.php.installed && control && (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              disabled={control.busy}
                              onClick={() => {
                                if (control.installQueue) void control.installQueue(["php-fpm"]);
                                else control.manage("install", { name: "php-fpm", version: "" });
                              }}
                            >
                              <Plus size={13} /> PHP-FPM 지금 설치
                            </Button>
                          )}
                        </div>

                        <label className="network-switch-row">
                          <Switch
                            checked={site.autoIndex}
                            onCheckedChange={(v) => updateSite(idx, { autoIndex: Boolean(v) })}
                          />
                          <span>디렉터리 파일 목록 표시 (Autoindex)</span>
                        </label>

                        <label className="network-switch-row">
                          <Switch
                            checked={site.corsEnabled}
                            onCheckedChange={(v) => updateSite(idx, { corsEnabled: Boolean(v) })}
                          />
                          <span>교차 출처 리소스 허용 (CORS 헤더 추가)</span>
                        </label>
                      </div>
                    </>
                  ) : (
                    <div className="grid gap-3">
                      <label className="network-input-group">
                        <span>리버스 프록시 대상 URL (Upstream)</span>
                        <Input
                          value={site.proxyTarget ?? ""}
                          placeholder="예: http://127.0.0.1:3000 또는 http://127.0.0.1:9000"
                          onChange={(e) => updateSite(idx, { proxyTarget: e.target.value })}
                        />
                        <small>
                          Docker 컨테이너나 내부 애플리케이션 포트로 HTTP 및 WebSocket 요청을 전달합니다.
                        </small>
                      </label>
                      <label className="network-switch-row">
                        <Switch
                          checked={site.corsEnabled}
                          onCheckedChange={(v) => updateSite(idx, { corsEnabled: Boolean(v) })}
                        />
                        <span>교차 출처 리소스 허용 (CORS 헤더 추가)</span>
                      </label>
                    </div>
                  )}
                </CardPanel>
              </Card>
            );
          })}

          <div className="flex items-center justify-end gap-2 pt-1">
            <Button
              type="button"
              loading={saving}
              disabled={saving || !activeEngineMeta?.installed}
              onClick={() => void onSaveConfig?.(draft)}
            >
              <Save size={15} />
              웹 서버 설정 적용
            </Button>
          </div>
        </TabsPanel>

        <TabsPanel value="engines" className="grid gap-3 pt-2">
          {WEB_ENGINE_CATALOG.map((item) => {
            const st = engines.find((e) => e.id === item.id);
            const isSelected = snapshot.config.engine === item.id;
            return (
              <Card key={item.id} className="info-card">
                <CardPanel className="sx-web-runtime-row">
                  <div className="sx-web-runtime-info">
                    <div className="flex items-center gap-2 flex-wrap">
                      <Server size={16} aria-hidden="true" />
                      <strong>{item.label}</strong>
                      <Badge variant="outline">{item.packageName}</Badge>
                      {st?.version && <Badge variant="outline">v{st.version}</Badge>}
                      {st?.installed ? (
                        <Badge variant={st.active ? "success" : "outline"}>
                          {st.active ? "설치됨 · 실행 중" : "설치됨 · 대기"}
                        </Badge>
                      ) : (
                        <Badge variant="outline">미설치</Badge>
                      )}
                      {isSelected && st?.installed && <Badge variant="info">현재 선택된 엔진</Badge>}
                    </div>
                    <p>{item.summary}</p>
                  </div>
                  <div className="flex items-center gap-2 flex-shrink-0">
                    {st?.installed ? (
                      !isSelected && (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={saving}
                          onClick={() => {
                            const next = { ...draft, engine: item.id };
                            setDraft(next);
                            void onSaveConfig?.(next);
                          }}
                        >
                          이 엔진으로 전환
                        </Button>
                      )
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={!control || control.busy}
                        onClick={() => {
                          if (control?.installQueue) void control.installQueue([item.packageName]);
                          else control?.manage("install", { name: item.packageName, version: "" });
                        }}
                      >
                        <Plus size={14} /> {ko.install}
                      </Button>
                    )}
                  </div>
                </CardPanel>
              </Card>
            );
          })}

          <Card className="info-card">
            <CardPanel className="sx-web-runtime-row">
              <div className="sx-web-runtime-info">
                <div className="flex items-center gap-2 flex-wrap">
                  <Code size={16} aria-hidden="true" />
                  <strong>PHP-FPM (동적 PHP 서버 런타임)</strong>
                  <Badge variant="outline">php-fpm</Badge>
                  {snapshot.php.version && <Badge variant="outline">v{snapshot.php.version}</Badge>}
                  <Badge variant={snapshot.php.installed ? "success" : "outline"}>
                    {snapshot.php.installed
                      ? snapshot.php.active
                        ? "설치됨 · 실행 중"
                        : "설치됨"
                      : "미설치"}
                  </Badge>
                </div>
                <p>
                  Nginx, Apache, Caddy, Lighttpd 모두와 표준 Unix 소켓({snapshot.php.socketPath || "/run/php/php*-fpm.sock"})으로 연결되는 FastCGI PHP 실행기입니다.
                </p>
              </div>
              <div className="flex items-center gap-2 flex-shrink-0">
                {!snapshot.php.installed && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!control || control.busy}
                    onClick={() => {
                      if (control?.installQueue) void control.installQueue(["php-fpm"]);
                      else control?.manage("install", { name: "php-fpm", version: "" });
                    }}
                  >
                    <Plus size={14} /> {ko.install}
                  </Button>
                )}
              </div>
            </CardPanel>
          </Card>
        </TabsPanel>

        <TabsPanel value="logs" className="grid gap-3 pt-2">
          <Card className="info-card">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                웹 서버 및 PHP-FPM 서비스 로그 ({activeEngineMeta?.label ?? draft.engine})
              </CardTitle>
              <div className="flex items-center gap-2">
                {logs && <CopyButton value={logs} label="로그 복사" variant="outline" size="sm" />}
                <Button type="button" size="sm" variant="outline" loading={logsLoading} onClick={onRefreshLogs}>
                  <RefreshCw size={14} /> {ko.refreshStorage}
                </Button>
              </div>
            </CardHeader>
            <CardPanel>
              <pre className="docker-logs">
                {logs ? logs : "출력된 최근 웹 서버 로그가 없습니다."}
              </pre>
            </CardPanel>
          </Card>
        </TabsPanel>
      </Tabs>
    </div>
  );
}

export function WebServerDialog({
  open,
  onOpenChange,
  control,
  jobs = [],
  onOpenSetupWizard,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  control?: PackageControl;
  jobs?: PackageJob[];
  onOpenSetupWizard?: () => void;
}) {
  const toast = useToast();
  const [snapshot, setSnapshot] = useState<WebServerSnapshot | null>(null);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [serviceBusy, setServiceBusy] = useState(false);
  const [logs, setLogs] = useState("");
  const [logsLoading, setLogsLoading] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await fetch("/api/webserver", { cache: "no-store", signal: AbortSignal.timeout(8000) });
      if (!res.ok) throw new Error("unavailable");
      const data = (await res.json()) as WebServerSnapshot;
      setSnapshot(data);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, []);

  const loadLogs = useCallback(async () => {
    setLogsLoading(true);
    try {
      const res = await fetch("/api/webserver/logs", { cache: "no-store", signal: AbortSignal.timeout(8000) });
      if (!res.ok) return;
      const data = (await res.json()) as { content?: string };
      setLogs(data.content ?? "");
    } catch {
      // Ignore log read errors.
    } finally {
      setLogsLoading(false);
    }
  }, []);

  useEffect(() => {
    if (open) {
      void load();
    }
  }, [open, load]);

  const activeWebPkgJob =
    jobs.find(
      (j) =>
        j.state !== "complete" &&
        j.state !== "failed" &&
        (["nginx", "apache2", "caddy", "lighttpd", "php-fpm", "php"].includes(j.name) || j.name.startsWith("php")),
    ) ?? null;

  // Refresh snapshot automatically when a web/php package job finishes.
  const completedWebJobsCount = jobs.filter(
    (j) =>
      j.state === "complete" &&
      (["nginx", "apache2", "caddy", "lighttpd", "php-fpm", "php"].includes(j.name) || j.name.startsWith("php")),
  ).length;
  useEffect(() => {
    if (open) void load();
  }, [completedWebJobsCount, open, load]);

  async function saveConfig(cfg: WebServerConfig): Promise<boolean> {
    setSaving(true);
    try {
      const res = await fetch("/api/webserver/config", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify(cfg),
        signal: AbortSignal.timeout(25000),
      });
      if (!res.ok) {
        const err = (await res.json().catch(() => ({}))) as { code?: string };
        toast.error(explainWebError(err.code));
        return false;
      }
      const next = (await res.json()) as WebServerSnapshot;
      setSnapshot(next);
      toast.success("웹 서버 설정과 가상 호스트 구성을 적용했습니다.");
      return true;
    } catch {
      toast.error("웹 서버 설정 저장 중 통신 오류가 발생했습니다.");
      return false;
    } finally {
      setSaving(false);
    }
  }

  async function controlService(action: "start" | "stop" | "restart" | "reload") {
    setServiceBusy(true);
    try {
      const res = await fetch("/api/webserver/service", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ action }),
        signal: AbortSignal.timeout(20000),
      });
      if (!res.ok) {
        const err = (await res.json().catch(() => ({}))) as { code?: string };
        toast.error(explainWebError(err.code));
        return;
      }
      const next = (await res.json()) as WebServerSnapshot;
      setSnapshot(next);
      const actionKo = action === "start" ? "시작" : action === "stop" ? "중지" : "재시작";
      toast.success(`웹 서버 서비스를 ${actionKo}했습니다.`);
    } catch {
      toast.error("웹 서버 서비스 제어에 실패했습니다.");
    } finally {
      setServiceBusy(false);
    }
  }

  async function initRoot(docRoot: string, withPhp: boolean) {
    try {
      const res = await fetch("/api/webserver/init-root", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ documentRoot: docRoot, withPhp, overwrite: false }),
        signal: AbortSignal.timeout(10000),
      });
      if (!res.ok) {
        const err = (await res.json().catch(() => ({}))) as { code?: string };
        toast.error(explainWebError(err.code));
        return;
      }
      const data = (await res.json()) as { file?: string };
      toast.success(`테스트 웹 페이지를 생성했습니다: ${data.file ?? docRoot}`);
    } catch {
      toast.error("테스트 웹 페이지 생성에 실패했습니다.");
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="containers-dialog-popup" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>웹 서버 관리 (Nginx · Apache · Caddy · PHP)</DialogTitle>
            <DialogDescription>
              웹 서버 엔진을 전환하고 웹 파일 경로(공유 폴더 연동), 가상 호스트 포트·도메인, PHP-FPM 및 리버스 프록시를 구성합니다.
            </DialogDescription>
          </div>
          <div className="containers-dialog-actions">
            <Button type="button" variant="outline" size="sm" loading={loading} onClick={() => void load()}>
              <RefreshCw size={14} /> {ko.refreshStorage}
            </Button>
            <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
              <X size={19} />
            </DialogClose>
          </div>
        </DialogHeader>

        <DialogPanel className="containers-dialog-panel">
          <WebServerManagementView
            snapshot={snapshot}
            loading={loading}
            failed={failed}
            saving={saving}
            serviceBusy={serviceBusy}
            logs={logs}
            logsLoading={logsLoading}
            activeJob={activeWebPkgJob}
            control={control}
            onRetry={() => void load()}
            onSaveConfig={saveConfig}
            onServiceAction={controlService}
            onInitRoot={initRoot}
            onRefreshLogs={() => void loadLogs()}
            onOpenSetupWizard={onOpenSetupWizard}
          />
        </DialogPanel>
      </DialogPopup>
    </Dialog>
  );
}
