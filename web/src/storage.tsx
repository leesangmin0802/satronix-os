import { Progress } from "./components/ui/progress";
import { SectionNav } from "./section-nav";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { AlertTriangle, HardDrive, RefreshCw, ShieldCheck, Trash2 } from "lucide-react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPanel, DialogPopup, DialogTitle, DialogTrigger } from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { formatCapacity, formatStorageCapacity } from "./capacity";
import { ko } from "./messages";
import { failureText, VolumeCreation } from "./volume-jobs";
import { RaidManagement } from "./raid";
import { SmartBadge, SmartPanel, SmartSummary, reportFor, type SmartView } from "./smart";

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
const autoSize = (bytes: number | null | undefined) => formatStorageCapacity(bytes);
function MountList({ mounts }: { mounts: string[] }) {
  return mounts.length ? <div className="storage-mount-list">{mounts.map((mount) => <span key={mount}>{mount}</span>)}</div> : "—";
}

function RefreshStorage({ storage }: { storage: StorageView }) {
  return <Button variant="outline" loading={storage.state === "pending"} onClick={storage.refresh}><RefreshCw size={15} />{ko.refreshStorage}</Button>;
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

function DetailRows({ rows }: { rows: { label: string; value: ReactNode }[] }) {
  return <dl className="info-rows">{rows.map(({ label, value }) => <div className="info-row" key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>;
}

function DiskManageDialog({ drive, smart, onRefresh }: { drive: Drive; smart?: SmartView; onRefresh?: () => void }) {
  const [open, setOpen] = useState(false);
  const [confirmPath, setConfirmPath] = useState("");
  const [wiping, setWiping] = useState(false);
  const [wipeError, setWipeError] = useState("");
  const [wipeSuccess, setWipeSuccess] = useState(false);
  const report = reportFor(smart, drive);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next) {
      setConfirmPath("");
      setWipeError("");
      setWipeSuccess(false);
      smart?.refresh();
    }
  }

  const wipeBlocked =
    drive.role !== "data" ? ko.diskWipeBlockedSystem :
    drive.readOnly ? ko.diskWipeBlockedReadOnly :
    drive.inUse || drive.mountPoints.length > 0 ? ko.diskWipeBlockedInUse :
    "";

  async function submitWipe(event: FormEvent) {
    event.preventDefault();
    if (wiping || wipeBlocked || confirmPath !== drive.device) return;
    setWiping(true);
    setWipeError("");
    setWipeSuccess(false);
    try {
      const response = await fetch("/api/storage/disks/wipe", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({
          disk: {
            device: drive.device,
            majorMinor: drive.majorMinor,
            diskSequence: drive.diskSequence,
            sizeBytes: drive.sizeBytes ?? 0,
            serial: drive.serial,
            wwn: drive.wwn,
          },
          confirmation: confirmPath,
        }),
        signal: AbortSignal.timeout(20000),
      });
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(failureText(data.code));
      }
      setConfirmPath("");
      setWipeSuccess(true);
      onRefresh?.();
    } catch (error) {
      setWipeError(error instanceof Error ? error.message : ko.volumeOperationUnavailable);
    } finally {
      setWiping(false);
    }
  }

  return <Dialog open={open} onOpenChange={handleOpenChange}>
    <DialogTrigger render={<Button variant="outline" size="sm" />}>{ko.manageAction}</DialogTrigger>
    <DialogPopup className="max-w-2xl">
      <DialogHeader>
        <DialogTitle>{drive.device} · {ko.diskManagement}</DialogTitle>
        <DialogDescription>{drive.model || drive.transport || drive.majorMinor} · {gb(drive.sizeBytes)}</DialogDescription>
      </DialogHeader>
      <DialogPanel>
        <Tabs defaultValue="overview">
          <TabsList variant="underline">
            <TabsTab value="overview">{ko.diskTabOverview}</TabsTab>
            <TabsTab value="smart">{ko.diskTabSmart}</TabsTab>
            <TabsTab value="wipe">{ko.diskTabWipe}</TabsTab>
          </TabsList>
          <TabsPanel value="overview">
            <div className="info-stack">
              <DetailRows rows={[
                { label: ko.driveId, value: <><code>{drive.device}</code> ({drive.majorMinor})</> },
                { label: ko.diskRole, value: <RoleBadge role={drive.role} /> },
                { label: ko.driveSizeGB, value: gb(drive.sizeBytes) },
                { label: ko.model, value: drive.model || ko.unavailable },
                { label: ko.serialNumber, value: drive.serial || "—" },
                { label: ko.externalDeviceTransport, value: drive.transport ? drive.transport.toUpperCase() : "—" },
                { label: ko.filesystem, value: drive.filesystem || drive.partitionTable?.toUpperCase() || "—" },
                { label: ko.status, value: `${drive.inUse ? ko.diskInUse : ko.diskUnmounted}${drive.readOnly ? ` · ${ko.diskReadOnly}` : ""}` },
                { label: ko.smartTitle, value: <SmartBadge report={report} failed={smart?.failed} /> },
              ]} />
              {drive.partitions.length ? (
                <StorageTable
                  columns={[ko.partition, ko.capacityGB, ko.filesystem, ko.mountPoint]}
                  empty={ko.diskPartitionNone}
                  rows={drive.partitions.map((p) => ({ key: p.device, cells: [p.device, gb(p.sizeBytes), p.filesystem || "—", <MountList mounts={p.mountPoints} />] }))}
                />
              ) : <p className="empty-copy">{ko.diskPartitionNone}</p>}
              <div className="action-row">
                <Button size="sm" variant="outline" render={<a href="#/storage/volumes" />}>{ko.diskGoVolumes}</Button>
                <Button size="sm" variant="outline" render={<a href="#/storage/raid" />}>{ko.diskGoRaid}</Button>
              </div>
            </div>
          </TabsPanel>
          <TabsPanel value="smart">
            <SmartPanel key={open ? "open" : "closed"} drive={drive} smart={smart} />
          </TabsPanel>
          <TabsPanel value="wipe">
            <div className="info-stack">
              <p className="empty-copy">{ko.diskWipeDescription}</p>
              {wipeBlocked ? (
                <Alert variant="warning"><AlertTriangle size={18} /><AlertTitle>{ko.diskWipeTitle}</AlertTitle><AlertDescription>{wipeBlocked}</AlertDescription></Alert>
              ) : (
                <form className="smart-confirm" onSubmit={submitWipe}>
                  <Alert variant="warning"><AlertTriangle size={18} /><AlertTitle>{ko.diskWipeTitle}</AlertTitle><AlertDescription>{ko.diskWipeConfirmHint} <code>{drive.device}</code></AlertDescription></Alert>
                  <label className="volume-field">
                    {ko.volumeConfirmDisk}
                    <Input placeholder={drive.device} value={confirmPath} onChange={(e) => setConfirmPath(e.target.value)} autoComplete="off" spellCheck={false} />
                  </label>
                  <div className="action-row">
                    <Button type="submit" variant="destructive" loading={wiping} disabled={wiping || confirmPath !== drive.device}>
                      <Trash2 size={15} />
                      {ko.diskWipeAction}
                    </Button>
                  </div>
                </form>
              )}
              {wipeSuccess && <Alert variant="success"><AlertDescription>{ko.diskWipeSuccess}</AlertDescription></Alert>}
              {wipeError && <p role="alert" className="volume-error">{wipeError}</p>}
            </div>
          </TabsPanel>
        </Tabs>
      </DialogPanel>
      <DialogFooter><DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose></DialogFooter>
    </DialogPopup>
  </Dialog>;
}

type VolumeScrubResult = { mountPoint: string; status: string; summary?: string };

function managedVolumeMount(mounts: string[]): string {
  return mounts.find((m) => /^\/srv\/satronix\/volumes\/[0-9a-f]{32}$/.test(m)) ?? "";
}

function VolumeManageDialog({ volume, onRefresh }: { volume: Volume; onRefresh?: () => void }) {
  const [open, setOpen] = useState(false);
  const [scrub, setScrub] = useState<VolumeScrubResult | null>(null);
  const [loadingScrub, setLoadingScrub] = useState(false);
  const [startingScrub, setStartingScrub] = useState(false);
  const [scrubError, setScrubError] = useState("");

  const targetMount = volume.filesystem.toLowerCase() === "btrfs" ? managedVolumeMount(volume.mountPoints) : "";

  const loadScrub = useCallback(async () => {
    if (!targetMount) return;
    setLoadingScrub(true);
    setScrubError("");
    try {
      const response = await fetch(`/api/storage/volumes/scrub?mount=${encodeURIComponent(targetMount)}`, {
        cache: "no-store",
        signal: AbortSignal.timeout(10000),
      });
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(failureText(data.code));
      }
      setScrub((await response.json()) as VolumeScrubResult);
    } catch (error) {
      setScrubError(error instanceof Error ? error.message : ko.volumeOperationUnavailable);
    } finally {
      setLoadingScrub(false);
    }
  }, [targetMount]);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next && targetMount) void loadScrub();
  }

  async function runScrub() {
    if (!targetMount || startingScrub) return;
    setStartingScrub(true);
    setScrubError("");
    try {
      const response = await fetch("/api/storage/volumes/scrub", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ mountPoint: targetMount }),
        signal: AbortSignal.timeout(15000),
      });
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(failureText(data.code));
      }
      setScrub((await response.json()) as VolumeScrubResult);
      onRefresh?.();
    } catch (error) {
      setScrubError(error instanceof Error ? error.message : ko.volumeOperationUnavailable);
    } finally {
      setStartingScrub(false);
    }
  }

  const scrubLabel =
    scrub?.status === "running" ? ko.volumeScrubRunning :
    scrub?.status === "finished" ? ko.volumeScrubFinished :
    ko.volumeScrubIdle;

  return <Dialog open={open} onOpenChange={handleOpenChange}>
    <DialogTrigger render={<Button variant="outline" size="sm" />}>{ko.manageAction}</DialogTrigger>
    <DialogPopup className="max-w-2xl">
      <DialogHeader>
        <DialogTitle>{volume.label || volume.device} · {ko.volumeManagement}</DialogTitle>
        <DialogDescription>{volume.filesystem || "—"} · {autoSize(volume.sizeBytes)}</DialogDescription>
      </DialogHeader>
      <DialogPanel>
        <Tabs defaultValue="overview">
          <TabsList variant="underline">
            <TabsTab value="overview">{ko.volumeTabOverview}</TabsTab>
            <TabsTab value="scrub">{ko.volumeTabScrub}</TabsTab>
          </TabsList>
          <TabsPanel value="overview">
            <div className="info-stack">
              <DetailRows rows={[
                { label: ko.volumeDevice, value: <code>{volume.device}</code> },
                { label: ko.volumeRole, value: <RoleBadge role={volume.role} volume /> },
                { label: ko.filesystem, value: volume.filesystem || "—" },
                { label: ko.capacityAuto, value: autoSize(volume.sizeBytes) },
                { label: ko.usageAuto, value: autoSize(volume.usedBytes) },
                { label: ko.mountPoint, value: <MountList mounts={volume.mountPoints} /> },
              ]} />
              <div className="action-row">
                <Button size="sm" variant="outline" render={<a href="#/files/shares" />}>{ko.volumeGoShares}</Button>
              </div>
            </div>
          </TabsPanel>
          <TabsPanel value="scrub">
            <div className="info-stack">
              <p className="empty-copy">{ko.volumeScrubDescription}</p>
              {!targetMount ? (
                <Alert><AlertDescription>{ko.volumeScrubUnsupported}</AlertDescription></Alert>
              ) : (
                <>
                  <div className="smart-health-line">
                    <div>
                      <span>{ko.volumeScrubStatusLabel}</span>
                      <Badge variant={scrub?.status === "running" ? "info" : scrub?.status === "finished" ? "success" : "outline"}>{scrubLabel}</Badge>
                    </div>
                    <div className="action-row">
                      <Button variant="outline" size="sm" loading={loadingScrub} onClick={() => void loadScrub()}>
                        <RefreshCw size={14} />
                        {ko.volumeScrubRefresh}
                      </Button>
                      <Button size="sm" loading={startingScrub} disabled={startingScrub || scrub?.status === "running"} onClick={() => void runScrub()}>
                        <ShieldCheck size={15} />
                        {ko.volumeScrubRunAction}
                      </Button>
                    </div>
                  </div>
                  {scrub?.summary && (
                    <div className="smart-section">
                      <h3>{ko.volumeScrubSummaryLabel}</h3>
                      <pre className="updates-code-block">{scrub.summary}</pre>
                    </div>
                  )}
                  {scrubError && <p role="alert" className="volume-error">{scrubError}</p>}
                </>
              )}
            </div>
          </TabsPanel>
        </Tabs>
      </DialogPanel>
      <DialogFooter><DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose></DialogFooter>
    </DialogPopup>
  </Dialog>;
}

function DriveTable({ drives, smart, onRefresh }: { drives: Drive[]; smart?: SmartView; onRefresh?: () => void }) {
  return <StorageTable columns={[ko.driveId, ko.diskRole, ko.driveSizeGB, ko.model, ko.partitionCount, ko.status, ko.smartTitle, ko.temperature, ko.manageAction]} empty={ko.noDrives} rows={drives.map((drive) => ({ key: drive.device, cells: [
    <DeviceName drive={drive} />,
    <RoleBadge role={drive.role} />,
    gb(drive.sizeBytes),
    <div className="storage-cell-stack"><strong>{drive.model || ko.unavailable}</strong>{drive.transport && <small>{drive.transport.toUpperCase()}</small>}{drive.serial && <small>{ko.serialNumber} {drive.serial}</small>}</div>,
    <div className="storage-cell-stack"><span>{drive.partitions.length}{ko.itemCount}</span>{drive.partitionTable && <small>{drive.partitionTable.toUpperCase()}</small>}{drive.filesystem && <small>{drive.filesystem}</small>}</div>,
    <div className="storage-cell-stack"><span>{drive.inUse ? ko.diskInUse : ko.diskUnmounted}</span>{drive.readOnly && <Badge variant="warning">{ko.diskReadOnly}</Badge>}{drive.role === "system" && <small>{ko.systemProtected}</small>}</div>,
    <SmartBadge report={reportFor(smart,drive)} failed={smart?.failed}/>,
    <span className="storage-muted">{reportFor(smart,drive)?.temperatureC == null || smart?.failed ? "—" : `${reportFor(smart,drive)?.temperatureC} °C`}</span>,
    <DiskManageDialog drive={drive} smart={smart} onRefresh={onRefresh} />,
  ] }))} />;
}

function PartitionTable({ drives }: { drives: Drive[] }) {
  const rows = drives.flatMap((drive) => drive.partitions.map((partition) => ({ key: `${drive.device}:${partition.device}`, cells: [partition.device, <RoleBadge role={drive.role} />, gb(partition.sizeBytes), drive.device, partition.filesystem || "—", <MountList mounts={partition.mountPoints} />] })));
  return <StorageTable columns={[ko.partition, ko.diskRole, ko.capacityGB, ko.driveId, ko.filesystem, ko.mountPoint]} rows={rows} empty={ko.noPartitions} />;
}

function VolumeTable({ volumes, onRefresh }: { volumes: Volume[]; onRefresh?: () => void }) {
  return <StorageTable columns={[ko.volumeDevice, ko.volumeRole, ko.capacityAuto, ko.usageAuto, ko.filesystem, ko.mountPoint, ko.manageAction]} empty={ko.noVolumes} rows={volumes.map((volume) => ({ key: volume.device, cells: [
    <div className="storage-cell-stack"><strong>{volume.label || volume.device}</strong>{volume.label && <small>{volume.device}</small>}</div>, <RoleBadge role={volume.role} volume />, autoSize(volume.sizeBytes),
    <div className="storage-cell-stack"><strong>{autoSize(volume.usedBytes)}</strong>{volume.sizeBytes != null && volume.sizeBytes > 0 && volume.usedBytes != null && <Progress className="metric-track storage-usage" value={Math.min(100, Math.max(0, volume.usedBytes / volume.sizeBytes * 100))} aria-label={`${ko.usageAuto} ${autoSize(volume.usedBytes)}`}/>}</div>,
    volume.filesystem || "—", <MountList mounts={volume.mountPoints} />,
    <VolumeManageDialog volume={volume} onRefresh={onRefresh} />,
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
    {storage.inventory && <><StorageCard title={ko.volumes}><VolumeTable volumes={storage.inventory.volumes} onRefresh={storage.refresh} /></StorageCard><StorageCard title={ko.drives}><DriveTable drives={storage.inventory.drives} smart={smart} onRefresh={storage.refresh} /></StorageCard></>}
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
  const dataVolumes = inventory?.volumes.filter((v) => v.role === "data") ?? [];
  const totalPoolBytes = dataVolumes.reduce((s, v) => s + (v.sizeBytes ?? 0), 0);
  const usedPoolBytes = dataVolumes.reduce((s, v) => s + (v.usedBytes ?? 0), 0);
  const poolPct = totalPoolBytes > 0 ? Math.min(100, Math.round((100 * usedPoolBytes) / totalPoolBytes)) : 0;
  const degradedCount = (inventory?.arrays ?? []).filter((a) => a.degraded != null && a.degraded > 0).length;
  const smartReports = smart?.snapshot?.reports ?? [];
  const smartAttCount = smartReports.filter((r) => r.state === "warning" || r.state === "failing").length;

  return <>
    <div className="page-heading"><div><h1>{title}</h1><p>{description}</p></div><RefreshStorage storage={storage} /></div>
    <SectionNav page={page} />
    {inventory && (
      <section className="sx-pool-topology-grid" aria-label="스토리지 상태 요약">
        <Card className="info-card sx-pool-card">
          <CardHeader className="sx-widget-card-header">
            <CardTitle render={<h2 />}>데이터 볼륨 용량</CardTitle>
            <span className="sx-status-pill state-primary">{poolPct}% 사용</span>
          </CardHeader>
          <CardPanel className="sx-pool-card-body">
            <div className="sx-pool-capacity-line">
              <strong>{autoSize(usedPoolBytes)}</strong>
              <span>/ {autoSize(totalPoolBytes)} ({dataVolumes.length}개 데이터 볼륨)</span>
            </div>
            <Progress value={poolPct} aria-label="데이터 볼륨 사용률" />
          </CardPanel>
        </Card>
        <Card className="info-card sx-pool-card">
          <CardHeader className="sx-widget-card-header">
            <CardTitle render={<h2 />}>스토리지 · RAID 토폴로지</CardTitle>
            <span className={`sx-status-pill ${degradedCount === 0 ? "state-green" : "state-red"}`}>
              {degradedCount === 0 ? "정상" : "저하됨"}
            </span>
          </CardHeader>
          <CardPanel className="sx-pool-card-body">
            <dl className="sx-kv-list sx-kv-compact">
              <div className="sx-kv-item"><dt>관리 배열</dt><dd>{inventory.arrays.length}{ko.itemCount}</dd></div>
              <div className="sx-kv-item"><dt>마운트 볼륨</dt><dd>{inventory.volumes.length}{ko.itemCount}</dd></div>
            </dl>
          </CardPanel>
        </Card>
        <Card className="info-card sx-pool-card">
          <CardHeader className="sx-widget-card-header">
            <CardTitle render={<h2 />}>디스크 · SMART 건강도</CardTitle>
            <span className={`sx-status-pill ${smartAttCount === 0 ? "state-green" : "state-orange"}`}>
              {smartAttCount === 0 ? "양호" : `주의 ${smartAttCount}`}
            </span>
          </CardHeader>
          <CardPanel className="sx-pool-card-body">
            <dl className="sx-kv-list sx-kv-compact">
              <div className="sx-kv-item"><dt>전체 물리 디스크</dt><dd>{inventory.drives.length}{ko.driveCount}</dd></div>
              <div className="sx-kv-item"><dt>데이터 디스크</dt><dd>{inventory.drives.filter((d) => d.role === "data").length}{ko.itemCount}</dd></div>
            </dl>
          </CardPanel>
        </Card>
      </section>
    )}
    <div className="info-stack">
      <InventoryNotice storage={storage} />
      {inventory && page === "disks" && <>
        <div className="storage-summary">
          <span><strong>{inventory.drives.length}</strong>{ko.driveCount}</span>
          <span><RoleBadge role="system" /> <strong>{inventory.drives.filter((drive) => drive.role === "system").length}</strong></span>
          <span><RoleBadge role="data" /> <strong>{inventory.drives.filter((drive) => drive.role === "data").length}</strong></span>
          {inventory.drives.some((drive) => drive.role === "unknown") && <span><RoleBadge role="unknown" /> <strong>{inventory.drives.filter((drive) => drive.role === "unknown").length}</strong></span>}
        </div>
        <SmartSummary drives={inventory.drives} smart={smart}/><StorageCard title={ko.drives}><DriveTable drives={inventory.drives} smart={smart} onRefresh={storage.refresh} /><p className="empty-copy">{ko.diskManagementNote}</p></StorageCard>
        <StorageCard title={ko.partitions}><PartitionTable drives={inventory.drives} /></StorageCard>
      </>}
      {inventory && page === "volumes" && <StorageCard title={ko.volumes}><VolumeTable volumes={inventory.volumes} onRefresh={storage.refresh} /><VolumeCreation storage={storage} /></StorageCard>}
      {inventory && page === "raid" && <RaidManagement storage={storage} />}
    </div>
  </>;
}
