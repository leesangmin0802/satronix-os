import { useEffect, useState, type FormEvent } from "react";
import { HardDrive, Layers, Plus, Wrench, AlertTriangle, CheckCircle2, LoaderCircle } from "lucide-react";
import { Alert, AlertTitle, AlertDescription } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardTitle, CardPanel } from "./components/ui/card";
import { Checkbox } from "./components/ui/checkbox";
import { Dialog, DialogPopup, DialogHeader, DialogTitle, DialogDescription, DialogFooter, DialogClose, DialogTrigger } from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Progress } from "./components/ui/progress";
import { Radio, RadioGroup } from "./components/ui/radio-group";
import { ko } from "./messages";
import { formatCapacity } from "./capacity";
import type { Drive, StorageArray, StorageView } from "./storage";
import { diskReason, eligible, failureText, jobLabels, requestJob, terminal, useVolumeJobs, type DiskIdentity, type VolumeJob } from "./volume-jobs";

const levels = [
  { value: "raid1", min: 2, max: 2, parity: 1, description: ko.raidMirror, count: ko.raidLevelOneCount },
  { value: "raid5", min: 3, max: 12, parity: 1, description: ko.raidParity, count: ko.raidLevelFiveCount },
  { value: "raid6", min: 4, max: 12, parity: 2, description: ko.raidDoubleParity, count: ko.raidLevelSixCount },
] as const;
const levelLabel = (level: string) => level.replace("raid", "RAID ");
function gb(bytes?: number | null) {
  return bytes == null ? "—" : `${formatCapacity(bytes, "GB")} GB`;
}
function identity(drive: Drive): DiskIdentity {
  const { device, majorMinor, diskSequence, sizeBytes, serial, wwn } = drive;
  return { device, majorMinor, diskSequence, sizeBytes, serial, wwn };
}
function memberLabel(state: string) {
  const states = state.split(",");
  if (states.includes("faulty")) return ko.raidFaulty;
  if (states.includes("in_sync")) return ko.raidHealthy;
  if (states.includes("spare") || states.includes("replacement")) return ko.raidMemberSpare;
  return ko.raidUnknown;
}
function arrayHealth(array: StorageArray) {
  if (array.syncAction && array.syncAction !== "idle" && array.syncAction !== "frozen") {
    return array.syncAction === "recover" ? ko.raidRebuilding : ko.raidSynchronizing;
  }
  if (array.degraded == null || !array.state || ["inactive", "clear", "readonly", "suspended"].includes(array.state)) return ko.raidUnknown;
  if (array.degraded > 0) return ko.raidDegraded;
  return ko.raidHealthy;
}

type DialogProps = {
  storage: StorageView;
  disabled: boolean;
  onJob: (job: VolumeJob) => void;
  managed?: VolumeJob;
};

function RaidDialog({ storage, disabled, onJob, managed }: DialogProps) {
  const repair = !!managed;
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [level, setLevel] = useState<string>("raid1");
  const [selected, setSelected] = useState<DiskIdentity[]>([]);
  const [confirmation, setConfirmation] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const rule = levels.find(item => item.value === level) ?? levels[0];
  const inventory = storage.inventory;
  const minimum = managed?.raid ? Math.min(...managed.raid.disks.map(disk => disk.sizeBytes ?? 0)) : 0;
  const selectable = (drive: Drive) => eligible(drive, !!inventory?.systemIdentified) && (drive.sizeBytes ?? 0) >= minimum;
  const targetChanged = selected.some(disk => {
    const current = inventory?.drives.find(drive => drive.device === disk.device);
    return !current || !selectable(current) || JSON.stringify(identity(current)) !== JSON.stringify(disk);
  });
  const target = selected[0];
  const count = selected.length;
  const capacity = count ? Math.min(...selected.map(disk => disk.sizeBytes ?? 0)) * Math.max(0, count - rule.parity) : 0;
  const validName = /^[\p{L}\p{N}][\p{L}\p{N} _-]*$/u.test(name) && name === name.trim() && new TextEncoder().encode(name).length <= 128;
  const expected = repair ? target?.device : name;
  const ready = !targetChanged && confirmation === expected && !!expected && (repair ? count === 1 : validName && count >= rule.min && count <= rule.max);
  function changeOpen(next: boolean) {
    if (submitting) return;
    if (next) { setName(""); setLevel("raid1"); setSelected([]); setConfirmation(""); setError(""); }
    setOpen(next);
  }
  function select(drive: Drive, checked: boolean) {
    if (submitting) return;
    setSelected(current => repair ? (checked ? [identity(drive)] : []) : checked ? [...current, identity(drive)] : current.filter(disk => disk.device !== drive.device));
    setConfirmation("");
    setError("");
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!ready || submitting) return;
    setSubmitting(true);
    setError("");
    try {
      onJob(await requestJob(repair ? "/api/storage/raid/repair" : "/api/storage/raid", repair
        ? { arrayId: managed?.id, disk: target, confirmation }
        : { name, level, disks: selected, confirmation }));
      setOpen(false);
    } catch (error) {
      setError(error instanceof Error ? error.message : ko.volumeOperationUnavailable);
      storage.refresh();
    } finally { setSubmitting(false); }
  }
  return <Dialog open={open} onOpenChange={changeOpen}>
    <DialogTrigger render={<Button disabled={disabled} variant={repair ? "outline" : "default"} />}>
      {repair ? <Wrench size={16}/> : <Plus size={16}/>}
      {repair ? ko.raidRepair : ko.createRaid}
    </DialogTrigger>
    <DialogPopup className="max-w-2xl">
      <DialogHeader>
        <DialogTitle>{repair ? ko.raidRepair : ko.createRaid}</DialogTitle>
        <DialogDescription>{repair ? ko.raidRepairDescription : ko.raidCreateDescription}</DialogDescription>
      </DialogHeader>
      <form className="volume-form" onSubmit={submit}>
        <div className="package-dialog-panel volume-fields raid-fields">
          {!repair ? <>
            <label className="volume-field">{ko.volumeName}<Input value={name} onChange={event => { setName(event.target.value); setConfirmation(""); }} placeholder="Data RAID" maxLength={128} disabled={submitting}/></label>
            <fieldset><legend>{ko.raidLevel}</legend>
              <RadioGroup className="raid-level-options" value={level} onValueChange={value => { setLevel(value); setSelected([]); setConfirmation(""); }}>
                {levels.map(item => <label key={item.value} className={`raid-level-option${level === item.value ? " selected" : ""}`}>
                  <Radio value={item.value} disabled={submitting}/>
                  <span><strong>{levelLabel(item.value)}</strong><small>{item.count}</small><small>{item.description}</small></span>
                </label>)}
              </RadioGroup>
            </fieldset>
          </> : <div className="volume-filesystem"><span>{managed?.request.name}</span><strong>{ko.raidMinimumSize} {gb(minimum)}</strong></div>}
          <fieldset><legend>{ko.volumeSelectDisk} · {count}{ko.itemCount}</legend>
            <div className="volume-disk-list">
              {inventory?.drives.map(drive => {
                const checked = selected.some(disk => disk.device === drive.device);
                const available = selectable(drive);
                return <label key={drive.device} className={`volume-disk-option${checked ? " selected" : ""}`}>
                  <Checkbox checked={checked} aria-label={drive.device} disabled={submitting || !available || (!repair && !checked && count >= rule.max)} onCheckedChange={value => select(drive, value === true)}/>
                  <HardDrive size={19} aria-hidden="true"/>
                  <span><strong>{drive.device}</strong><small>{gb(drive.sizeBytes)} · {drive.model || ko.dataDisk}</small></span>
                  <Badge variant={available ? "outline" : "warning"}>{eligible(drive, !!inventory?.systemIdentified) && !available ? ko.raidDiskTooSmall : diskReason(drive, !!inventory?.systemIdentified)}</Badge>
                </label>;
              })}
            </div>
          </fieldset>
          {!repair && <div className="raid-estimate"><div><span>{ko.raidExpectedCapacity}</span><strong>{gb(capacity)}</strong></div><small>{ko.raidCapacityHint}</small></div>}
          <Alert variant="warning"><AlertTriangle size={19}/><AlertTitle>{repair ? ko.raidRepairWarning : ko.raidEraseWarning}</AlertTitle></Alert>
          <label className="volume-field">{repair ? ko.raidConfirmDevice : ko.raidConfirmName}<Input value={confirmation} onChange={event => setConfirmation(event.target.value)} placeholder={expected} disabled={!expected || submitting} autoComplete="off" spellCheck={false}/></label>
          {targetChanged && <p className="volume-error" role="alert">{ko.volumeDiskChanged}</p>}
          {error && <p className="volume-error" role="alert">{error}</p>}
        </div>
        <DialogFooter><DialogClose render={<Button variant="outline" disabled={submitting}/>}>{ko.close}</DialogClose><Button type="submit" disabled={!ready || submitting || disabled} loading={submitting}>{repair ? ko.raidRepair : ko.createRaid}</Button></DialogFooter>
      </form>
    </DialogPopup>
  </Dialog>;
}

function RaidArrayCard({ array, managed, storage, busy, onJob }: { array: StorageArray; managed?: VolumeJob; storage: StorageView; busy: boolean; onJob: (job: VolumeJob)=>void }) {
  const health = arrayHealth(array);
  const members = array.memberStates?.length
    ? [...array.memberStates].sort((a, b) => (a.slot ?? Infinity) - (b.slot ?? Infinity) || a.device.localeCompare(b.device))
    : array.members.map(device => ({ device, state: "", slot: undefined }));
  const slots = array.memberStates?.length
    ? Array.from({ length: array.expectedMembers ?? 0 }, (_, slot) => slot)
    : [];
  const missing = slots.filter(slot => !members.some(member => member.slot === slot));
  const rebuild = health === ko.raidSynchronizing || health === ko.raidRebuilding;
  const repairable = managed && array.role === "data" && array.degraded != null && array.degraded > 0 && array.degraded <= (array.level === "raid6" ? 2 : 1) && array.syncAction === "idle" && !members.some(m => m.state.includes("spare") || m.state.includes("replacement"));
  return <Card className="info-card raid-card">
    <CardHeader className="raid-card-header">
      <div className="raid-title"><div className="raid-icon"><Layers size={23}/></div><div><CardTitle>{managed?.request.name ?? array.device}</CardTitle><p>{array.device} · {levelLabel(array.level)} · {gb(array.sizeBytes)}</p></div></div>
      <div className="raid-card-actions">
        <Badge variant={health === ko.raidHealthy ? "outline" : "warning"}>{health}</Badge>
        {managed && <RaidDialog key={array.filesystemUuid ?? array.device} storage={storage} managed={managed} disabled={!repairable || busy} onJob={onJob}/>}
      </div>
    </CardHeader>
    <CardPanel>
      <div className="raid-status-line"><span>{managed ? ko.raidRegistered : ko.raidUnmanaged}</span><span>{ko.raidMissingCount} <strong>{array.degraded ?? "—"}</strong> / {array.expectedMembers ?? array.members.length}</span></div>
      {rebuild && <div className="raid-progress" role="status"><div><strong>{health}</strong><span>{array.progress == null ? "—" : `${Math.floor(array.progress)}%`}</span></div><Progress value={array.progress ?? null} aria-label={health}/></div>}
      <div className="raid-members">
        {members.map(member => <div className="raid-member" key={member.device}><HardDrive size={21}/><div><strong>{member.device}</strong><small>{member.slot != null ? `${ko.raidSlot} ${member.slot + 1}` : "—"}</small></div><Badge variant={memberLabel(member.state) === ko.raidHealthy ? "outline" : "warning"}>{memberLabel(member.state)}</Badge></div>)}
        {missing.map(slot => <div className="raid-member raid-member-missing" key={`missing-${slot}`}><HardDrive size={21}/><div><strong>{ko.raidMissing}</strong><small>{ko.raidSlot} {slot + 1}</small></div><Badge variant="warning">{ko.raidMissing}</Badge></div>)}
      </div>
    </CardPanel>
  </Card>;
}

function RaidJob({ job, busy, onJob }: { job: VolumeJob; busy: boolean; onJob: (job: VolumeJob)=>void }) {
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  async function retry() {
    setSubmitting(true);
    setError("");
    try { onJob(await requestJob(`/api/storage/jobs/${job.id}/retry`, {})); }
    catch (error) { setError(error instanceof Error ? error.message : ko.volumeOperationUnavailable); }
    finally { setSubmitting(false); }
  }
  return <div className="volume-job" role="status">
    <div className="volume-job-head"><div className="volume-job-icon">{job.state === "complete" ? <CheckCircle2 size={19}/> : job.state === "failed" ? <AlertTriangle size={19}/> : <LoaderCircle size={19} className="volume-spinner"/>}</div><div className="volume-job-title"><strong>{job.request.name}</strong><small>{job.repair ? `${ko.raidRepair} · ${job.repair.disk.device}` : `${levelLabel(job.raid?.level ?? "")} · ${ko.createRaid}`}</small></div><Badge variant={job.state === "failed" ? "warning" : "outline"}>{jobLabels[job.state]}</Badge></div>
    {!terminal(job) && job.progress != null && <div className="raid-progress"><span>{Math.floor(job.progress)}%</span><Progress value={job.progress} aria-label={ko.raidRebuilding}/></div>}
    {job.state === "failed" && <><p className="volume-error">{failureText(job.error)}</p>{job.raid && job.formatted && <Button variant="outline" disabled={busy || submitting} loading={submitting} onClick={retry}>{ko.volumeRetryMount}</Button>}{error && <p className="volume-error">{error}</p>}</>}
  </div>;
}

export function RaidManagement({ storage }: { storage: StorageView }) {
  const { jobs, available, activeID, merge } = useVolumeJobs(storage.refresh);
  const [registered, setRegistered] = useState<VolumeJob[]>([]);
  const [readable, setReadable] = useState(false);
  const refresh = storage.refresh;
  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const controller = new AbortController();
    async function poll() {
      try {
        const response = await fetch("/api/storage/raid", { cache: "no-store", signal: controller.signal });
        if (!response.ok) throw new Error();
        const value: VolumeJob[] = await response.json();
        if (!Array.isArray(value)) throw new Error();
        if (!stopped) { setRegistered(value); setReadable(true); }
      } catch { if (!stopped) setReadable(false); }
      finally { if (!stopped) { refresh(); timer = setTimeout(poll, 4000); } }
    }
    void poll();
    return () => { stopped = true; controller.abort(); clearTimeout(timer); };
  }, [refresh]);
  const arrays = storage.inventory?.arrays ?? [];
  const candidates = storage.inventory?.drives.filter(drive => eligible(drive, !!storage.inventory?.systemIdentified)) ?? [];
  const busy = !available || !readable || !storage.inventory?.systemIdentified || !!activeID;
  const history = jobs.filter(job => job.raid || job.repair);
  const offline = registered.filter(job => !arrays.some(array => array.filesystemUuid === job.id));
  return <>
    <div className="raid-overview"><div className="storage-summary"><span><strong>{arrays.length}</strong> {ko.raidArrays}</span><span><strong>{arrays.filter(array => arrayHealth(array) === ko.raidHealthy).length}</strong> {ko.raidHealthy}</span><span><strong>{arrays.filter(array => arrayHealth(array) !== ko.raidHealthy).length}</strong> {ko.raidUnknown}</span></div><RaidDialog storage={storage} disabled={busy || candidates.length < 2} onJob={job => merge([job])}/></div>
    {!arrays.length && <Card className="info-card"><CardPanel><div className="raid-empty"><Layers size={28}/><strong>{ko.noRaidArrays}</strong><p>{ko.raidCreateDescription}</p></div></CardPanel></Card>}
    {arrays.map(array => <RaidArrayCard key={array.device} array={array} managed={registered.find(job => job.id === array.filesystemUuid)} storage={storage} busy={busy || !candidates.length} onJob={job => merge([job])}/>)}
    {offline.map(job => <Alert variant="warning" key={job.id}><AlertTitle>{job.request.name} · {ko.raidUnavailableRegistration}</AlertTitle><AlertDescription>{ko.raidArrayUnavailable}</AlertDescription></Alert>)}
    {history.length > 0 && <Card className="info-card"><CardHeader><CardTitle>{ko.volumeJobs}</CardTitle></CardHeader><CardPanel><div className="volume-job-list">{history.slice(0, 8).map(job => <RaidJob key={job.id} job={job} busy={busy} onJob={value => merge([value])}/>)}</div></CardPanel></Card>}
  </>;
}
