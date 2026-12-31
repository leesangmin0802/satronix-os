import { useCallback, useEffect, useState } from "react";
import { Activity, RefreshCw, Search, X } from "lucide-react";
import { Alert, AlertTitle } from "./components/ui/alert";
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
  DialogTrigger,
} from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "./components/ui/select";
import { Switch } from "./components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { formatCapacity } from "./capacity";
import { ko } from "./messages";
import type { ServerStatus } from "./server-status";
import { formatNumber } from "./status-format";
import { StatusKpiStrip } from "./ui-helpers";

export type ProcessInfo = {
  pid: number;
  name: string;
  user: string;
  state: string;
  threads: number;
  memoryBytes: number;
  cpuPercent: number;
  command?: string;
};

export type ProcessSnapshot = {
  total: number;
  running: number;
  sleeping: number;
  zombie: number;
  processes: ProcessInfo[];
  observedAt: string;
};

export type ProcessSort = "memory" | "cpu" | "pid" | "name";

function stateBadge(state: string) {
  switch (state) {
    case "R":
      return <Badge variant="success">{ko.processRunningLabel}</Badge>;
    case "Z":
      return <Badge variant="error">좀비</Badge>;
    case "D":
      return <Badge variant="warning">대기(I/O)</Badge>;
    default:
      return <Badge variant="outline">절전</Badge>;
  }
}

function ProcessRows({ processes }: { processes: ProcessInfo[] }) {
  if (!processes.length) {
    return (
      <TableRow>
        <TableCell className="table-empty" colSpan={6}>
          {ko.processEmpty}
        </TableCell>
      </TableRow>
    );
  }
  return (
    <>
      {processes.map((proc) => (
        <TableRow key={proc.pid}>
          <TableCell className="font-mono text-xs">{proc.pid}</TableCell>
          <TableCell>
            <div className="process-name-cell" title={proc.command || proc.name}>
              <strong>{proc.name}</strong>
              {proc.command && <small>{proc.command}</small>}
            </div>
          </TableCell>
          <TableCell>{proc.user}</TableCell>
          <TableCell>{stateBadge(proc.state)}</TableCell>
          <TableCell className="tabular-nums">{formatNumber(proc.cpuPercent)}%</TableCell>
          <TableCell className="tabular-nums">{formatCapacity(proc.memoryBytes, "MB")} MB</TableCell>
        </TableRow>
      ))}
    </>
  );
}

function useProcesses({
  enabled,
  sort,
  query,
  limit,
  pollMs,
  onSessionExpired,
}: {
  enabled: boolean;
  sort: ProcessSort;
  query: string;
  limit: number;
  pollMs: number;
  onSessionExpired?: () => void;
}) {
  const [snapshot, setSnapshot] = useState<ProcessSnapshot | null>(null);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);

  const load = useCallback(async () => {
    if (!enabled) return;
    setLoading(true);
    try {
      const params = new URLSearchParams({
        sort,
        limit: String(limit),
      });
      if (query.trim()) params.set("q", query.trim());
      const res = await fetch(`/api/system/processes?${params.toString()}`, {
        cache: "no-store",
        signal: AbortSignal.timeout(5000),
      });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        setFailed(true);
        return;
      }
      setSnapshot((await res.json()) as ProcessSnapshot);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [enabled, sort, query, limit, onSessionExpired]);

  useEffect(() => {
    if (!enabled) return;
    void load();
    if (pollMs <= 0) return;
    const timer = window.setInterval(() => void load(), pollMs);
    return () => window.clearInterval(timer);
  }, [enabled, pollMs, load]);

  return { snapshot, loading, failed, reload: load };
}

function ProcessMonitorDialogBody({
  status,
  onSessionExpired,
}: {
  status?: ServerStatus | null;
  onSessionExpired?: () => void;
}) {
  const [sort, setSort] = useState<ProcessSort>("memory");
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [autoRefresh, setAutoRefresh] = useState(true);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query), 200);
    return () => window.clearTimeout(timer);
  }, [query]);

  const { snapshot, loading, failed, reload } = useProcesses({
    enabled: true,
    sort,
    query: debouncedQuery,
    limit: 150,
    pollMs: autoRefresh ? 3000 : 0,
    onSessionExpired,
  });

  const mem = status?.memory;

  return (
    <>
      <DialogHeader className="flex-row flex-wrap items-center justify-between gap-3 border-b border-border pb-4">
        <div className="grid gap-1">
          <DialogTitle>{ko.processesTitle}</DialogTitle>
          <DialogDescription>{ko.processesDescription}</DialogDescription>
        </div>
        <div className="containers-dialog-actions">
          <label className="network-switch-row text-xs">
            <Switch checked={autoRefresh} onCheckedChange={setAutoRefresh} />
            <span>{ko.processAutoRefresh}</span>
          </label>
          <Button variant="outline" loading={loading} onClick={() => void reload()}>
            <RefreshCw size={15} />
            {ko.refreshStorage}
          </Button>
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={19} />
          </DialogClose>
        </div>
      </DialogHeader>
      <DialogPanel className="containers-dialog-panel grid gap-4">
        <StatusKpiStrip
          items={[
            { label: ko.processTotalLabel, value: snapshot?.total ?? "—" },
            { label: ko.processRunningLabel, value: snapshot?.running ?? "—" },
            {
              label: ko.memory,
              value: mem ? `${formatCapacity(mem.usedBytes, "MB")} / ${formatCapacity(mem.totalBytes, "MB")} MB` : "—",
            },
            {
              label: "캐시 · 버퍼",
              value: mem?.cachedBytes != null ? `${formatCapacity(mem.cachedBytes, "MB")} MB` : "—",
            },
          ]}
        />

        <div className="process-toolbar">
          <div className="search-input-shell">
            <Search size={14} className="search-input-icon" aria-hidden="true" />
            <Input
              placeholder={ko.processSearchPlaceholder}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
          <Select
            items={[
              { value: "memory", label: ko.processSortMemory },
              { value: "cpu", label: ko.processSortCpu },
              { value: "pid", label: ko.processSortPid },
              { value: "name", label: ko.processSortName },
            ]}
            value={sort}
            onValueChange={(v) => v && setSort(v as ProcessSort)}
          >
            <SelectTrigger className="min-w-0 w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectPopup>
              <SelectItem value="memory">{ko.processSortMemory}</SelectItem>
              <SelectItem value="cpu">{ko.processSortCpu}</SelectItem>
              <SelectItem value="pid">{ko.processSortPid}</SelectItem>
              <SelectItem value="name">{ko.processSortName}</SelectItem>
            </SelectPopup>
          </Select>
        </div>

        {failed && (
          <Alert variant="warning">
            <AlertTitle>{ko.processUnavailable}</AlertTitle>
          </Alert>
        )}

        <div className="table-scroll">
          <Table variant="card" className="data-table">
            <TableHeader>
              <TableRow>
                <TableHead scope="col">{ko.processColPid}</TableHead>
                <TableHead scope="col">{ko.processColName}</TableHead>
                <TableHead scope="col">{ko.processColUser}</TableHead>
                <TableHead scope="col">{ko.processColState}</TableHead>
                <TableHead scope="col">{ko.processColCpu}</TableHead>
                <TableHead scope="col">{ko.processColMemory}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <ProcessRows processes={snapshot?.processes ?? []} />
            </TableBody>
          </Table>
        </div>
      </DialogPanel>
      <DialogFooter>
        <DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose>
      </DialogFooter>
    </>
  );
}

export function ProcessMonitorDialog({
  status,
  onSessionExpired,
  triggerLabel = ko.processViewAll,
}: {
  status?: ServerStatus | null;
  onSessionExpired?: () => void;
  triggerLabel?: string;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button type="button" variant="outline" size="sm" />}>
        <Activity size={14} aria-hidden="true" />
        {triggerLabel}
      </DialogTrigger>
      <DialogPopup className="containers-dialog-popup" showCloseButton={false}>
        {open ? <ProcessMonitorDialogBody status={status} onSessionExpired={onSessionExpired} /> : null}
      </DialogPopup>
    </Dialog>
  );
}

export function ProcessMonitorPanel({
  status,
  initialSnapshot,
  onSessionExpired,
}: {
  status?: ServerStatus | null;
  initialSnapshot?: ProcessSnapshot | null;
  onSessionExpired?: () => void;
}) {
  const [sort, setSort] = useState<ProcessSort>("memory");
  const isControlled = initialSnapshot !== undefined;
  const { snapshot: fetched, loading, failed, reload } = useProcesses({
    enabled: !isControlled,
    sort,
    query: "",
    limit: 6,
    pollMs: 5000,
    onSessionExpired,
  });
  const snapshot = isControlled ? initialSnapshot : fetched;

  return (
    <Card className="sx-widget-card dashboard-panel dashboard-process-panel">
      <CardHeader className="sx-widget-card-header flex-wrap">
        <CardTitle render={<h2 />}>
          <Activity size={18} />
          {ko.processesTitle}
          {snapshot && (
            <Badge variant="outline">
              {ko.processTotalLabel} {snapshot.total} · {ko.processRunningLabel} {snapshot.running}
            </Badge>
          )}
        </CardTitle>
        <div className="toolbar-actions">
          <Select
            items={[
              { value: "memory", label: ko.processSortMemory },
              { value: "cpu", label: ko.processSortCpu },
              { value: "pid", label: ko.processSortPid },
            ]}
            value={sort}
            onValueChange={(v) => v && setSort(v as ProcessSort)}
          >
            <SelectTrigger className="min-w-0 w-[124px]" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectPopup>
              <SelectItem value="memory">{ko.processSortMemory}</SelectItem>
              <SelectItem value="cpu">{ko.processSortCpu}</SelectItem>
              <SelectItem value="pid">{ko.processSortPid}</SelectItem>
            </SelectPopup>
          </Select>
          {!isControlled && (
            <Button type="button" variant="outline" size="sm" loading={loading} onClick={() => void reload()}>
              <RefreshCw size={14} />
              {ko.refreshStorage}
            </Button>
          )}
          <ProcessMonitorDialog status={status} onSessionExpired={onSessionExpired} />
        </div>
      </CardHeader>
      <CardPanel>
        {failed && <p className="empty-copy">{ko.processUnavailable}</p>}
        <div className="table-scroll">
          <Table variant="card" className="data-table">
            <TableHeader>
              <TableRow>
                <TableHead scope="col">{ko.processColPid}</TableHead>
                <TableHead scope="col">{ko.processColName}</TableHead>
                <TableHead scope="col">{ko.processColUser}</TableHead>
                <TableHead scope="col">{ko.processColState}</TableHead>
                <TableHead scope="col">{ko.processColCpu}</TableHead>
                <TableHead scope="col">{ko.processColMemory}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!snapshot ? (
                <TableRow>
                  <TableCell className="table-empty" colSpan={6}>
                    {ko.processLoading}
                  </TableCell>
                </TableRow>
              ) : (
                <ProcessRows processes={snapshot.processes.slice(0, 6)} />
              )}
            </TableBody>
          </Table>
        </div>
      </CardPanel>
    </Card>
  );
}
