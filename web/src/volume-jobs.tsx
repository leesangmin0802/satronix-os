import { Radio, RadioGroup } from "./components/ui/radio-group";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { Input } from "./components/ui/input";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Dialog, DialogTrigger, DialogClose, DialogPopup, DialogHeader, DialogFooter, DialogTitle, DialogDescription } from "./components/ui/dialog";
import { AlertTriangle, Check, HardDrive, LoaderCircle, Plus, X } from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { formatCapacity } from "./capacity";
import { ko } from "./messages";
import type { Drive, StorageView } from "./storage";

export type JobState = "queued" | "checking" | "formatting" | "mounting" | "rebuilding" | "complete" | "failed";
export type DiskIdentity = Pick<Drive, "device" | "majorMinor" | "diskSequence" | "sizeBytes" | "serial" | "wwn">;
export type VolumeJob = {
  id: string; request: { disk: DiskIdentity; name: string; confirmation: string };
  raid?: { name: string; level: string; disks: DiskIdentity[]; confirmation: string };
  repair?: { arrayId: string; disk: DiskIdentity; confirmation: string };
  progress?: number;
  state: JobState; error?: string; formatted: boolean; mountPoint: string; updatedAt: string;
};
export const jobLabels: Record<JobState, string> = {
  queued: ko.volumeQueued, checking: ko.volumeChecking, formatting: ko.volumeFormatting,
  mounting: ko.volumeMounting, rebuilding: ko.raidRebuilding, complete: ko.volumeComplete, failed: ko.volumeFailed,
};
export const terminal = (job: VolumeJob) => job.state === "complete" || job.state === "failed";
const failures: Record<string, string> = {
  protected_disk: ko.systemProtected, system_disks_unknown: ko.storageUncertain,
  disk_changed: ko.volumeDiskChanged, disk_read_only: ko.diskReadOnly,
  disk_not_empty: ko.volumeDiskNotEmpty, disk_in_use: ko.diskInUse,
  confirmation_required: ko.volumeConfirmationRequired, storage_busy: ko.volumeBusy,
  invalid_request: ko.volumeInvalidRequest, agent_unavailable: ko.volumeAgentUnavailable,
  format_failed: ko.volumeFormatFailed, format_verification_failed: ko.volumeFormatFailed,
  mount_failed: ko.volumeMountFailed, mount_verification_failed: ko.volumeMountFailed,
  mount_device_unavailable: ko.volumeMountFailed, mount_configuration_failed: ko.volumeMountFailed,
  mount_configuration_changed: ko.volumeConfigChanged, mount_directory_unsafe: ko.volumeConfigChanged,
  mount_retry_unavailable: ko.volumeRetryUnavailable, operation_interrupted: ko.volumeInterrupted,
  raid_disk_count: ko.raidDiskCountError, raid_duplicate_disk: ko.raidDuplicateDisk,
  raid_not_managed: ko.raidExternal, raid_not_degraded: ko.raidNotDegraded,
  raid_disk_too_small: ko.raidDiskTooSmall, raid_create_failed: ko.raidCreateFailed,
  raid_array_unavailable: ko.raidArrayUnavailable, raid_array_changed: ko.raidArrayChanged,
  raid_add_failed: ko.raidAddFailed, raid_remove_failed: ko.raidRemoveFailed,
  raid_rebuild_failed: ko.raidRebuildFailed, raid_unavailable: ko.volumeAgentUnavailable,
  raid_array_exists: ko.raidArrayChanged, wipe_failed: ko.volumeOperationUnavailable,
  scrub_failed: ko.volumeOperationUnavailable,
};
export const failureText = (code?: string) => failures[code ?? ""] ?? ko.volumeOperationUnavailable;

export function eligible(drive: Drive, systemIdentified: boolean) {
  return systemIdentified && drive.role === "data" && !!drive.diskSequence && !!drive.sizeBytes &&
    !drive.readOnly && !drive.inUse && !drive.mountPoints.length && !drive.partitions.length && !drive.partitionTable && !drive.filesystem;
}
export function diskReason(drive: Drive, systemIdentified: boolean) {
  if (drive.role === "system") return ko.systemProtected;
  if (!systemIdentified || drive.role !== "data" || !drive.diskSequence || !drive.sizeBytes) return ko.storageUncertain;
  if (drive.readOnly) return ko.diskReadOnly;
  if (drive.inUse || drive.mountPoints.length) return ko.diskInUse;
  if (drive.partitions.length || drive.partitionTable || drive.filesystem) return ko.volumeDiskNotEmpty;
  return ko.volumeDiskAvailable;
}

export async function requestJob(path: string, body: object) {
  const response = await fetch(path, {
    method: "POST", headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
    body: JSON.stringify(body), signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) {
    const result = await response.json().catch(() => ({}));
    throw new Error(failureText(result.code));
  }
  return await response.json() as VolumeJob;
}

function CreateDialog({ storage, disabled, onJob }: { storage: StorageView; disabled: boolean; onJob: (job: VolumeJob) => void }) {
  const [open, setOpen] = useState(false);
  const [device, setDevice] = useState("");
  const [name, setName] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const inventory = storage.inventory;
  const selected = inventory?.drives.find((drive) => drive.device === device);
  const validName = /^[\p{L}\p{N}][\p{L}\p{N} _-]*$/u.test(name) && name === name.trim() && new TextEncoder().encode(name).length <= 128;
  const ready = !!selected && eligible(selected, !!inventory?.systemIdentified) && validName && confirmation === device && !disabled;
  function changeOpen(next: boolean) {
    if (submitting) return;
    if (next) { setDevice(""); setName(""); setConfirmation(""); setError(""); }
    setOpen(next);
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!ready || !selected || submitting) return;
    setSubmitting(true); setError("");
    const { device, majorMinor, diskSequence, sizeBytes, serial, wwn } = selected;
    try {
      onJob(await requestJob("/api/storage/volumes", { disk: { device, majorMinor, diskSequence, sizeBytes, serial, wwn }, name, confirmation }));
      setOpen(false);
    } catch (error) {
      setError(error instanceof Error ? error.message : ko.volumeOperationUnavailable);
      storage.refresh();
    } finally { setSubmitting(false); }
  }
  return <Dialog open={open} onOpenChange={changeOpen}>
    <DialogTrigger render={<Button disabled={disabled} />}><Plus size={16} />{ko.createVolume}</DialogTrigger>
      <DialogPopup className="max-w-xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3"><div><DialogTitle>{ko.createVolume}</DialogTitle><DialogDescription>{ko.volumeCreateDescription}</DialogDescription></div><DialogClose render={<Button disabled={submitting} variant="ghost" size="icon" aria-label={ko.close} />}><X size={19} /></DialogClose></DialogHeader>
        <form className="volume-form" onSubmit={submit}>
          <div className="package-dialog-panel volume-fields">
            <fieldset><legend>{ko.volumeSelectDisk}</legend><RadioGroup className="volume-disk-list" value={device} onValueChange={(value)=>{setDevice(value);setConfirmation("");setError("");}}>
              {inventory?.drives.map((drive) => <label key={drive.device} className={`volume-disk-option${device === drive.device ? " selected" : ""}`}>
                <Radio value={drive.device} aria-label={`${drive.device} ${diskReason(drive,inventory.systemIdentified)}`} disabled={!eligible(drive, inventory.systemIdentified) || submitting} />
                <HardDrive size={20} aria-hidden="true" />
                <span><strong>{drive.device}</strong><small>{formatCapacity(drive.sizeBytes, "GB")} GB · {drive.model || (drive.role === "system" ? ko.systemDisk : ko.dataDisk)}</small></span>
                <Badge variant={eligible(drive, inventory.systemIdentified) ? "outline" : "warning"}>{diskReason(drive, inventory.systemIdentified)}</Badge>
              </label>)}
            </RadioGroup></fieldset>
            <label className="volume-field">{ko.volumeName}<Input value={name} onChange={(event) => setName(event.target.value)} placeholder="Data" maxLength={128} disabled={submitting} autoComplete="off" /><small>{ko.volumeNameHint}</small></label>
            <div className="volume-filesystem"><span>{ko.filesystem}</span><strong>Btrfs</strong></div>
            <Alert variant="warning"><AlertTriangle size={20}/><AlertTitle>{ko.volumeEraseWarning}</AlertTitle><AlertDescription>{ko.volumeEraseDescription}</AlertDescription></Alert>
            <label className="volume-field">{ko.volumeConfirmDisk}<Input value={confirmation} onChange={(event) => setConfirmation(event.target.value)} placeholder={selected?.device ?? ko.volumeSelectDisk} disabled={!selected || submitting} autoComplete="off" spellCheck={false} /><small>{selected ? `${ko.volumeTypeDevice} ${selected.device}` : ko.volumeConfirmationRequired}</small></label>
            {error && <p role="alert" className="volume-error">{error}</p>}
          </div>
          <DialogFooter className="items-center justify-between"><DialogClose render={<Button variant="outline" disabled={submitting} />}>{ko.close}</DialogClose><Button type="submit" disabled={!ready || submitting} loading={submitting}>{ko.createVolume}</Button></DialogFooter>
        </form>
      </DialogPopup>

  </Dialog>;
}

function JobCard({ job, busy, onJob }: { job: VolumeJob; busy: boolean; onJob: (job: VolumeJob) => void }) {
  const [retrying, setRetrying] = useState(false);
  const [error, setError] = useState("");
  async function retry() {
    setRetrying(true); setError("");
    try { onJob(await requestJob(`/api/storage/jobs/${job.id}/retry`, {})); }
    catch (error) { setError(error instanceof Error ? error.message : ko.volumeOperationUnavailable); }
    finally { setRetrying(false); }
  }
  const phases: JobState[] = ["checking", "formatting", "mounting", "complete"];
  const phase = job.state === "failed" ? (job.formatted ? 2 : -1) : phases.indexOf(job.state);
  return <div className="volume-job" role="status">
    <div className="volume-job-head"><div className="volume-job-icon">{job.state === "complete" ? <Check size={19} /> : job.state === "failed" ? <AlertTriangle size={19} /> : <LoaderCircle size={19} className="volume-spinner" />}</div><div className="volume-job-title"><strong>{job.request.name}</strong><small>{job.request.disk.device} · Btrfs</small></div><Badge variant={job.state === "failed" ? "warning" : "outline"}>{jobLabels[job.state]}</Badge></div>
    {!terminal(job) && <div className="volume-phase-list">{phases.map((state, index) => <div key={state} className={index <= phase ? "current" : ""}><span />{jobLabels[state]}</div>)}</div>}
    {job.state === "complete" && <p className="volume-job-mount">{job.mountPoint}</p>}
    {job.state === "failed" && <><p className="volume-error">{failureText(job.error)}</p>{job.formatted && <Button variant="outline" disabled={busy || retrying} loading={retrying} onClick={retry}>{ko.volumeRetryMount}</Button>}{error && <p className="volume-error">{error}</p>}</>}
  </div>;
}

export function useVolumeJobs(refresh: () => void) {
  const [jobs, setJobs] = useState<VolumeJob[]>([]);
  const [available, setAvailable] = useState(false);
  const [checked, setChecked] = useState(false);
  const seen = useRef(new Map<string, string>());
  function merge(incoming: VolumeJob[]) {
    setJobs((current) => {
      const byID = new Map(current.map((job) => [job.id, job]));
      for (const job of incoming) {
        const previous = byID.get(job.id);
        if (!previous || job.updatedAt >= previous.updatedAt) byID.set(job.id, job);
      }
      return [...byID.values()].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)).slice(0, 50);
    });
  }
  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const controller = new AbortController();
    async function poll() {
      try {
        const response = await fetch("/api/storage/jobs", { cache: "no-store", signal: controller.signal });
        if (!response.ok) throw new Error();
        const data: VolumeJob[] = await response.json();
        if (!Array.isArray(data)) throw new Error();
        if (!stopped) { merge(data); setAvailable(true); }
      } catch { if (!stopped) setAvailable(false); }
      finally { if (!stopped) { setChecked(true); timer = setTimeout(poll, 2500); } }
    }
    void poll();
    return () => { stopped = true; controller.abort(); clearTimeout(timer); };
  }, []);
  const activeID = jobs.find((job) => !terminal(job))?.id;
  useEffect(() => {
    if (!activeID) return;
    const socket = new WebSocket(`${location.protocol === "https:" ? "wss:" : "ws:"}//${location.host}/api/storage/jobs/${activeID}/events`);
    socket.onmessage = (event) => { try { merge([JSON.parse(event.data) as VolumeJob]); } catch { /* polling continues */ } };
    return () => socket.close();
  }, [activeID]);
  useEffect(() => {
    for (const job of jobs) {
      const previous = seen.current.get(job.id);
      seen.current.set(job.id, job.state);
      if (previous && previous !== job.state && terminal(job)) refresh();
    }
  }, [jobs, refresh]);
  return { jobs, available, checked, activeID, merge };
}

export function VolumeCreation({ storage }: { storage: StorageView }) {
  const { jobs, available, checked, activeID, merge } = useVolumeJobs(storage.refresh);
  const singleJobs = jobs.filter(job => !job.raid && !job.repair);
  const inventory = storage.inventory;
  const hasCandidate = !!inventory?.drives.some((drive) => eligible(drive, inventory.systemIdentified));
  const disabled = storage.state !== "ready" || !available || !!activeID || !hasCandidate;
  const description = !checked ? ko.volumeJobLoading : !available ? ko.volumeAgentUnavailable : activeID ? ko.volumeBusy : !hasCandidate ? ko.volumeNoDisk : ko.volumeAvailableDescription;
  return <>
    <div className="action-row"><CreateDialog storage={storage} disabled={disabled} onJob={(job) => merge([job])} /><p className="empty-copy">{description}</p></div>
    {singleJobs.length > 0 && <section className="volume-job-list" aria-label={ko.volumeJobs}><h3>{ko.volumeJobs}</h3>{singleJobs.slice(0, 5).map((job) => <JobCard key={job.id} job={job} busy={!!activeID || !available} onJob={(job) => merge([job])} />)}</section>}
  </>;
}
