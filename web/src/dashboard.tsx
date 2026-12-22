import { Cpu, MemoryStick, ArrowDownToLine, ArrowUpFromLine, HardDrive, Bell, CircleAlert, Server, type LucideIcon } from "lucide-react";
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
import { useSharing } from "./sharing";
import { useDockerStatus } from "./docker";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";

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

export function Dashboard({ insecure, connection = "pending", status = null, samples = [], storage, smart }: {
  insecure: boolean;
  connection?: ConnectionState;
  status?: ServerStatus | null;
  samples?: StatusSample[];
  storage?: StorageView;
  smart?: SmartView;
}) {
  const { data: sharing } = useSharing(true);
  const { snapshot: docker } = useDockerStatus(true);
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
          <ul className="service-list">{[ko.smb, ko.docker, ko.webFiles, ko.dataBackup].map((name) => <li key={name}><span>{name}</span><Badge variant={name===ko.smb&&sharing?.active||name===ko.docker&&docker?.available?"success":"outline"}>{name===ko.smb&&sharing?(sharing.active?ko.active:ko.inactive):name===ko.docker&&docker?(docker.available?ko.active:ko.inactive):ko.pendingData}</Badge></li>)}</ul>
        </CardPanel></Card>
        <Card className="dashboard-panel"><CardHeader><CardTitle render={<h2 />}><Bell size={18} />{ko.notifications}</CardTitle></CardHeader><CardPanel>
          {connection === "unavailable" && <p className="empty-copy">{ko.connectionAlert}</p>}<SmartAlerts smart={smart} drives={inventory?.drives}/>
        </CardPanel></Card>
      </div>
    </>
  );
}
