import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, Play, RefreshCw, ShieldAlert, ShieldCheck } from "lucide-react";
import { Alert, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Progress } from "./components/ui/progress";
import { Switch } from "./components/ui/switch";
import { ko } from "./messages";
import { InfoCard, InfoRows } from "./system-information";

export type LynisFinding = {
  testId: string;
  severity: "warning" | "suggestion" | string;
  summary: string;
  details?: string;
  solution?: string;
};

export type LynisReport = {
  available: boolean;
  version?: string;
  hardeningIndex: number;
  auditedAt?: string;
  warningCount: number;
  suggestionCount: number;
  warnings: LynisFinding[];
  suggestions: LynisFinding[];
};

export type DebsecanFinding = {
  cve: string;
  package: string;
  installedVersion?: string;
  summary?: string;
  fixedInSuite: boolean;
  fixedNote?: string;
};

export type DebsecanReport = {
  available: boolean;
  suite?: string;
  auditedAt?: string;
  totalCves: number;
  fixableCves: number;
  affectedPackages: number;
  findings: DebsecanFinding[];
};

export type SecurityAuditSnapshot = {
  available: boolean;
  lynisInstalled: boolean;
  debsecanInstalled: boolean;
  running: boolean;
  runningTarget?: string;
  lastRunAt?: string;
  lastError?: string;
  lynis: LynisReport;
  debsecan: DebsecanReport;
  revision: number;
};

function formatDateTime(value?: string): string {
  if (!value) return "-";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString("ko-KR");
}

function errorForAudit(code: string): string {
  switch (code) {
    case "security_audit_busy":
      return ko.auditErrBusy;
    case "lynis_not_installed":
      return ko.auditErrMissingLynis;
    case "debsecan_not_installed":
      return ko.auditErrMissingDebsecan;
    default:
      return ko.auditErrFailed;
  }
}

export function useSecurityAudit(onSessionExpired: () => void) {
  const [snapshot, setSnapshot] = useState<SecurityAuditSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const res = await fetch("/api/security/audit", { signal: AbortSignal.timeout(8000) });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired();
        return;
      }
      if (!res.ok) {
        setFailed(true);
        return;
      }
      const next = (await res.json()) as SecurityAuditSnapshot;
      setSnapshot(next);
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [onSessionExpired]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const running = Boolean(snapshot?.running);
  useEffect(() => {
    const timer = setInterval(() => void refresh(), running ? 1500 : 18000);
    return () => clearInterval(timer);
  }, [running, refresh]);

  return { snapshot, setSnapshot, loading, failed, refresh };
}

export function SecurityAuditView({
  snapshot,
  loading = false,
  failed = false,
  busy = false,
  actionError = "",
  onRetry,
  onRunAudit,
}: {
  snapshot: SecurityAuditSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  actionError?: string;
  onRetry?: () => void;
  onRunAudit?: (target: "all" | "lynis" | "debsecan") => Promise<void>;
}) {
  const [lynisFilter, setLynisFilter] = useState<"all" | "warning" | "suggestion">("all");
  const [onlyFixable, setOnlyFixable] = useState(false);

  if (loading && !snapshot) {
    return (
      <InfoCard title={ko.auditTitle}>
        <p className="empty-copy">{ko.auditLoading}</p>
      </InfoCard>
    );
  }

  if (failed || !snapshot) {
    return (
      <InfoCard title={ko.auditTitle}>
        <div className="network-empty">
          <p>{ko.auditUnavailable}</p>
          {onRetry && (
            <Button size="sm" variant="outline" onClick={onRetry}>
              <RefreshCw size={14} /> {ko.retry}
            </Button>
          )}
        </div>
      </InfoCard>
    );
  }

  const locked = busy || snapshot.running;
  const lynis = snapshot.lynis;
  const debsecan = snapshot.debsecan;
  const lynisItems = [
    ...(lynisFilter === "suggestion" ? [] : lynis.warnings),
    ...(lynisFilter === "warning" ? [] : lynis.suggestions),
  ];
  const visibleCves = onlyFixable
    ? debsecan.findings.filter((item) => item.fixedInSuite)
    : debsecan.findings;

  return (
    <div className="audit-stack">
      {(actionError || snapshot.lastError) && (
        <Alert variant="error">
          <AlertTriangle size={16} />
          <AlertTitle>{actionError || errorForAudit(snapshot.lastError ?? "")}</AlertTitle>
        </Alert>
      )}

      {snapshot.running && (
        <Alert variant="info">
          <RefreshCw size={16} />
          <AlertTitle>{ko.auditRunningBanner}</AlertTitle>
        </Alert>
      )}

      <InfoCard title={ko.auditSummaryTitle}>
        <div className="network-card-badges">
          <Badge variant={snapshot.lynisInstalled ? "success" : "warning"}>
            Lynis · {snapshot.lynisInstalled ? ko.auditToolReady : ko.auditToolMissing}
          </Badge>
          <Badge variant={snapshot.debsecanInstalled ? "success" : "warning"}>
            debsecan · {snapshot.debsecanInstalled ? ko.auditToolReady : ko.auditToolMissing}
          </Badge>
        </div>

        <div className="audit-metrics">
          <div className="audit-score-box">
            <div className="audit-score-head">
              <span>{ko.auditLynisScore}</span>
              <strong>{lynis.available ? `${lynis.hardeningIndex} / 100` : "-"}</strong>
            </div>
            <Progress value={lynis.available ? lynis.hardeningIndex : 0} />
          </div>
          <InfoRows
            rows={[
              { label: ko.auditLastRun, value: formatDateTime(snapshot.lastRunAt) },
              { label: `${ko.auditLynisWarnings} / ${ko.auditLynisSuggestions}`, value: lynis.available ? `${lynis.warningCount} / ${lynis.suggestionCount}` : "-" },
              { label: `${ko.auditDebsecanFixable} / ${ko.auditDebsecanTotal}`, value: debsecan.available ? `${debsecan.fixableCves} / ${debsecan.totalCves}` : "-" },
            ]}
          />
        </div>

        <div className="button-row" style={{ marginTop: 12 }}>
          <Button disabled={locked || !snapshot.lynisInstalled || !snapshot.debsecanInstalled} onClick={() => void onRunAudit?.("all")}>
            <Play size={14} /> {ko.auditRunAll}
          </Button>
          <Button disabled={locked || !snapshot.lynisInstalled} variant="outline" onClick={() => void onRunAudit?.("lynis")}>
            <ShieldCheck size={14} /> {ko.auditRunLynis}
          </Button>
          <Button disabled={locked || !snapshot.debsecanInstalled} variant="outline" onClick={() => void onRunAudit?.("debsecan")}>
            <ShieldAlert size={14} /> {ko.auditRunDebsecan}
          </Button>
        </div>
      </InfoCard>

      <InfoCard title={ko.auditDebsecanTitle}>
        <div className="firewall-section-head">
          <label className="network-switch-row">
            <Switch checked={onlyFixable} onCheckedChange={(checked) => setOnlyFixable(Boolean(checked))} />
            <span>{ko.auditDebsecanOnlyFixable}</span>
          </label>
          <div className="button-row">
            {debsecan.fixableCves > 0 && (
              <a className="tls-link-btn" href="#/maintenance/updates">{ko.auditDebsecanGoUpdates}</a>
            )}
            <Badge variant={debsecan.fixableCves > 0 ? "warning" : "outline"}>
              {debsecan.available ? `${ko.auditDebsecanAffected} ${debsecan.affectedPackages}` : "-"}
            </Badge>
          </div>
        </div>

        {visibleCves.length === 0 ? (
          <p className="empty-copy">{ko.auditDebsecanNoFindings}</p>
        ) : (
          <ul className="audit-list">
            {visibleCves.slice(0, 60).map((item, idx) => (
              <li key={`${item.cve}-${item.package}-${idx}`} className="audit-item">
                <div className="audit-item-head">
                  <strong>{item.cve}</strong>
                  <code>{item.package}{item.installedVersion ? ` (${item.installedVersion})` : ""}</code>
                  <Badge variant={item.fixedInSuite ? "warning" : "outline"}>
                    {item.fixedInSuite ? ko.auditDebsecanFixableBadge : ko.auditDebsecanOpenBadge}
                  </Badge>
                </div>
                {item.summary && <p>{item.summary}</p>}
                {item.fixedNote && <small>{item.fixedNote}</small>}
              </li>
            ))}
          </ul>
        )}
      </InfoCard>

      <InfoCard title={ko.auditLynisTitle}>
        <div className="firewall-section-head">
          <div className="button-row">
            <Button size="sm" variant={lynisFilter === "all" ? "default" : "outline"} onClick={() => setLynisFilter("all")}>
              {ko.auditLynisFilterAll}
            </Button>
            <Button size="sm" variant={lynisFilter === "warning" ? "default" : "outline"} onClick={() => setLynisFilter("warning")}>
              {ko.auditLynisFilterWarning} ({lynis.warningCount})
            </Button>
            <Button size="sm" variant={lynisFilter === "suggestion" ? "default" : "outline"} onClick={() => setLynisFilter("suggestion")}>
              {ko.auditLynisFilterSuggestion} ({lynis.suggestionCount})
            </Button>
          </div>
          {lynis.version && <Badge variant="outline">Lynis {lynis.version}</Badge>}
        </div>

        {!lynis.available ? (
          <p className="empty-copy">{ko.auditLynisEmpty}</p>
        ) : lynisItems.length === 0 ? (
          <div className="audit-clean">
            <CheckCircle2 size={16} />
            <span>{ko.auditLynisNoMatch}</span>
          </div>
        ) : (
          <ul className="audit-list">
            {lynisItems.slice(0, 80).map((item, idx) => (
              <li key={`${item.testId}-${idx}`} className="audit-item">
                <div className="audit-item-head">
                  <Badge variant={item.severity === "warning" ? "warning" : "secondary"}>
                    {item.severity === "warning" ? ko.auditLynisWarnings : ko.auditLynisSuggestions}
                  </Badge>
                  <code>{item.testId}</code>
                </div>
                <p>{item.summary}</p>
                {(item.details || item.solution) && (
                  <small>{[item.details, item.solution].filter(Boolean).join(" · ")}</small>
                )}
              </li>
            ))}
          </ul>
        )}
      </InfoCard>
    </div>
  );
}

export function SecurityAuditSection({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const { snapshot, setSnapshot, loading, failed, refresh } = useSecurityAudit(onSessionExpired ?? (() => {}));
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");

  async function runAudit(target: "all" | "lynis" | "debsecan") {
    setBusy(true);
    setActionError("");
    try {
      const res = await fetch("/api/security/audit/run", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ target }),
        signal: AbortSignal.timeout(15000),
      });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        const body = (await res.json().catch(() => ({}))) as { error?: string };
        setActionError(errorForAudit(body.error ?? ""));
        return;
      }
      const next = (await res.json()) as SecurityAuditSnapshot;
      setSnapshot(next);
    } catch {
      setActionError(ko.auditErrFailed);
    } finally {
      setBusy(false);
    }
  }

  return (
    <SecurityAuditView
      snapshot={snapshot}
      loading={loading}
      failed={failed}
      busy={busy}
      actionError={actionError}
      onRetry={() => void refresh()}
      onRunAudit={runAudit}
    />
  );
}
