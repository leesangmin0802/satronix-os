import { useCallback, useEffect, useState } from "react";
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  Bell,
  CheckCircle2,
  CircleAlert,
  Cpu,
  ExternalLink,
  HardDrive,
  MemoryStick,
  Network,
  Server,
} from "lucide-react";
import { Progress } from "./components/ui/progress";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { formatCapacity, formatStorageCapacity } from "./capacity";
import type { AdminActions } from "./auth";
import { LiveChart } from "./live-chart";
import { ko } from "./messages";
import { formatNetworkRate, formatNumber, formatUptime } from "./status-format";
import type { ConnectionState, ServerStatus, StatusSample } from "./server-status";
import type { StorageView } from "./storage";
import { SmartAlerts, type SmartView } from "./smart";
import type { ConnectedClient } from "./system-admin";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { CopyButton } from "./ui-helpers";
import { ProcessMonitorPanel, type ProcessSnapshot } from "./processes";
import { ServiceControlDialog } from "./system-controls";
import { brandLogoUrl } from "./brand";

export type SystemAlertItem = {
  id: string;
  severity: "error" | "warning" | "info" | string;
  category: string;
  title: string;
  detail?: string;
  href?: string;
  timestamp?: string;
};

export type DashboardSecuritySummary = {
  rebootRequired: boolean;
  rebootPackages: string[];
  securityPendingCount: number;
  fixableCveCount: number;
  lynisWarnings: number;
  lynisScore?: number;
};

export type DashboardOverview = {
  services: {
    smb: boolean;
    sftp: boolean;
    webFiles: boolean;
    docker: boolean;
    backup: boolean;
    firewall: boolean;
    https: boolean;
    mdns: boolean;
    ssh: boolean;
  };
  clients: ConnectedClient[];
  security?: DashboardSecuritySummary;
  alerts?: SystemAlertItem[];
};

const protocolLabels: Record<string, string> = {
  web: ko.dashboardProtocolWeb,
  ssh: ko.dashboardProtocolSsh,
  smb: ko.dashboardProtocolSmb,
  sftp: ko.dashboardProtocolSftp,
};

function useDashboardOverview(enabled: boolean): { overview: DashboardOverview | null; reload: () => void } {
  const [overview, setOverview] = useState<DashboardOverview | null>(null);
  const load = useCallback(async () => {
    try {
      const res = await fetch("/api/system/overview", { cache: "no-store", signal: AbortSignal.timeout(4000) });
      if (!res.ok) return;
      const data = (await res.json()) as DashboardOverview;
      if (data?.services) setOverview(data);
    } catch {
      // Ignore transient background fetch error on dashboard overview.
    }
  }, []);
  useEffect(() => {
    if (!enabled) return;
    let stopped = false;
    async function run() {
      if (!stopped) await load();
    }
    void run();
    const timer = setInterval(() => void run(), 5000);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [enabled, load]);
  return { overview, reload: () => void load() };
}

function RadialGauge({
  percent,
  valueText,
  unitText,
  subText,
  color = "var(--sx-primary)",
  size = 126,
}: {
  percent: number | null | undefined;
  valueText: string;
  unitText: string;
  subText?: string;
  color?: string;
  size?: number;
}) {
  const clamped = percent == null || !Number.isFinite(percent) ? 0 : Math.max(0, Math.min(100, percent));
  const stroke = 10;
  const r = (size - stroke) / 2;
  const c = 2 * Math.PI * r;
  const arcLen = c * 0.75;
  const filled = (arcLen * clamped) / 100;

  return (
    <div className="sx-gauge" style={{ width: size, height: size }}>
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} aria-hidden="true">
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke="var(--alt-bg1)"
          strokeWidth={stroke}
          strokeDasharray={`${arcLen} ${c}`}
          strokeLinecap="round"
          transform={`rotate(135 ${size / 2} ${size / 2})`}
        />
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke={color}
          strokeWidth={stroke}
          strokeDasharray={`${filled} ${c}`}
          strokeLinecap="round"
          transform={`rotate(135 ${size / 2} ${size / 2})`}
          style={{ transition: "stroke-dasharray 320ms ease" }}
        />
      </svg>
      <div className="sx-gauge-center">
        <div className="metric-value sx-gauge-value">
          {valueText}
          <span>{unitText}</span>
        </div>
        {subText && <small className="sx-gauge-sub">{subText}</small>}
      </div>
    </div>
  );
}

function MemoryDonut({
  usedBytes,
  cachedBytes,
  totalBytes,
}: {
  usedBytes: number;
  cachedBytes: number;
  totalBytes: number;
}) {
  const size = 112;
  const stroke = 12;
  const r = (size - stroke) / 2;
  const c = 2 * Math.PI * r;
  const safeTotal = totalBytes > 0 ? totalBytes : 1;
  const usedFrac = Math.max(0, Math.min(1, usedBytes / safeTotal));
  const cachedFrac = Math.max(0, Math.min(1 - usedFrac, cachedBytes / safeTotal));
  const usedLen = c * usedFrac;
  const cachedLen = c * cachedFrac;

  return (
    <svg className="sx-donut-svg" width={size} height={size} viewBox={`0 0 ${size} ${size}`} aria-hidden="true">
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--alt-bg1)" strokeWidth={stroke} />
      {cachedLen > 0 && (
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke="var(--sx-cyan)"
          strokeWidth={stroke}
          strokeDasharray={`${cachedLen} ${c}`}
          strokeDashoffset={-usedLen}
          transform={`rotate(-90 ${size / 2} ${size / 2})`}
        />
      )}
      {usedLen > 0 && (
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke="var(--sx-primary)"
          strokeWidth={stroke}
          strokeDasharray={`${usedLen} ${c}`}
          transform={`rotate(-90 ${size / 2} ${size / 2})`}
        />
      )}
    </svg>
  );
}

const timeFormatter = new Intl.DateTimeFormat("ko-KR", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});

export function Dashboard({
  insecure,
  connection = "pending",
  status = null,
  samples = [],
  storage,
  smart,
  overview: initialOverview,
  processes: initialProcesses,
  onReloadOverview,
  onOpenAlertsDrawer,
  onLogout: _onLogout,
  onOpenCommandPalette: _onOpenCommandPalette,
  onSessionExpired,
}: {
  insecure: boolean;
  connection?: ConnectionState;
  status?: ServerStatus | null;
  samples?: StatusSample[];
  storage?: StorageView;
  smart?: SmartView;
  overview?: DashboardOverview | null;
  processes?: ProcessSnapshot | null;
  onReloadOverview?: () => void;
  onOpenAlertsDrawer?: () => void;
  onLogout?: AdminActions["onLogout"];
  onOpenCommandPalette?: () => void;
  onSessionExpired?: () => void;
}) {
  const { overview: fetchedOverview, reload: localReload } = useDashboardOverview(initialOverview === undefined);
  const overview = initialOverview !== undefined ? initialOverview : fetchedOverview;
  const reloadOverview = onReloadOverview ?? localReload;

  const cpu = status?.cpu;
  const memory = status?.memory;
  const network = status?.network;
  const memPercent = memory && memory.totalBytes > 0 ? (100 * memory.usedBytes) / memory.totalBytes : null;
  const timestamps = samples.map((sample) => sample.timestamp);
  const lastSample = samples.at(-1);
  const inventory = storage?.inventory;
  const dataDrives = inventory?.drives.filter((drive) => drive.role === "data") ?? [];
  const rawCapacity =
    inventory?.systemIdentified &&
    dataDrives.every((drive) => drive.sizeBytes != null) &&
    (dataDrives.length > 0 || !inventory.drives.some((drive) => drive.role === "unknown"))
      ? dataDrives.reduce((total, drive) => total + (drive.sizeBytes ?? 0), 0)
      : null;
  const dataVolumes = inventory?.volumes.filter((volume) => volume.role === "data") ?? [];
  const dataVolumeCount = dataVolumes.length;
  const totalVolSize = dataVolumes.reduce((sum, v) => sum + (v.sizeBytes ?? 0), 0);
  const totalVolUsed = dataVolumes.reduce((sum, v) => sum + (v.usedBytes ?? 0), 0);
  const poolUsedPct = totalVolSize > 0 ? (100 * totalVolUsed) / totalVolSize : null;

  const smartReports = smart?.snapshot?.reports ?? [];
  const smartHealthyCount = smartReports.filter((r) => r.state === "healthy").length;
  const smartWarnCount = smartReports.filter((r) => r.state === "warning" || r.state === "failing").length;
  const degradedArrays = (inventory?.arrays ?? []).filter((a) => a.degraded != null && a.degraded > 0).length;
  const storageHealthy = smartWarnCount === 0 && degradedArrays === 0;

  const cpuTemp = status?.details?.hardware?.cpuTemperatureC;
  const productVersion = status?.details?.productVersion;

  const serviceRows = [
    { name: ko.smb, active: overview?.services.smb, href: "#/files/services" },
    { name: ko.firewallServiceSftp, active: overview?.services.sftp, href: "#/files/services" },
    { name: ko.webFiles, active: overview?.services.webFiles, href: "#/files/services" },
    { name: ko.docker, active: overview?.services.docker, href: "#/docker" },
    { name: ko.dataBackup, active: overview?.services.backup, href: "#/maintenance/data-backup" },
    { name: ko.firewall, active: overview?.services.firewall, href: "#/connectivity/security" },
    { name: ko.https, active: overview?.services.https, href: "#/connectivity/security" },
    { name: ko.dashboardMdnsService, active: overview?.services.mdns, href: "#/connectivity/network" },
    { name: ko.sshService, active: overview?.services.ssh, href: "#/connectivity/terminal" },
  ];

  const clients = overview?.clients ?? [];
  const serverIps = status?.ipAddresses ?? [];
  const alerts = overview?.alerts ?? [];
  const categoryLabels: Record<string, string> = {
    service: ko.alertCategoryService,
    storage: ko.alertCategoryStorage,
    security: ko.alertCategorySecurity,
    system: ko.alertCategorySystem,
  };
  const totalAlertCount =
    alerts.length +
    (connection === "unavailable" ? 1 : 0) +
    (overview?.security?.rebootRequired ? 1 : 0) +
    (overview?.security && overview.security.securityPendingCount > 0 ? 1 : 0) +
    (overview?.security && overview.security.fixableCveCount > 0 ? 1 : 0);

  const swapDetail =
    memory && memory.swapTotalBytes != null && memory.swapTotalBytes > 0
      ? `${ko.dashboardSwapLabel} ${formatCapacity(memory.swapUsedBytes ?? 0, "MB")} / ${formatCapacity(memory.swapTotalBytes, "MB")} MB`
      : null;
  const memDetail = memory
    ? [
        `/ ${formatCapacity(memory.totalBytes, "MB")} MB`,
        memory.cachedBytes != null ? `캐시 ${formatCapacity(memory.cachedBytes, "MB")} MB` : null,
        swapDetail,
      ]
        .filter(Boolean)
        .join(" · ")
    : undefined;

  const loadAvg = status?.loadAverage;
  const diskIO = status?.diskIO;
  const diskIOSummary =
    diskIO && diskIO.readBytesPerSecond != null && diskIO.writeBytesPerSecond != null
      ? `R ${formatNetworkRate(diskIO.readBytesPerSecond)} / W ${formatNetworkRate(diskIO.writeBytesPerSecond)} KB/s`
      : null;

  const primaryNic =
    status?.details?.network?.interfaces?.find((iface) => iface.up) ??
    status?.details?.network?.interfaces?.[0];

  return (
    <>
      <div className="page-heading sx-dashboard-heading">
        <div>
          <h1>{ko.dashboard}</h1>
          <p>{ko.dashboardDescription}</p>
        </div>
        {lastSample && (
          <span className="last-sample">
            {ko.lastUpdated} {timeFormatter.format(lastSample.timestamp)}
          </span>
        )}
      </div>

      {insecure && (
        <Alert variant="warning" className="mb-4">
          <CircleAlert size={17} aria-hidden="true" />
          <AlertTitle>{ko.httpTitle}</AlertTitle>
          <AlertDescription>{ko.httpWarning}</AlertDescription>
        </Alert>
      )}
      {overview?.security?.rebootRequired && (
        <Alert variant="warning" className="mb-4">
          <CircleAlert size={17} aria-hidden="true" />
          <AlertTitle>{ko.dashboardRebootAlertTitle}</AlertTitle>
          <AlertDescription>
            {overview.security.rebootPackages.length > 0 ? `${overview.security.rebootPackages.join(", ")} · ` : ""}
            <a className="underline underline-offset-3" href="#/maintenance/updates">
              {ko.dashboardSecurityGoUpdates}
            </a>
          </AlertDescription>
        </Alert>
      )}

      <div className="sx-widget-grid">
        {/* 1. System Info Split Card */}
        <div className="sx-widget-slot">
          <Card className="sx-widget-card sx-sysinfo-widget">
            <div className="sx-sysinfo-split">
              <div className="sx-sysinfo-left">
                <div className="sx-chassis-badge">
                  <img src={brandLogoUrl} alt={ko.product} className="sx-chassis-logo" />
                  <span className="sx-status-pill state-green">정상 가동</span>
                </div>
                <div className="sx-chassis-host">
                  <strong>{status?.hostname ?? ko.product}</strong>
                  {productVersion && <span className="sx-chassis-ver">{productVersion}</span>}
                </div>
                <div className="sx-chassis-actions">
                  <a href="#/maintenance/updates" className="sx-primary-cta">
                    {overview?.security && overview.security.securityPendingCount > 0
                      ? `보안 업데이트 (${overview.security.securityPendingCount})`
                      : "업데이트 확인"}
                  </a>
                </div>
              </div>

              <div className="sx-sysinfo-right">
                <div className="sx-widget-header">
                  <h2>{ko.systemInfo}</h2>
                  <a href="#/system/info" className="sx-widget-link" aria-label={ko.summaryDetailsLink}>
                    <span>{ko.summaryDetailsLink}</span>
                    <ExternalLink size={14} aria-hidden="true" />
                  </a>
                </div>
                <dl className="sx-kv-list">
                  <div className="sx-kv-item">
                    <dt>플랫폼 / CPU</dt>
                    <dd>{status?.details?.hardware?.cpuModel || (cpu ? `${cpu.cores}${ko.cpuCores}` : ko.pendingData)}</dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summarySystem}</dt>
                    <dd>{status ? `${status.operatingSystem} (${status.architecture})` : ko.pendingData}</dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summaryVersion}</dt>
                    <dd className="inline-copy-value">
                      <code>{productVersion || "0.2.0-dev"}</code>
                      {productVersion && <CopyButton value={productVersion} />}
                    </dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summaryUptime}</dt>
                    <dd>{formatUptime(status?.uptimeSeconds)}</dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summaryLoadAvg}</dt>
                    <dd className="sx-mono">
                      {loadAvg ? `${loadAvg.one.toFixed(2)} · ${loadAvg.five.toFixed(2)} · ${loadAvg.fifteen.toFixed(2)}` : "—"}
                    </dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summaryDiskIO}</dt>
                    <dd className="sx-mono">{diskIOSummary ?? "—"}</dd>
                  </div>
                  {serverIps.length > 0 && (
                    <div className="sx-kv-item">
                      <dt>{ko.dashboardServerAddresses}</dt>
                      <dd className="inline-copy-value">
                        <code>{serverIps.join(", ")}</code>
                        <CopyButton value={serverIps[0]} />
                        {overview?.services.mdns && (
                          <>
                            <span>·</span>
                            <code>satronix.local</code>
                            <CopyButton value="satronix.local" />
                          </>
                        )}
                      </dd>
                    </div>
                  )}
                </dl>
              </div>
            </div>
          </Card>
        </div>

        {/* 2. Storage Card */}
        <div className="sx-widget-slot">
          <Card className="sx-widget-card dashboard-panel">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                <HardDrive size={18} />
                {ko.storage}
              </CardTitle>
              <span className={`sx-status-pill ${storageHealthy ? "state-green" : "state-orange"}`}>
                <CheckCircle2 size={13} aria-hidden="true" />
                {storageHealthy ? "정상" : "점검 필요"}
              </span>
            </CardHeader>
            <CardPanel className="sx-storage-widget-body">
              <div className="sx-storage-top-grid">
                <RadialGauge
                  percent={poolUsedPct}
                  valueText={formatCapacity(rawCapacity, "GB")}
                  unitText="GB"
                  subText={ko.dataDiskCapacity}
                  color={poolUsedPct != null && poolUsedPct >= 85 ? "var(--sx-orange)" : "var(--sx-green)"}
                  size={122}
                />
                <div className="sx-storage-stats">
                  <div className="sx-kv-item">
                    <dt>{ko.mountedDataVolumes}</dt>
                    <dd>
                      {inventory
                        ? `${dataVolumeCount}${ko.itemCount}`
                        : storage?.state === "unavailable"
                          ? ko.storageUnavailable
                          : ko.storageLoading}
                    </dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>데이터 디스크</dt>
                    <dd>{inventory ? `${dataDrives.length}${ko.itemCount}` : "—"}</dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>RAID 배열</dt>
                    <dd>{inventory ? `${inventory.arrays.length}${ko.itemCount}${degradedArrays > 0 ? ` (저하 ${degradedArrays})` : ""}` : "—"}</dd>
                  </div>
                  {smartReports.length > 0 && (
                    <div className="storage-smart-pills">
                      <Badge variant="success">
                        {ko.dashboardSmartOk} {smartHealthyCount}
                      </Badge>
                      {smartWarnCount > 0 && (
                        <Badge variant="warning">
                          {ko.dashboardSmartWarn} {smartWarnCount}
                        </Badge>
                      )}
                    </div>
                  )}
                </div>
              </div>

              {dataVolumes.length > 0 && (
                <ul className="volume-mini-list">
                  {dataVolumes.slice(0, 4).map((vol) => {
                    const pct =
                      vol.sizeBytes && vol.usedBytes != null && vol.sizeBytes > 0
                        ? Math.max(0, Math.min(100, (100 * vol.usedBytes) / vol.sizeBytes))
                        : null;
                    return (
                      <li key={vol.device} className="volume-mini-item">
                        <div className="volume-mini-head">
                          <span>
                            <strong>{vol.label || vol.device}</strong> <code>{vol.filesystem || "—"}</code>
                          </span>
                          <span className="volume-mini-cap">
                            {vol.usedBytes != null ? `${formatStorageCapacity(vol.usedBytes)} / ` : ""}
                            {formatStorageCapacity(vol.sizeBytes)}
                          </span>
                        </div>
                        {pct != null && <Progress className="volume-mini-bar" value={pct} aria-label={vol.label || vol.device} />}
                      </li>
                    );
                  })}
                </ul>
              )}

              <div className="storage-shortcut-row">
                <a className="storage-dashboard-link" href="#/storage/disks">
                  {ko.manageStorage}
                </a>
                <div className="storage-shortcut-chips">
                  <a href="#/storage/disks">{ko.dashboardShortcutDisks}</a>
                  <a href="#/storage/volumes">{ko.dashboardShortcutVolumes}</a>
                  <a href="#/storage/raid">{ko.dashboardShortcutRaid}</a>
                </div>
              </div>
            </CardPanel>
          </Card>
        </div>

        {/* 3. CPU Card */}
        <div className="sx-widget-slot">
          <Card className="sx-widget-card dashboard-panel">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                <Cpu size={18} />
                {ko.cpu}
              </CardTitle>
              <span className="sx-widget-submodel">
                {status?.details?.hardware?.cpuModel || (cpu ? `${cpu.cores}${ko.cpuCores}` : "")}
              </span>
            </CardHeader>
            <CardPanel className="sx-telemetry-widget-body">
              <div className="sx-cpu-split">
                <RadialGauge
                  percent={cpu?.usagePercent}
                  valueText={formatNumber(cpu?.usagePercent)}
                  unitText="%"
                  subText="평균 사용률"
                  color="var(--sx-primary)"
                  size={124}
                />
                <dl className="sx-kv-list sx-kv-compact">
                  <div className="sx-kv-item">
                    <dt>코어 / 스레드</dt>
                    <dd>
                      {status?.details?.hardware?.physicalCores ?? cpu?.cores ?? "—"}코어 /{" "}
                      {status?.details?.hardware?.logicalThreads ?? cpu?.cores ?? "—"}스레드
                    </dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>클럭 속도</dt>
                    <dd>
                      {status?.details?.hardware?.cpuClockMHz != null
                        ? `${formatNumber(status.details.hardware.cpuClockMHz)} MHz`
                        : "—"}
                    </dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summaryCpuTemp}</dt>
                    <dd>{cpuTemp != null ? `${formatNumber(cpuTemp)} °C` : "—"}</dd>
                  </div>
                  <div className="sx-kv-item">
                    <dt>{ko.summaryLoadAvg}</dt>
                    <dd className="sx-mono">
                      {loadAvg ? `${loadAvg.one.toFixed(2)} · ${loadAvg.five.toFixed(2)} · ${loadAvg.fifteen.toFixed(2)}` : "—"}
                    </dd>
                  </div>
                </dl>
              </div>
              <div className="sx-embedded-chart">
                <LiveChart
                  title={ko.cpu}
                  unit="%"
                  series={[{ label: ko.cpu, color: "#0095D5", values: samples.map((sample) => sample.cpuPercent) }]}
                  timestamps={timestamps}
                  maximum={100}
                />
              </div>
            </CardPanel>
          </Card>
        </div>

        {/* 4. Memory Card */}
        <div className="sx-widget-slot">
          <Card className="sx-widget-card dashboard-panel">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                <MemoryStick size={18} />
                {ko.memory}
              </CardTitle>
              {memPercent != null && (
                <span className="sx-status-pill state-primary">{formatNumber(memPercent)}% 사용</span>
              )}
            </CardHeader>
            <CardPanel className="sx-telemetry-widget-body">
              <div className="sx-memory-split">
                <div className="sx-memory-hero">
                  <div className="metric-value sx-memory-big">
                    {formatCapacity(memory?.usedBytes, "MB")}
                    <span>MB</span>
                  </div>
                  <p className="metric-detail">{memDetail ?? ko.pendingData}</p>
                  <div className="sx-memory-legend">
                    <span>
                      <i style={{ background: "var(--sx-primary)" }} />
                      사용 중: <strong>{formatCapacity(memory?.usedBytes, "MB")} MB</strong>
                    </span>
                    {memory?.cachedBytes != null && (
                      <span>
                        <i style={{ background: "var(--sx-cyan)" }} />
                        캐시: <strong>{formatCapacity(memory.cachedBytes, "MB")} MB</strong>
                      </span>
                    )}
                    {memory?.availableBytes != null && (
                      <span>
                        <i style={{ background: "var(--alt-bg2)" }} />
                        가용: <strong>{formatCapacity(memory.availableBytes, "MB")} MB</strong>
                      </span>
                    )}
                    {swapDetail && (
                      <span>
                        <i style={{ background: "var(--sx-orange)" }} />
                        {swapDetail}
                      </span>
                    )}
                  </div>
                </div>
                {memory && memory.totalBytes > 0 && (
                  <MemoryDonut
                    usedBytes={memory.usedBytes}
                    cachedBytes={memory.cachedBytes ?? 0}
                    totalBytes={memory.totalBytes}
                  />
                )}
              </div>
              <div className="sx-embedded-chart">
                <LiveChart
                  title={ko.memory}
                  unit="MB"
                  series={[{ label: ko.memory, color: "#00d0d6", values: samples.map((sample) => sample.memoryMB) }]}
                  timestamps={timestamps}
                  maximum={memory ? memory.totalBytes / 1_000_000 : undefined}
                />
              </div>
            </CardPanel>
          </Card>
        </div>

        {/* 5. Network Card */}
        <div className="sx-widget-slot">
          <Card className="sx-widget-card dashboard-panel">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                <Network size={18} />
                {ko.network} · {primaryNic?.name || "인터페이스"}
              </CardTitle>
              <span className={`sx-status-pill ${primaryNic?.up !== false ? "state-green" : "state-orange"}`}>
                {primaryNic?.up !== false ? "연결됨" : "비활성"}
                {primaryNic?.speedMbps ? ` · ${primaryNic.speedMbps} Mbps` : ""}
              </span>
            </CardHeader>
            <CardPanel className="sx-telemetry-widget-body">
              <div className="sx-net-counters">
                <div className="sx-net-rate-box">
                  <span className="sx-net-rate-label">
                    <ArrowDownToLine size={15} style={{ color: "var(--sx-primary)" }} aria-hidden="true" />
                    {ko.networkRx}
                  </span>
                  <div className="metric-value">
                    {formatNetworkRate(network?.receiveBytesPerSecond)}
                    <span>KB/s</span>
                  </div>
                </div>
                <div className="sx-net-rate-box">
                  <span className="sx-net-rate-label">
                    <ArrowUpFromLine size={15} style={{ color: "var(--sx-green)" }} aria-hidden="true" />
                    {ko.networkTx}
                  </span>
                  <div className="metric-value">
                    {formatNetworkRate(network?.transmitBytesPerSecond)}
                    <span>KB/s</span>
                  </div>
                </div>
              </div>
              <div className="sx-embedded-chart">
                <LiveChart
                  title={ko.networkTraffic}
                  unit="KB/s"
                  series={[
                    { label: ko.receive, color: "#0095D5", values: samples.map((sample) => sample.receiveKB) },
                    { label: ko.transmit, color: "#71BF44", values: samples.map((sample) => sample.transmitKB) },
                  ]}
                  timestamps={timestamps}
                />
              </div>
            </CardPanel>
          </Card>
        </div>

        {/* 6. Services & Connected Clients Card */}
        <div className="sx-widget-slot">
          <Card className="sx-widget-card dashboard-panel">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                <Server size={18} />
                {ko.services} · {ko.dashboardConnectedClients}
              </CardTitle>
              <ServiceControlDialog onChanged={reloadOverview} onSessionExpired={onSessionExpired} />
            </CardHeader>
            <CardPanel className="grid gap-4">
              <ul className="service-list service-grid-2">
                {serviceRows.map(({ name, active, href }) => (
                  <li key={name}>
                    <a href={href} className="service-row-link">
                      <span className="service-row-name">
                        <i className={`service-status-dot${active ? " on" : ""}`} aria-hidden="true" />
                        <span>{name}</span>
                      </span>
                      <Badge variant={active ? "success" : "outline"}>
                        {active == null ? ko.pendingData : active ? ko.active : ko.inactive}
                      </Badge>
                    </a>
                  </li>
                ))}
              </ul>

              <div className="sx-clients-subpanel">
                <div className="sx-subpanel-head">
                  <strong>{ko.dashboardConnectedClients}</strong>
                  <Badge variant="outline">{clients.length}</Badge>
                </div>
                {clients.length ? (
                  <ul className="client-list">
                    {clients.map((client, idx) => (
                      <li key={`${client.protocol}-${client.ip}-${idx}`}>
                        <div className="client-main">
                          <Badge variant="outline">{protocolLabels[client.protocol] ?? client.protocol.toUpperCase()}</Badge>
                          <code>{client.ip}</code>
                        </div>
                        <span className="client-meta">
                          {client.user ? `${client.user}` : ""}
                          {client.lastSeen ? ` · ${timeFormatter.format(new Date(client.lastSeen))}` : ""}
                        </span>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="empty-copy">{overview ? ko.dashboardNoClients : ko.pendingData}</p>
                )}
              </div>
            </CardPanel>
          </Card>
        </div>

        {/* 7. Notifications Card */}
        <div className="sx-widget-slot sx-widget-span-full">
          <Card className="sx-widget-card dashboard-panel sx-widget-span-full">
            <CardHeader className="sx-widget-card-header">
              <CardTitle render={<h2 />}>
                <Bell size={18} />
                {ko.notifications}
              </CardTitle>
              <div className="flex items-center gap-2">
                {totalAlertCount > 0 && (
                  <Badge variant="warning">
                    {totalAlertCount}
                    {ko.itemCount}
                  </Badge>
                )}
                {onOpenAlertsDrawer && (
                  <Button type="button" variant="outline" size="sm" onClick={onOpenAlertsDrawer}>
                    알림 센터 열기
                  </Button>
                )}
              </div>
            </CardHeader>
            <CardPanel className="grid gap-3">
              {connection === "unavailable" && (
                <div className="dashboard-alert-item alert-severity-error">
                  <div className="dashboard-alert-head">
                    <Badge variant="error">{ko.alertSeverityError}</Badge>
                    <strong>{ko.connectionAlert}</strong>
                  </div>
                </div>
              )}
              {overview?.security &&
                (overview.security.securityPendingCount > 0 || overview.security.fixableCveCount > 0) && (
                  <div className="dashboard-security-alerts">
                    {overview.security.securityPendingCount > 0 && (
                      <p className="empty-copy">
                        {ko.dashboardSecurityUpdatesAlert} {overview.security.securityPendingCount}
                        {ko.itemCount} · <a href="#/maintenance/updates">{ko.dashboardSecurityGoUpdates}</a>
                      </p>
                    )}
                    {overview.security.fixableCveCount > 0 && (
                      <p className="empty-copy">
                        {ko.dashboardFixableCveAlert} {overview.security.fixableCveCount}
                        {ko.itemCount} · <a href="#/connectivity/security">{ko.dashboardSecurityGoAudit}</a>
                      </p>
                    )}
                  </div>
                )}
              {alerts.length > 0 ? (
                <ul className="dashboard-alert-list">
                  {alerts.map((item) => (
                    <li
                      className={`dashboard-alert-item alert-severity-${item.severity === "error" ? "error" : item.severity === "warning" ? "warning" : "info"}`}
                      key={item.id}
                    >
                      <div className="dashboard-alert-head">
                        <Badge
                          variant={item.severity === "error" ? "error" : item.severity === "warning" ? "warning" : "info"}
                        >
                          {item.severity === "error"
                            ? ko.alertSeverityError
                            : item.severity === "warning"
                              ? ko.alertSeverityWarning
                              : ko.alertSeverityInfo}
                        </Badge>
                        <Badge variant="outline">{categoryLabels[item.category] ?? item.category}</Badge>
                        <strong>{item.title}</strong>
                      </div>
                      {item.detail && <p className="dashboard-alert-detail">{item.detail}</p>}
                      {item.href && (
                        <a className="dashboard-alert-link" href={item.href}>
                          {ko.alertInspectAction} →
                        </a>
                      )}
                    </li>
                  ))}
                </ul>
              ) : (
                totalAlertCount === 0 && overview && <p className="empty-copy">{ko.alertsNoneOther}</p>
              )}
              <SmartAlerts smart={smart} drives={inventory?.drives} />
            </CardPanel>
          </Card>
        </div>

        {/* 8. Running Processes */}
        <div className="sx-widget-slot sx-widget-span-full">
          <ProcessMonitorPanel status={status} initialSnapshot={initialProcesses} onSessionExpired={onSessionExpired} />
        </div>
      </div>
    </>
  );
}
