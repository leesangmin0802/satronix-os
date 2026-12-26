import { useCallback, useEffect, useState } from "react";
import { Cpu, MemoryStick, ArrowDownToLine, ArrowUpFromLine, HardDrive, Bell, CircleAlert, Server, Network, Search, Thermometer, Clock, Gauge, type LucideIcon } from "lucide-react";
import { Progress } from "./components/ui/progress";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { formatCapacity, formatStorageCapacity } from "./capacity";
import { LogoutButton, type AdminActions } from "./auth";
import { LiveChart } from "./live-chart";
import { ko } from "./messages";
import { connectionLabels, formatNetworkRate, formatNumber, formatUptime } from "./status-format";
import type { ConnectionState, ServerStatus, StatusSample } from "./server-status";
import type { StorageView } from "./storage";
import { SmartAlerts, type SmartView } from "./smart";
import type { ConnectedClient } from "./system-admin";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { ThemeToggle } from "./theme";
import { CopyButton } from "./ui-helpers";
import { ProcessMonitorPanel, type ProcessSnapshot } from "./processes";
import { PowerDialog, ServiceControlDialog } from "./system-controls";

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

function Metric({ title, value, unit, icon: Icon, detail, percent }: {
  title: string; value: string; unit: string; icon: LucideIcon; detail?: string; percent?: number | null;
}) {
  return (
    <Card className="metric-card">
      <CardPanel className="metric-panel">
        <div className="metric-heading"><h2>{title}</h2><span className="metric-icon"><Icon size={19} strokeWidth={1.75} aria-hidden="true" /></span></div>
        <div className="metric-value">{value}<span>{unit}</span></div>
        {percent != null && <Progress className="metric-track" value={Math.max(0, Math.min(percent, 100))} aria-label={title}/>}
        <p className="metric-detail">{detail ?? (value === "—" ? ko.pendingData : ko.live)}</p>
      </CardPanel>
    </Card>
  );
}

const timeFormatter = new Intl.DateTimeFormat("ko-KR", { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });

export function Dashboard({
  insecure,
  connection = "pending",
  status = null,
  samples = [],
  storage,
  smart,
  overview: initialOverview,
  processes: initialProcesses,
  onLogout,
  onOpenCommandPalette,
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
  onLogout?: AdminActions["onLogout"];
  onOpenCommandPalette?: () => void;
  onSessionExpired?: () => void;
}) {
  const { overview: fetchedOverview, reload: reloadOverview } = useDashboardOverview(initialOverview === undefined);
  const overview = initialOverview !== undefined ? initialOverview : fetchedOverview;
  const cpu = status?.cpu;
  const memory = status?.memory;
  const network = status?.network;
  const percent = memory && memory.totalBytes > 0 ? 100 * memory.usedBytes / memory.totalBytes : null;
  const timestamps = samples.map((sample) => sample.timestamp);
  const lastSample = samples.at(-1);
  const inventory = storage?.inventory;
  const dataDrives = inventory?.drives.filter((drive) => drive.role === "data") ?? [];
  const rawCapacity = inventory?.systemIdentified && dataDrives.every((drive) => drive.sizeBytes != null) && (dataDrives.length > 0 || !inventory.drives.some((drive) => drive.role === "unknown"))
    ? dataDrives.reduce((total, drive) => total + (drive.sizeBytes ?? 0), 0) : null;
  const dataVolumes = inventory?.volumes.filter((volume) => volume.role === "data") ?? [];
  const dataVolumeCount = dataVolumes.length;
  const smartReports = smart?.snapshot?.reports ?? [];
  const smartHealthyCount = smartReports.filter((r) => r.state === "healthy").length;
  const smartWarnCount = smartReports.filter((r) => r.state === "warning" || r.state === "failing").length;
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

  return (
    <>
      <div className="page-heading">
        <div><h1>{ko.dashboard}</h1><p>{ko.dashboardDescription}</p></div>
        <div className="dashboard-status">
          {lastSample && <span className="last-sample">{ko.lastUpdated} {timeFormatter.format(lastSample.timestamp)}</span>}
          <Badge variant={connection === "connected" ? "success" : "secondary"} size="lg"><span className="status-dot" />{connectionLabels[connection]}</Badge>
          {onOpenCommandPalette && (
            <Button type="button" variant="outline" size="sm" className="cmd-trigger-btn" onClick={onOpenCommandPalette}>
              <Search size={14} aria-hidden="true" />
              <span>{ko.cmdButton}</span>
              <kbd className="cmd-kbd">⌘K</kbd>
            </Button>
          )}
          <ThemeToggle compact />
          <PowerDialog onSessionExpired={onSessionExpired} />
          {onLogout && <LogoutButton size="sm" onLogout={onLogout} />}
        </div>
      </div>
      {status && (
        <section className="system-summary-strip" aria-label={ko.systemInfo}>
          <div className="summary-cell">
            <span className="summary-label">{ko.summarySystem}</span>
            <strong className="summary-value">
              {status.hostname}
              {productVersion && <Badge variant="outline" className="summary-version">{productVersion}</Badge>}
            </strong>
            <span className="summary-sub">{status.operatingSystem} · {status.architecture}</span>
          </div>
          <div className="summary-cell">
            <span className="summary-label"><Clock size={12} aria-hidden="true" />{ko.summaryUptime}</span>
            <strong className="summary-value">{formatUptime(status.uptimeSeconds)}</strong>
            <span className="summary-sub">{status.details?.hardware?.cpuModel || `${status.cpu.cores}${ko.cpuCores}`}</span>
          </div>
          <div className="summary-cell">
            <span className="summary-label"><Thermometer size={12} aria-hidden="true" />{ko.summaryCpuTemp}</span>
            <strong className="summary-value">{cpuTemp != null ? `${formatNumber(cpuTemp)} °C` : "—"}</strong>
            <span className="summary-sub">{smartReports.length > 0 ? `${ko.dashboardSmartOk} ${smartHealthyCount}${smartWarnCount > 0 ? ` · ${ko.dashboardSmartWarn} ${smartWarnCount}` : ""}` : `${status.cpu.cores}${ko.cpuCores}`}</span>
          </div>
          <div className="summary-cell">
            <span className="summary-label"><Gauge size={12} aria-hidden="true" />{ko.summaryLoadAvg}</span>
            <strong className="summary-value">
              {loadAvg ? `${loadAvg.one.toFixed(2)} · ${loadAvg.five.toFixed(2)} · ${loadAvg.fifteen.toFixed(2)}` : "—"}
            </strong>
            <span className="summary-sub">{diskIOSummary ? `${ko.summaryDiskIO} ${diskIOSummary}` : `${ko.summaryDiskIO} —`}</span>
          </div>
          <div className="summary-cell summary-cell-action">
            <a className="summary-detail-link" href="#/system/info">{ko.summaryDetailsLink} →</a>
          </div>
        </section>
      )}
      {insecure && <Alert variant="warning" className="mb-5"><CircleAlert size={17} aria-hidden="true"/><AlertTitle>{ko.httpTitle}</AlertTitle><AlertDescription>{ko.httpWarning}</AlertDescription></Alert>}
      {overview?.security?.rebootRequired && (
        <Alert variant="warning" className="mb-5">
          <CircleAlert size={17} aria-hidden="true" />
          <AlertTitle>{ko.dashboardRebootAlertTitle}</AlertTitle>
          <AlertDescription>
            {overview.security.rebootPackages.length > 0 ? `${overview.security.rebootPackages.join(", ")} · ` : ""}
            <a className="underline underline-offset-3" href="#/maintenance/updates">{ko.dashboardSecurityGoUpdates}</a>
          </AlertDescription>
        </Alert>
      )}
      <section className="metrics" aria-label={ko.dashboard}>
        <Metric title={ko.cpu} value={formatNumber(cpu?.usagePercent)} unit="%" icon={Cpu} percent={cpu?.usagePercent} detail={cpu ? `${cpu.cores}${ko.cpuCores}` : undefined} />
        <Card className="metric-card">
          <CardPanel className="metric-panel">
            <div className="metric-heading"><h2>{ko.memory}</h2><span className="metric-icon"><MemoryStick size={19} strokeWidth={1.75} aria-hidden="true" /></span></div>
            <div className="metric-value">{formatCapacity(memory?.usedBytes, "MB")}<span>MB</span></div>
            {percent != null && <Progress className="metric-track" value={Math.max(0, Math.min(percent, 100))} aria-label={ko.memory} />}
            <div className="metric-footer">
              <p className="metric-detail">{memDetail ?? ko.pendingData}</p>
            </div>
          </CardPanel>
        </Card>
        <Metric title={ko.networkRx} value={formatNetworkRate(network?.receiveBytesPerSecond)} unit="KB/s" icon={ArrowDownToLine} />
        <Metric title={ko.networkTx} value={formatNetworkRate(network?.transmitBytesPerSecond)} unit="KB/s" icon={ArrowUpFromLine} />
      </section>
      <section className="chart-grid" aria-label={ko.live}>
        <LiveChart title={ko.cpu} unit="%" series={[{ label: ko.cpu, color: "#6366f1", values: samples.map((sample) => sample.cpuPercent) }]} timestamps={timestamps} maximum={100} />
        <LiveChart title={ko.memory} unit="MB" series={[{ label: ko.memory, color: "#0891b2", values: samples.map((sample) => sample.memoryMB) }]} timestamps={timestamps} maximum={memory ? memory.totalBytes / 1_000_000 : undefined} />
        <div className="network-chart"><LiveChart title={ko.networkTraffic} unit="KB/s" series={[
          { label: ko.receive, color: "#6366f1", values: samples.map((sample) => sample.receiveKB) },
          { label: ko.transmit, color: "#0d9488", values: samples.map((sample) => sample.transmitKB) },
        ]} timestamps={timestamps} /></div>
      </section>
      <div className="dashboard-bottom">
        <Card className="dashboard-panel"><CardHeader><CardTitle render={<h2 />}><HardDrive size={18} />{ko.storage}</CardTitle></CardHeader><CardPanel>
          <div className="storage-panel-top">
            <div>
              <p className="metric-detail">{ko.dataDiskCapacity}</p>
              <div className="metric-value">{formatCapacity(rawCapacity, "GB")}<span>GB</span></div>
            </div>
            {smartReports.length > 0 && (
              <div className="storage-smart-pills">
                <Badge variant="success">{ko.dashboardSmartOk} {smartHealthyCount}</Badge>
                {smartWarnCount > 0 && <Badge variant="warning">{ko.dashboardSmartWarn} {smartWarnCount}</Badge>}
              </div>
            )}
          </div>
          <p className="empty-copy">{inventory ? `${ko.mountedDataVolumes} ${dataVolumeCount}${ko.itemCount}` : storage?.state === "unavailable" ? ko.storageUnavailable : ko.storageLoading}</p>
          {dataVolumes.length > 0 && (
            <ul className="volume-mini-list">
              {dataVolumes.slice(0, 4).map((vol) => {
                const pct = vol.sizeBytes && vol.usedBytes != null && vol.sizeBytes > 0 ? Math.max(0, Math.min(100, (100 * vol.usedBytes) / vol.sizeBytes)) : null;
                return (
                  <li key={vol.device} className="volume-mini-item">
                    <div className="volume-mini-head">
                      <span><strong>{vol.label || vol.device}</strong> <code>{vol.filesystem || "—"}</code></span>
                      <span className="volume-mini-cap">{vol.usedBytes != null ? `${formatStorageCapacity(vol.usedBytes)} / ` : ""}{formatStorageCapacity(vol.sizeBytes)}</span>
                    </div>
                    {pct != null && <Progress className="volume-mini-bar" value={pct} aria-label={vol.label || vol.device} />}
                  </li>
                );
              })}
            </ul>
          )}
          <div className="storage-shortcut-row">
            <a className="storage-dashboard-link" href="#/storage/disks">{ko.manageStorage}</a>
            <div className="storage-shortcut-chips">
              <a href="#/storage/disks">{ko.dashboardShortcutDisks}</a>
              <a href="#/storage/volumes">{ko.dashboardShortcutVolumes}</a>
              <a href="#/storage/raid">{ko.dashboardShortcutRaid}</a>
            </div>
          </div>
        </CardPanel></Card>
        <Card className="dashboard-panel"><CardHeader className="flex-row items-center justify-between gap-2"><CardTitle render={<h2 />}><Server size={18} />{ko.services}</CardTitle><ServiceControlDialog onChanged={reloadOverview} onSessionExpired={onSessionExpired} /></CardHeader><CardPanel>
          <ul className="service-list service-grid-2">{serviceRows.map(({ name, active, href }) => (
            <li key={name}>
              <a href={href} className="service-row-link">
                <span className="service-row-name">
                  <i className={`service-status-dot${active ? " on" : ""}`} aria-hidden="true" />
                  <span>{name}</span>
                </span>
                <Badge variant={active ? "success" : "outline"}>{active == null ? ko.pendingData : active ? ko.active : ko.inactive}</Badge>
              </a>
            </li>
          ))}</ul>
        </CardPanel></Card>
        <Card className="dashboard-panel"><CardHeader><CardTitle render={<h2 />}><Network size={18} />{ko.dashboardConnectedClients}</CardTitle></CardHeader><CardPanel>
          {clients.length ? (
            <ul className="client-list">{clients.map((client, idx) => (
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
            ))}</ul>
          ) : (
            <p className="empty-copy">{overview ? ko.dashboardNoClients : ko.pendingData}</p>
          )}
          {serverIps.length > 0 && (
            <p className="client-server-ips inline-copy-value">
              <span>{ko.dashboardServerAddresses}:</span> <code>{serverIps.join(", ")}</code>
              <CopyButton value={serverIps[0]} />
              {overview?.services.mdns && (
                <>
                  <span>·</span>
                  <code>satronix.local</code>
                  <CopyButton value="satronix.local" />
                </>
              )}
            </p>
          )}
        </CardPanel></Card>
        <Card className="dashboard-panel">
          <CardHeader className="flex-row items-center justify-between gap-2">
            <CardTitle render={<h2 />}><Bell size={18} />{ko.notifications}</CardTitle>
            {totalAlertCount > 0 && <Badge variant="warning">{totalAlertCount}{ko.itemCount}</Badge>}
          </CardHeader>
          <CardPanel className="grid gap-3">
            {connection === "unavailable" && (
              <div className="dashboard-alert-item">
                <div className="dashboard-alert-head">
                  <Badge variant="error">{ko.alertSeverityError}</Badge>
                  <strong>{ko.connectionAlert}</strong>
                </div>
              </div>
            )}
            {overview?.security && (overview.security.securityPendingCount > 0 || overview.security.fixableCveCount > 0) && (
              <div className="dashboard-security-alerts">
                {overview.security.securityPendingCount > 0 && (
                  <p className="empty-copy">
                    {ko.dashboardSecurityUpdatesAlert} {overview.security.securityPendingCount}{ko.itemCount} · <a href="#/maintenance/updates">{ko.dashboardSecurityGoUpdates}</a>
                  </p>
                )}
                {overview.security.fixableCveCount > 0 && (
                  <p className="empty-copy">
                    {ko.dashboardFixableCveAlert} {overview.security.fixableCveCount}{ko.itemCount} · <a href="#/connectivity/security">{ko.dashboardSecurityGoAudit}</a>
                  </p>
                )}
              </div>
            )}
            {alerts.length > 0 ? (
              <ul className="dashboard-alert-list">
                {alerts.map((item) => (
                  <li className={`dashboard-alert-item alert-severity-${item.severity === "error" ? "error" : item.severity === "warning" ? "warning" : "info"}`} key={item.id}>
                    <div className="dashboard-alert-head">
                      <Badge variant={item.severity === "error" ? "error" : item.severity === "warning" ? "warning" : "info"}>
                        {item.severity === "error" ? ko.alertSeverityError : item.severity === "warning" ? ko.alertSeverityWarning : ko.alertSeverityInfo}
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
        <ProcessMonitorPanel status={status} initialSnapshot={initialProcesses} onSessionExpired={onSessionExpired} />
      </div>
    </>
  );
}
