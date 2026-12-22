import { Progress } from "./components/ui/progress";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { useCallback, useEffect, useState, type ReactNode } from "react";
import { HardDrive, RefreshCw } from "lucide-react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { formatCapacity } from "./capacity";
import { ko } from "./messages";
import { VolumeCreation } from "./volume-jobs";
import { RaidManagement } from "./raid";
import { SmartBadge, SmartDialog, SmartSummary, reportFor, type SmartView } from "./smart";

export type StorageRole = "system" | "data" | "unknown";
export type Partition = { device: string; sizeBytes: number | null; filesystem: string; mountPoints: string[] };
export type Drive = {
  device: string; majorMinor: string; diskSequence: string; model: string; serial: string; wwn: string; transport: string;
  sizeBytes: number | null; role: StorageRole; readOnly: boolean; removable: boolean; inUse: boolean;
  partitionTable: string; filesystem: string; partitions: Partition[]; mountPoints: string[];
};
export type Volume = { device: string; label: string; filesystem: string; mountPoints: string[]; role: StorageRole; sizeBytes: number | null; usedBytes: number | null; availableBytes: number | null };
export type StorageArray = {
  device: string; level: string; sizeBytes: number | null; members: string[];
  filesystemUuid?: string; role?: StorageRole; state?: string; syncAction?: string; degraded?: number;
  expectedMembers?: number; progress?: number; componentBytes?: number;
  memberStates?: { device: string; state: string; slot?: number }[];
};
export type StorageInventory = { drives: Drive[]; volumes: Volume[]; arrays: StorageArray[]; systemIdentified: boolean };
export type StorageView = { state: "pending" | "ready" | "unavailable"; inventory: StorageInventory | null; refresh: () => void };

export function useStorageInventory(page: string | null, onSessionExpired: () => void): StorageView {
  const [inventory, setInventory] = useState<StorageInventory | null>(null);
  const [state, setState] = useState<StorageView["state"]>("pending");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (page == null) return;
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 5000);
    let stopped = false;
    setState("pending");
    async function load() {
      try {
        const response = await fetch("/api/storage", { cache: "no-store", signal: controller.signal });
        if (response.status === 401 || response.status === 403) {
          if (!stopped) onSessionExpired();
          return;
        }
        if (!response.ok || !response.headers.get("content-type")?.includes("application/json")) throw new Error("Storage inventory unavailable");
        const data: StorageInventory = await response.json();
        if (!data || !Array.isArray(data.drives) || !Array.isArray(data.volumes) || !Array.isArray(data.arrays) || typeof data.systemIdentified !== "boolean") throw new Error("Invalid storage inventory");
        if (!stopped) { setInventory(data); setState("ready"); }
      } catch {
        if (!stopped) { setInventory(null); setState("unavailable"); }
      } finally { clearTimeout(timeout); }
    }
    void load();
    return () => { stopped = true; controller.abort(); clearTimeout(timeout); };
  }, [page, attempt, onSessionExpired]);
  const refresh = useCallback(() => setAttempt((value) => value + 1), []);
  return { state, inventory, refresh };
}

function RoleBadge({ role, volume = false }: { role: StorageRole; volume?: boolean }) {
  const label = role === "system" ? (volume ? ko.systemVolume : ko.systemDisk) : role === "data" ? (volume ? ko.dataVolume : ko.dataDisk) : ko.unknownDisk;
  return <Badge variant={role === "system" ? "info" : role === "data" ? "outline" : "warning"}>{label}</Badge>;
}

const gb = (bytes: number | null) => formatCapacity(bytes, "GB");
function MountList({ mounts }: { mounts: string[] }) {
  return mounts.length ? <div className="storage-mount-list">{mounts.map((mount) => <span key={mount}>{mount}</span>)}</div> : "—";
}

function RefreshStorage({ storage }: { storage: StorageView }) {
  return <Button size="lg" variant="outline" loading={storage.state === "pending"} onClick={storage.refresh}><RefreshCw size={16} />{ko.refreshStorage}</Button>;
}

function StorageCard({ title, children }: { title: string; children: ReactNode }) {
  return <Card className="info-card storage-card"><CardHeader><CardTitle render={<h2 />}>{title}</CardTitle></CardHeader><CardPanel>{children}</CardPanel></Card>;
}

type TableRow = { key: string; cells: ReactNode[] };
function StorageTable({ columns, rows, empty }: { columns: string[]; rows: TableRow[]; empty: string }) {
  return <div className="table-scroll"><Table variant="card" className="data-table storage-table"><TableHeader><TableRow>{columns.map((column) => <TableHead key={column} scope="col">{column}</TableHead>)}</TableRow></TableHeader><TableBody>
    {rows.length ? rows.map(({ key, cells }) => <TableRow key={key}>{cells.map((cell, index) => <TableCell key={columns[index]}>{cell}</TableCell>)}</TableRow>) : <TableRow><TableCell className="table-empty" colSpan={columns.length}>{empty}</TableCell></TableRow>}
  </TableBody></Table></div>;
}

function DeviceName({ drive }: { drive: Drive }) {
  return <div className="storage-device"><HardDrive size={18} aria-hidden="true" /><div><strong>{drive.device}</strong><small>{drive.majorMinor}</small></div></div>;
}

function DriveTable({ drives, smart }: { drives: Drive[]; smart?: SmartView }) {
  return <StorageTable columns={[ko.driveId, ko.diskRole, ko.driveSizeGB, ko.model, ko.partitionCount, ko.status, ko.smartTitle, ko.temperature, ko.smartDetail]} empty={ko.noDrives} rows={drives.map((drive) => ({ key: drive.device, cells: [
    <DeviceName drive={drive} />,
    <RoleBadge role={drive.role} />,
    gb(drive.sizeBytes),
    <div className="storage-cell-stack"><strong>{drive.model || ko.unavailable}</strong>{drive.transport && <small>{drive.transport.toUpperCase()}</small>}{drive.serial && <small>{ko.serialNumber} {drive.serial}</small>}</div>,
    <div className="storage-cell-stack"><span>{drive.partitions.length}{ko.itemCount}</span>{drive.partitionTable && <small>{drive.partitionTable.toUpperCase()}</small>}{drive.filesystem && <small>{drive.filesystem}</small>}</div>,
    <div className="storage-cell-stack"><span>{drive.inUse ? ko.diskInUse : ko.diskUnmounted}</span>{drive.readOnly && <Badge variant="warning">{ko.diskReadOnly}</Badge>}{drive.role === "system" && <small>{ko.systemProtected}</small>}</div>,
    <SmartBadge report={reportFor(smart,drive)} failed={smart?.failed}/>,
    <span className="storage-muted">{reportFor(smart,drive)?.temperatureC == null || smart?.failed ? "—" : `${reportFor(smart,drive)?.temperatureC} °C`}</span>,
    <SmartDialog drive={drive} smart={smart}/>,
  ] }))} />;
}

function PartitionTable({ drives }: { drives: Drive[] }) {
  const rows = drives.flatMap((drive) => drive.partitions.map((partition) => ({ key: `${drive.device}:${partition.device}`, cells: [partition.device, <RoleBadge role={drive.role} />, gb(partition.sizeBytes), drive.device, partition.filesystem || "—", <MountList mounts={partition.mountPoints} />] })));
  return <StorageTable columns={[ko.partition, ko.diskRole, ko.capacityGB, ko.driveId, ko.filesystem, ko.mountPoint]} rows={rows} empty={ko.noPartitions} />;
}

function VolumeTable({ volumes }: { volumes: Volume[] }) {
  return <StorageTable columns={[ko.volumeDevice, ko.volumeRole, ko.capacityGB, ko.usageGB, ko.filesystem, ko.mountPoint]} empty={ko.noVolumes} rows={volumes.map((volume) => ({ key: volume.device, cells: [
    <div className="storage-cell-stack"><strong>{volume.label || volume.device}</strong>{volume.label && <small>{volume.device}</small>}</div>, <RoleBadge role={volume.role} volume />, gb(volume.sizeBytes),
    <div className="storage-cell-stack"><strong>{gb(volume.usedBytes)}</strong>{volume.sizeBytes != null && volume.sizeBytes > 0 && volume.usedBytes != null && <Progress className="metric-track storage-usage" value={Math.min(100, Math.max(0, volume.usedBytes / volume.sizeBytes * 100))} aria-label={`${ko.usageGB} ${gb(volume.usedBytes)}`}/>}</div>,
    volume.filesystem || "—", <MountList mounts={volume.mountPoints} />,
  ] }))} />;
}

function InventoryNotice({ storage }: { storage: StorageView }) {
  if (storage.state === "pending" && !storage.inventory) return <StorageCard title={ko.storage}><p className="storage-message" role="status">{ko.storageLoading}</p></StorageCard>;
  if (storage.state === "unavailable" || !storage.inventory) return <StorageCard title={ko.storage}><div className="storage-message" role="status"><p>{ko.storageUnavailable}</p><Button variant="outline" onClick={storage.refresh}>{ko.retry}</Button></div></StorageCard>;
  if (!storage.inventory.systemIdentified) return <Alert variant="warning" role="status"><AlertTitle>{ko.storageUncertain}</AlertTitle><AlertDescription>{ko.storageUncertainDescription}</AlertDescription></Alert>;
  return null;
}

export function StorageOverview({ storage, smart }: { storage: StorageView; smart?: SmartView }) {
  return <div className="info-stack">
    <div className="storage-toolbar"><RefreshStorage storage={storage} /></div>
    <InventoryNotice storage={storage} />
    {storage.inventory && <><StorageCard title={ko.volumes}><VolumeTable volumes={storage.inventory.volumes} /></StorageCard><StorageCard title={ko.drives}><DriveTable drives={storage.inventory.drives} smart={smart} /></StorageCard></>}
  </div>;
}

export type StoragePageName = "disks" | "volumes" | "raid";
const pageText = {
  disks: { title: ko.diskManagement, description: ko.diskManagementDescription },
  volumes: { title: ko.volumeManagement, description: ko.volumeManagementDescription },
  raid: { title: ko.raidManagement, description: ko.raidManagementDescription },
};

export function StoragePage({ page, storage, smart }: { page: StoragePageName; storage: StorageView; smart?: SmartView }) {
  const { title, description } = pageText[page];
  const inventory = storage.inventory;
  return <>
    <div className="page-heading"><div><h1>{title}</h1><p>{description}</p></div><RefreshStorage storage={storage} /></div>
    <div className="info-stack">
      <InventoryNotice storage={storage} />
      {inventory && page === "disks" && <>
        <div className="storage-summary">
          <span><strong>{inventory.drives.length}</strong> {ko.driveCount}</span>
          <span><RoleBadge role="system" /> <strong>{inventory.drives.filter((drive) => drive.role === "system").length}</strong></span>
          <span><RoleBadge role="data" /> <strong>{inventory.drives.filter((drive) => drive.role === "data").length}</strong></span>
          {inventory.drives.some((drive) => drive.role === "unknown") && <span><RoleBadge role="unknown" /> <strong>{inventory.drives.filter((drive) => drive.role === "unknown").length}</strong></span>}
        </div>
        <SmartSummary drives={inventory.drives} smart={smart}/><StorageCard title={ko.drives}><DriveTable drives={inventory.drives} smart={smart} /><p className="empty-copy">{ko.diskManagementNote}</p></StorageCard>
        <StorageCard title={ko.partitions}><PartitionTable drives={inventory.drives} /></StorageCard>
      </>}
      {inventory && page === "volumes" && <StorageCard title={ko.volumes}><VolumeTable volumes={inventory.volumes} /><VolumeCreation storage={storage} /></StorageCard>}
      {inventory && page === "raid" && <RaidManagement storage={storage} />}
    </div>
  </>;
}
