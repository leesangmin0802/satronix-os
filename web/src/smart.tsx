import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Activity, AlertTriangle, HardDrive, RefreshCw } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPanel, DialogPopup, DialogTitle, DialogTrigger } from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Progress } from "./components/ui/progress";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { ko } from "./messages";
import type { Drive } from "./storage";

type Identity = Pick<Drive, "device" | "majorMinor" | "diskSequence" | "sizeBytes" | "serial" | "wwn">;
type Health = "unknown" | "healthy" | "warning" | "failing" | "unsupported" | "unavailable" | "standby" | "disabled";
type Action = "refresh" | "short" | "long" | "abort";
type Report = {
  disk: Identity; state: Health; protocol?: string; temperatureC?: number;
  powerOnHours?: number; powerCycles?: number; reallocated?: number; pending?: number;
  uncorrectable?: number; mediaErrors?: number; wearPercent?: number; availableSpare?: number;
  reasons: string[]; checkedAt: string;
  test: {
    supported: boolean; running: boolean; progress?: number; shortMinutes?: number; longMinutes?: number;
    history: { type: string; result: string; passed?: boolean; powerOnHours?: number }[];
  };
};
type Job = {
  id: string; request: { disk: Identity; action: Action }; state: "queued" | "running" | "complete" | "failed"; error?: string;
};
type Snapshot = { available: boolean; reports: Report[]; jobs: Job[]; revision: number };
export type SmartView = { snapshot: Snapshot | null; failed: boolean; refresh: () => void };
const states: Record<Health, string> = {
  healthy: ko.smartHealthy, warning: ko.smartWarning, failing: ko.smartFailing, unknown: ko.smartUnknown,
  unsupported: ko.smartUnsupported, unavailable: ko.smartUnavailable, standby: ko.smartStandby, disabled: ko.smartDisabled,
};
const actions: Record<Action, string> = { refresh: ko.smartReadNow, short: ko.smartShort, long: ko.smartLong, abort: ko.smartAbort };
const jobStates = { queued: ko.smartActionQueued, running: ko.smartActionRunning, complete: ko.smartActionComplete, failed: ko.smartActionFailed };
const reasons: Record<string, string> = {
  smart_reallocated: ko.smartErrorReallocated, smart_pending: ko.smartErrorPending, smart_uncorrectable: ko.smartErrorUncorrectable,
  smart_media_errors: ko.smartErrorMedia, smart_critical_warning: ko.smartErrorCritical, smart_wear_limit: ko.smartErrorWear,
  smart_spare_low: ko.smartErrorSpare, smart_failed_health: ko.smartErrorFailed, smart_previous_threshold: ko.smartErrorThreshold,
  smart_error_log: ko.smartErrorLog, smart_selftest_error: ko.smartErrorTest, smart_read_failed: ko.smartReadFailed,
  smart_partial_data: ko.smartPartial, smart_command_failed: ko.smartCommandFailed, smart_busy: ko.smartBusy,
  smart_test_running: ko.smartAlreadyRunning, smart_test_not_running: ko.smartNoTestRunning, smart_test_unavailable: ko.smartTestUnavailable,
  disk_changed: ko.volumeDiskChanged, disk_read_only: ko.diskReadOnly, confirmation_required: ko.volumeConfirmationRequired,
};
const reason = (code?: string) => reasons[code ?? ""] ?? ko.smartReadFailed;
const identity = (drive: Drive): Identity => {
  const { device, majorMinor, diskSequence, sizeBytes, serial, wwn } = drive;
  return { device, majorMinor, diskSequence, sizeBytes, serial, wwn };
};
function sameDisk(a: Identity, b: Identity) {
  return a.device === b.device && a.majorMinor === b.majorMinor && a.diskSequence === b.diskSequence &&
    a.sizeBytes === b.sizeBytes && a.serial === b.serial && a.wwn === b.wwn;
}
export function reportFor(view: SmartView | undefined, drive: Drive) {
  return view?.snapshot?.reports.find(report => sameDisk(report.disk, identity(drive)));
}
const numeric = (value?: number, unit = "") => value == null ? "—" : `${value.toLocaleString("ko-KR")}${unit}`;
export const attention = (report: Report) => report.state === "warning" || report.state === "failing";
const measurable = (report: Report) => report.state === "healthy" || attention(report);

export function useSmart(enabled: boolean, onSessionExpired: () => void): SmartView {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const refresh = useCallback(() => setAttempt(current => current + 1), []);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const apply = (data: Snapshot) => {
      if (stopped || !data || !Array.isArray(data.reports) || !Array.isArray(data.jobs)) return;
      setSnapshot(current => current && current.revision > data.revision ? current : data);
      setFailed(!data.available);
    };
    async function poll() {
      try {
        const result = await fetch("/api/storage/smart", { cache: "no-store", signal: controller.signal });
        if (result.status === 401 || result.status === 403) { if (!stopped) onSessionExpired(); return; }
        if (!result.ok) throw new Error();
        const data: Snapshot = await result.json();
        // Polling can observe a restarted agent with its revision reset.
        if (!stopped) { setSnapshot(data); setFailed(!data.available); }
      } catch { if (!stopped) setFailed(true); }
      finally { if (!stopped) timer = setTimeout(poll, 10000); }
    }
    void poll();
    const socket = new WebSocket(`${location.protocol === "https:" ? "wss:" : "ws:"}//${location.host}/api/storage/smart/events`);
    socket.onmessage = event => { try { apply(JSON.parse(event.data) as Snapshot); } catch { /* polling remains available */ } };
    return () => { stopped = true; controller.abort(); clearTimeout(timer); socket.close(); };
  }, [enabled, attempt, onSessionExpired]);
  return { snapshot, failed, refresh };
}

export function SmartBadge({ report, failed }: { report?: Report; failed?: boolean }) {
  const state = failed ? "unavailable" : report?.state ?? "unknown";
  return <Badge variant={state === "healthy" ? "success" : state === "warning" || state === "failing" ? "warning" : "outline"}>{states[state]}</Badge>;
}

export function SmartSummary({ drives, smart }: { drives: Drive[]; smart?: SmartView }) {
  const reports = drives.flatMap(drive => { const report = reportFor(smart,drive); return report ? [report] : []; });
  if (!smart || smart.failed) return null;
  return <div className="storage-summary smart-summary">
    <span><Activity size={15}/><strong>{reports.filter(report => report.state === "healthy").length}</strong>{ko.smartHealthy}</span>
    <span><AlertTriangle size={15}/><strong>{reports.filter(attention).length}</strong>{ko.smartAttention}</span>
    <span><HardDrive size={15}/><strong>{drives.length-reports.filter(measurable).length}</strong>{ko.smartUnmeasured}</span>
  </div>;
}

export function SmartAlerts({ smart, drives }: { smart?: SmartView; drives?: Drive[] }) {
  const reports = drives ? drives.flatMap(drive => { const report = reportFor(smart, drive); return report ? [report] : []; }) : smart?.snapshot?.reports ?? [];
  if (smart?.failed) return <p className="empty-copy">{ko.smartReadFailed}</p>;
  if (!smart || !smart.snapshot) return <p className="empty-copy">{ko.smartCheckPending}</p>;
  const alerts = reports.filter(attention);
  if (alerts.length === 0) return reports.some(measurable) ? null : <p className="empty-copy">{ko.smartNoMeasured}</p>;
  return <ul className="smart-alert-list">{alerts.map(report => <li key={report.disk.device}>
    <AlertTriangle size={17}/><div><strong>{report.disk.device} · {states[report.state]}</strong><p>{report.reasons.map(reason).join(", ")}</p><a href="#/storage/disks">{ko.smartDetail}</a></div>
  </li>)}</ul>;
}

function Measurements({ report }: { report?: Report }) {
  const cells = [
    [ko.temperature,numeric(report?.temperatureC," °C")],
    [ko.smartPowerHours,numeric(report?.powerOnHours,` ${ko.smartHours}`)],
    [ko.smartPowerCycles,numeric(report?.powerCycles,` ${ko.smartTimes}`)],
    [ko.smartReallocated,numeric(report?.reallocated)],
    [ko.smartPending,numeric(report?.pending)],
    [ko.smartUncorrectable,numeric(report?.uncorrectable)],
    [ko.smartMediaErrors,numeric(report?.mediaErrors)],
    [ko.smartWear,numeric(report?.wearPercent,"%")],
    [ko.smartSpare,numeric(report?.availableSpare,"%")],
  ];
  const measured = cells.filter(([, value]) => value !== "—");
  if (measured.length === 0) return null;
  return <div className="smart-measurements">{measured.map(([label,value]) => <div key={label}><span>{label}</span><strong>{value}</strong></div>)}</div>;
}

function TestHistory({ report }: { report?: Report }) {
  const history = report?.test.history ?? [];
  return <div className="smart-section">
    <h3>{ko.smartTestHistory}</h3>
    <Table variant="card"><TableHeader><TableRow><TableHead>{ko.smartTestKind}</TableHead><TableHead>{ko.smartTestResult}</TableHead><TableHead>{ko.smartTestHour}</TableHead></TableRow></TableHeader>
      <TableBody>{history.length ? history.map((entry,index) => <TableRow key={index}>
        <TableCell>{entry.type.toLowerCase().includes("short") ? ko.smartShort : /extended|long/i.test(entry.type) ? ko.smartLong : entry.type}</TableCell>
        <TableCell><Badge variant={entry.passed === true ? "success" : entry.passed === false ? "warning" : "outline"}>{entry.passed === true ? ko.completed : entry.result || "—"}</Badge></TableCell>
        <TableCell>{numeric(entry.powerOnHours,` ${ko.smartHours}`)}</TableCell>
      </TableRow>) : <TableRow><TableCell colSpan={3} className="table-empty">{ko.smartNoHistory}</TableCell></TableRow>}</TableBody>
    </Table>
  </div>;
}

export function SmartPanel({ drive, smart }: { drive: Drive; smart?: SmartView }) {
  const [pending, setPending] = useState<Action | null>(null);
  const [confirmation, setConfirmation] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const report = reportFor(smart, drive);
  const job = smart?.snapshot?.jobs.find(item => sameDisk(item.request.disk, identity(drive)));
  const busy = submitting || job?.state === "queued" || job?.state === "running";
  const canTest = !!report?.test.supported && !drive.readOnly && !smart?.failed && !["unsupported","unavailable","disabled","standby"].includes(report.state);
  async function submit(action: Action) {
    if (busy) return;
    setSubmitting(true); setError("");
    try {
      const response = await fetch("/api/storage/smart/actions", {
        method: "POST", headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ disk: identity(drive), action, confirmation: action === "refresh" ? "" : confirmation }),
        signal: AbortSignal.timeout(15000),
      });
      if (!response.ok) { const data = await response.json().catch(() => ({})); throw new Error(reason(data.code)); }
      setPending(null); setConfirmation(""); smart?.refresh();
    } catch (error) { setError(error instanceof Error ? error.message : ko.smartReadFailed); }
    finally { setSubmitting(false); }
  }
  function confirm(event: FormEvent) {
    event.preventDefault();
    if (pending && confirmation === drive.device) void submit(pending);
  }
  const unsupportedText = report?.state === "unsupported" ? ko.smartNotAvailable : report?.state === "standby" ? ko.smartStandbyHint : report?.state === "disabled" ? ko.smartDisabledHint : undefined;
  return <div className="smart-dialog-panel">
    <div className="smart-health-line"><div><span>{ko.smartTitle}</span><SmartBadge report={report} failed={smart?.failed}/></div>
      <Button variant="outline" size="sm" loading={submitting} disabled={busy || !smart || !drive.diskSequence || !drive.sizeBytes || !!smart.failed} onClick={() => void submit("refresh")}><RefreshCw size={15}/>{ko.smartReadNow}</Button>
    </div>
    {report && !report.checkedAt.startsWith("0001-") && <p className="smart-checked">{ko.smartLastCheck} {new Date(report.checkedAt).toLocaleString("ko-KR")}</p>}
    {unsupportedText && <Alert><AlertDescription>{unsupportedText}</AlertDescription></Alert>}
    {smart?.failed && <Alert variant="warning"><AlertDescription>{ko.smartReadFailed}</AlertDescription></Alert>}
    {report && attention(report) && <Alert variant="warning"><AlertTriangle size={18}/><AlertTitle>{states[report.state]}</AlertTitle><AlertDescription>
      <ul className="smart-reason-list">{report.reasons.map(code => <li key={code}>{reason(code)}</li>)}</ul>
      <p>{ko.smartReplaceHint} {ko.smartRAIDHelp}</p>
      <a href="#/storage/raid">{ko.raidManagement}</a>
    </AlertDescription></Alert>}
    {report && !attention(report) && report.reasons.map(code => <p className="smart-checked" key={code}>{reason(code)}</p>)}
    <Measurements report={report}/>
    <div className="smart-section">
      <div className="smart-health-line"><h3>{ko.smartTest}</h3>
        <Badge variant="outline">{report?.test.running ? ko.smartTestRunning : report?.test.supported ? ko.smartTestIdle : ko.smartUnsupported}</Badge>
      </div>
      {report?.test.running && <div className="smart-test-progress"><span>{numeric(report.test.progress,"%")}</span><Progress value={report.test.progress ?? null} aria-label={ko.smartTestRunning}/></div>}
      {!report?.test.supported && <p className="empty-copy">{ko.smartTestUnsupported}</p>}
      {report?.test.supported && <div className="smart-test-buttons">
        <Button variant="outline" disabled={!canTest || busy || report.test.running} onClick={() => { setPending("short"); setConfirmation(""); }}>{ko.smartShort}{report.test.shortMinutes != null ? ` · ${report.test.shortMinutes}${ko.smartMinutes}` : ""}</Button>
        <Button variant="outline" disabled={!canTest || busy || report.test.running} onClick={() => { setPending("long"); setConfirmation(""); }}>{ko.smartLong}{report.test.longMinutes != null ? ` · ${report.test.longMinutes}${ko.smartMinutes}` : ""}</Button>
        <Button variant="outline" disabled={!canTest || busy || !report.test.running} onClick={() => { setPending("abort"); setConfirmation(""); }}>{ko.smartAbort}</Button>
      </div>}
      {pending && <form className="smart-confirm" onSubmit={confirm}>
        <strong>{actions[pending]}</strong><p>{pending === "abort" ? ko.smartAbortHint : ko.smartTestHint}</p>
        <label className="volume-field">{ko.smartTestConfirm}<Input placeholder={drive.device} value={confirmation} onChange={event => setConfirmation(event.target.value)} autoComplete="off" spellCheck={false}/></label>
        <div className="smart-test-buttons"><Button type="button" variant="outline" disabled={busy} onClick={() => setPending(null)}>{ko.close}</Button><Button type="submit" disabled={busy || confirmation !== drive.device || !canTest} loading={submitting}>{actions[pending]}</Button></div>
      </form>}
      {job && <p role="status" className={job.state === "failed" ? "volume-error" : "smart-checked"}>{actions[job.request.action]} · {jobStates[job.state]}{job.error ? ` · ${reason(job.error)}` : ""}</p>}
      {error && <p role="alert" className="volume-error">{error}</p>}
    </div>
    {(report?.test.supported || !!report?.test.history.length) && <TestHistory report={report}/>}
  </div>;
}

export function SmartDialog({ drive, smart }: { drive: Drive; smart?: SmartView }) {
  const [open, setOpen] = useState(false);
  function changeOpen(value: boolean) {
    setOpen(value);
    if (value) smart?.refresh();
  }
  return <Dialog open={open} onOpenChange={changeOpen}>
    <DialogTrigger render={<Button variant="outline" size="sm" />}>{ko.smartDetail}</DialogTrigger>
    <DialogPopup className="max-w-2xl">
      <DialogHeader><DialogTitle>{drive.device} · SMART</DialogTitle><DialogDescription>{drive.model || drive.transport} {reportFor(smart, drive)?.protocol ? `· ${reportFor(smart, drive)?.protocol}` : ""}</DialogDescription></DialogHeader>
      <DialogPanel>
        <SmartPanel key={open ? "open" : "closed"} drive={drive} smart={smart} />
      </DialogPanel>
      <DialogFooter><DialogClose render={<Button variant="outline"/>}>{ko.close}</DialogClose></DialogFooter>
    </DialogPopup>
  </Dialog>;
}
