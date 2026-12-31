import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Download, RefreshCw, ScrollText, Search } from "lucide-react";
import { Alert, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardPanel } from "./components/ui/card";
import { Input } from "./components/ui/input";
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "./components/ui/select";
import { ko } from "./messages";
import { CopyButton, PageSkeleton, StatusKpiStrip } from "./ui-helpers";

export type LogSourceOption = {
  id: string;
  label: string;
};

export type LogEntry = {
  timestamp: string;
  unit: string;
  level: string;
  priority: number;
  message: string;
};

export type LogsSnapshot = {
  available: boolean;
  source: string;
  level: string;
  limit: number;
  sources: LogSourceOption[];
  entries: LogEntry[];
  truncated: boolean;
  observedAt: string;
};

const defaultSources: LogSourceOption[] = [
  { id: "all", label: "전체 시스템" },
  { id: "satronix-api", label: "Satronix API" },
  { id: "satronix-agent", label: "Satronix 에이전트" },
  { id: "ssh", label: "SSH" },
  { id: "smb", label: "SMB 파일 공유" },
  { id: "firewall", label: "방화벽" },
  { id: "network", label: "네트워크 · mDNS" },
  { id: "docker", label: "Docker" },
  { id: "updates", label: "보안 업데이트 · 점검" },
  { id: "kernel", label: "커널" },
];

const levelBadgeVariant: Record<string, "error" | "warning" | "outline"> = {
  emerg: "error",
  alert: "error",
  crit: "error",
  err: "error",
  warning: "warning",
};

const levelBadgeLabel: Record<string, string> = {
  emerg: "긴급",
  alert: "경보",
  crit: "치명",
  err: "오류",
  warning: "경고",
  notice: "알림",
  info: "정보",
  debug: "디버그",
};

function formatLogTime(ts: string): string {
  if (!ts) return "-";
  const date = new Date(ts);
  if (Number.isNaN(date.getTime())) return ts;
  return date.toLocaleString("ko-KR", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
}

function serializeLogs(entries: LogEntry[]): string {
  return entries.map((e) => `${e.timestamp} [${e.level}] ${e.unit}: ${e.message}`).join("\n");
}

export function LogCenterView({
  snapshot,
  loading = false,
  failed = false,
  source = "all",
  level = "all",
  limit = 200,
  query = "",
  onChangeSource,
  onChangeLevel,
  onChangeLimit,
  onChangeQuery,
  onRefresh,
}: {
  snapshot: LogsSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  source?: string;
  level?: string;
  limit?: number;
  query?: string;
  onChangeSource?: (v: string) => void;
  onChangeLevel?: (v: string) => void;
  onChangeLimit?: (v: number) => void;
  onChangeQuery?: (v: string) => void;
  onRefresh?: () => void;
}) {
  if (loading && !snapshot) {
    return <PageSkeleton cards={2} kpis={3} />;
  }

  const sources = snapshot?.sources?.length ? snapshot.sources : defaultSources;
  const sourceItems = sources.map((opt) => ({ value: opt.id, label: opt.label }));
  const levelItems = [
    { value: "all", label: ko.logLevelAll },
    { value: "err", label: ko.logLevelErr },
    { value: "warning", label: ko.logLevelWarning },
    { value: "info", label: ko.logLevelInfo },
  ];
  const limitItems = [
    { value: "100", label: "100줄" },
    { value: "200", label: "200줄" },
    { value: "500", label: "500줄" },
  ];
  const entries = snapshot?.entries ?? [];
  const errCount = entries.filter((e) => e.priority <= 3).length;
  const warnCount = entries.filter((e) => e.priority === 4).length;
  const serialized = serializeLogs(entries);

  function handleDownload() {
    if (!serialized) return;
    const blob = new Blob([serialized + "\n"], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `satronix-logs-${source}.log`;
    document.body.appendChild(anchor);
    anchor.click();
    document.body.removeChild(anchor);
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  return (
    <div className="config-stack">
      {failed && (
        <Alert variant="error">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.logUnavailable}</AlertTitle>
        </Alert>
      )}

      <StatusKpiStrip
        items={[
          { label: ko.logSource, value: sources.find((s) => s.id === source)?.label ?? source },
          { label: "조회된 로그", value: `${entries.length}건`, hint: snapshot?.truncated ? ko.logTruncatedNotice : undefined },
          { label: "오류 / 경고", value: `${errCount} / ${warnCount}` },
        ]}
      />

      <Card className="info-card">
        <CardPanel className="grid gap-4">
          <div className="log-toolbar">
            <label className="log-field">
              <span>{ko.logSource}</span>
              <Select items={sourceItems} value={source} onValueChange={(v) => v && onChangeSource?.(v)}>
                <SelectTrigger className="min-w-0 w-full"><SelectValue /></SelectTrigger>
                <SelectPopup>
                  {sourceItems.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>{opt.label}</SelectItem>
                  ))}
                </SelectPopup>
              </Select>
            </label>

            <label className="log-field">
              <span>{ko.logLevel}</span>
              <Select items={levelItems} value={level} onValueChange={(v) => v && onChangeLevel?.(v)}>
                <SelectTrigger className="min-w-0 w-full"><SelectValue /></SelectTrigger>
                <SelectPopup>
                  {levelItems.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>{opt.label}</SelectItem>
                  ))}
                </SelectPopup>
              </Select>
            </label>

            <label className="log-field">
              <span>{ko.logLimit}</span>
              <Select items={limitItems} value={String(limit)} onValueChange={(v) => v && onChangeLimit?.(Number(v))}>
                <SelectTrigger className="min-w-0 w-full"><SelectValue /></SelectTrigger>
                <SelectPopup>
                  {limitItems.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>{opt.label}</SelectItem>
                  ))}
                </SelectPopup>
              </Select>
            </label>

            <label className="log-field">
              <span>검색</span>
              <div className="search-input-shell">
                <Search size={14} className="search-input-icon" aria-hidden="true" />
                <Input
                  placeholder={ko.logSearchPlaceholder}
                  value={query}
                  onChange={(e) => onChangeQuery?.(e.target.value)}
                />
              </div>
            </label>

            <div className="log-actions-bar">
              <Button type="button" variant="outline" loading={loading} onClick={onRefresh}>
                <RefreshCw size={14} /> {ko.refreshStorage}
              </Button>
              {entries.length > 0 && (
                <>
                  <CopyButton value={serialized} label={ko.logCopyAll} variant="outline" size="default" />
                  <Button type="button" variant="outline" onClick={handleDownload}>
                    <Download size={14} /> {ko.logDownload}
                  </Button>
                </>
              )}
            </div>
          </div>

          {entries.length === 0 ? (
            <div className="network-empty">
              <ScrollText size={24} aria-hidden="true" />
              <p>{ko.logEmpty}</p>
            </div>
          ) : (
            <div className="log-stream-list" role="log" aria-live="polite">
              {entries.map((entry, idx) => (
                <div className="log-entry" key={`${entry.timestamp}-${idx}`}>
                  <span className="log-ts">{formatLogTime(entry.timestamp)}</span>
                  <Badge className="justify-center" variant={levelBadgeVariant[entry.level] ?? "outline"}>
                    {levelBadgeLabel[entry.level] ?? entry.level}
                  </Badge>
                  <span className="log-unit" title={entry.unit}>{entry.unit || "-"}</span>
                  <pre className="log-msg">{entry.message}</pre>
                </div>
              ))}
            </div>
          )}
        </CardPanel>
      </Card>
    </div>
  );
}

export function LogCenterPage({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const [source, setSource] = useState("all");
  const [level, setLevel] = useState("all");
  const [limit, setLimit] = useState(200);
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [snapshot, setSnapshot] = useState<LogsSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [query]);

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({
        source,
        level,
        limit: String(limit),
      });
      if (debouncedQuery) params.set("q", debouncedQuery);
      const res = await fetch(`/api/system/logs?${params.toString()}`, { cache: "no-store", signal: AbortSignal.timeout(8000) });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        setFailed(true);
        return;
      }
      setSnapshot((await res.json()) as LogsSnapshot);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [source, level, limit, debouncedQuery, onSessionExpired]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return (
    <LogCenterView
      snapshot={snapshot}
      loading={loading}
      failed={failed}
      source={source}
      level={level}
      limit={limit}
      query={query}
      onChangeSource={setSource}
      onChangeLevel={setLevel}
      onChangeLimit={setLimit}
      onChangeQuery={setQuery}
      onRefresh={() => void refresh()}
    />
  );
}
