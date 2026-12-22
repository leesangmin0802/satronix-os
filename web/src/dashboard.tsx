import { useEffect, useState } from "react";
import { Cpu, MemoryStick, ArrowDownToLine, ArrowUpFromLine, HardDrive, Bell, CircleAlert, Server, Network, type LucideIcon } from "lucide-react";
import { Progress } from "./components/ui/progress";
import { Badge } from "./components/ui/badge";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { formatCapacity } from "./capacity";
import { LiveChart } from "./live-chart";
import { ko } from "./messages";
import { connectionLabels, formatNetworkRate, formatNumber } from "./status-format";
import type { ConnectionState, ServerStatus, StatusSample } from "./server-status";
import type { StorageView } from "./storage";
import { SmartAlerts, type SmartView } from "./smart";
import type { ConnectedClient } from "./system-admin";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";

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
};

const protocolLabels: Record<string, string> = {
  web: ko.dashboardProtocolWeb,
  ssh: ko.dashboardProtocolSsh,
  smb: ko.dashboardProtocolSmb,
  sftp: ko.dashboardProtocolSftp,
};

function useDashboardOverview(enabled: boolean): DashboardOverview | null {
  const [overview, setOverview] = useState<DashboardOverview | null>(null);
  useEffect(() => {
    if (!enabled) return;
    let stopped = false;
    async function load() {
      try {
        const res = await fetch("/api/system/overview", { cache: "no-store", signal: AbortSignal.timeout(4000) });
        if (!res.ok) return;
        const data = (await res.json()) as DashboardOverview;
        if (!stopped && data?.services) setOverview(data);
      } catch {
        // Ignore transient background fetch error on dashboard overview.
      }
    }
    void load();
    const timer = setInterval(() => void load(), 5000);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [enabled]);
  return overview;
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

export function Dashboard({ insecure, connection = "pending", status = null, samples = [], storage, smart, overview: initialOverview }: {
  insecure: boolean;
  connection?: ConnectionState;
  status?: ServerStatus | null;
  samples?: StatusSample[];
  storage?: StorageView;
  smart?: SmartView;
  overview?: DashboardOverview | null;
}) {
  const fetchedOverview = useDashboardOverview(initialOverview === undefined);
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
  const dataVolumeCount = inventory?.volumes.filter((volume) => volume.role === "data").length ?? 0;

  const serviceRows = [
    { name: ko.smb, active: overview?.services.smb },
    { name: ko.firewallServiceSftp, active: overview?.services.sftp },
    { name: ko.webFiles, active: overview?.services.webFiles },
    { name: ko.docker, active: overview?.services.docker },
    { name: ko.dataBackup, active: overview?.services.backup },
    { name: ko.firewall, active: overview?.services.firewall },
    { name: ko.https, active: overview?.services.https },
    { name: ko.dashboardMdnsService, active: overview?.services.mdns },
    { name: ko.sshService, active: overview?.services.ssh },
  ];

  const clients = overview?.clients ?? [];
  const serverIps = status?.ipAddresses ?? [];

  return (
    <>
      <div className="page-heading">
        <div><h1>{ko.dashboard}</h1><p>{ko.dashboardDescription}</p></div>
        <div className="dashboard-status">
          {lastSample && <span className="last-sample">{ko.lastUpdated} {timeFormatter.format(lastSample.timestamp)}</span>}
          <Badge variant={connection === "connected" ? "success" : "secondary"} size="lg"><span className="status-dot" />{connectionLabels[connection]}</Badge>
        </div>
      </div>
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
        <Metric title={ko.memory} value={formatCapacity(memory?.usedBytes, "MB")} unit="MB" icon={MemoryStick} percent={percent} detail={memory ? `/ ${formatCapacity(memory.totalBytes, "MB")} MB` : undefined} />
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
          <p className="metric-detail">{ko.dataDiskCapacity}</p><div className="metric-value">{formatCapacity(rawCapacity, "GB")}<span>GB</span></div>
          <p className="empty-copy">{inventory ? `${ko.mountedDataVolumes} ${dataVolumeCount}${ko.itemCount}` : storage?.state === "unavailable" ? ko.storageUnavailable : ko.storageLoading}</p>
          <a className="storage-dashboard-link" href="#/storage/disks">{ko.manageStorage}</a>
        </CardPanel></Card>
        <Card className="dashboard-panel"><CardHeader><CardTitle render={<h2 />}><Server size={18} />{ko.services}</CardTitle></CardHeader><CardPanel>
          <ul className="service-list">{serviceRows.map(({ name, active }) => (
            <li key={name}>
              <span>{name}</span>
              <Badge variant={active ? "success" : "outline"}>{active == null ? ko.pendingData : active ? ko.active : ko.inactive}</Badge>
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
            <p className="client-server-ips">
              <span>{ko.dashboardServerAddresses}:</span> <code>{serverIps.join(", ")}</code>
              {overview?.services.mdns && <> · <code>satronix.local</code></>}
            </p>
          )}
        </CardPanel></Card>
        <Card className="dashboard-panel"><CardHeader><CardTitle render={<h2 />}><Bell size={18} />{ko.notifications}</CardTitle></CardHeader><CardPanel>
          {connection === "unavailable" && <p className="empty-copy">{ko.connectionAlert}</p>}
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
          <SmartAlerts smart={smart} drives={inventory?.drives}/>
        </CardPanel></Card>
      </div>
    </>
  );
}
