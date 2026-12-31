import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, Check, CheckCircle2, Download, Power, RefreshCw } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardPanel } from "./components/ui/card";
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
import { Switch } from "./components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { ko } from "./messages";
import { triggerPowerTransition } from "./power-screen";
import { InfoCard, InfoRows } from "./system-information";
import { PageSkeleton, StatusKpiStrip } from "./ui-helpers";

export type UpdatePackage = {
  name: string;
  currentVersion?: string;
  candidateVersion: string;
  security: boolean;
  origin?: string;
};

export type UpdatesPolicy = {
  autoEnabled: boolean;
  cleanupUnused: boolean;
  autoReboot: boolean;
  rebootTime: string;
};

export type UpdatesSnapshot = {
  available: boolean;
  osName: string;
  osVersion: string;
  codename: string;
  architecture: string;
  unattendedInstalled: boolean;
  policy: UpdatesPolicy;
  pendingCount: number;
  securityPendingCount: number;
  packages: UpdatePackage[];
  rebootRequired: boolean;
  rebootPackages: string[];
  lastCheckAt?: string;
  lastAppliedAt?: string;
  lastUnattendedLog?: string;
  busy: boolean;
  busyAction?: string;
  progressPercent?: number;
  progressStage?: string;
  lastError?: string;
  configConflict: boolean;
  configIssue?: string;
  configDiff?: string;
  revision: number;
};

function formatDateTime(value?: string): string {
  if (!value) return "-";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString("ko-KR");
}

function errorForUpdates(code: string): string {
  switch (code) {
    case "invalid_reboot_time":
      return ko.updatesErrInvalidTime;
    case "security_updates_busy":
      return ko.updatesErrBusy;
    case "security_updates_config_changed":
      return ko.updatesErrConflict;
    default:
      return ko.updatesErrFailed;
  }
}

export function useSystemUpdates(onSessionExpired: () => void) {
  const [snapshot, setSnapshot] = useState<UpdatesSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const res = await fetch("/api/system/updates", { signal: AbortSignal.timeout(8000) });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired();
        return;
      }
      if (!res.ok) {
        setFailed(true);
        return;
      }
      const next = (await res.json()) as UpdatesSnapshot;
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

  const busy = Boolean(snapshot?.busy);
  useEffect(() => {
    const timer = setInterval(() => void refresh(), busy ? 1500 : 15000);
    return () => clearInterval(timer);
  }, [busy, refresh]);

  return { snapshot, setSnapshot, loading, failed, refresh };
}

function UpdatesProgressCard({
  action,
  progressPercent,
  progressStage,
}: {
  action: "apply" | "check";
  progressPercent?: number;
  progressStage?: string;
}) {
  const isApply = action === "apply";
  const stage = progressStage || "apt_update";
  const basePct =
    progressPercent && progressPercent > 0
      ? progressPercent
      : isApply
        ? stage === "verifying"
          ? 86
          : stage === "installing"
            ? 48
            : 14
        : stage === "simulate"
          ? 72
          : 18;

  const ceiling = isApply
    ? stage === "verifying"
      ? 96
      : stage === "installing"
        ? 82
        : 43
    : stage === "simulate"
      ? 94
      : 66;

  const [displayPct, setDisplayPct] = useState(basePct);

  useEffect(() => {
    setDisplayPct((prev) => Math.max(prev, basePct));
  }, [basePct]);

  useEffect(() => {
    const timer = window.setInterval(() => {
      setDisplayPct((prev) => {
        const floor = Math.max(prev, basePct);
        if (floor >= ceiling) return floor;
        return Math.min(ceiling, floor + 1);
      });
    }, 650);
    return () => window.clearInterval(timer);
  }, [basePct, ceiling]);

  const stages = isApply
    ? [
        { id: "apt_update", label: "패키지 저장소 동기화" },
        { id: "installing", label: "보안 업데이트 다운로드 및 설치" },
        { id: "verifying", label: "설치 결과 및 재부팅 여부 확인" },
      ]
    : [
        { id: "apt_update", label: "패키지 저장소 동기화" },
        { id: "simulate", label: "설치 가능한 보안 업데이트 분석" },
      ];

  const activeIdx = Math.max(
    0,
    stages.findIndex((s) => s.id === stage),
  );
  const currentStageText = stages[activeIdx]?.label ?? stages[0].label;

  return (
    <Card className="info-card sx-update-progress-card" role="status" aria-live="polite">
      <CardPanel className="sx-update-progress-body">
        <div className="sx-update-progress-head">
          <div className="sx-update-progress-title">
            <span className="sx-update-spinner-badge" aria-hidden="true">
              <RefreshCw size={16} className="sx-spin-icon" />
            </span>
            <div>
              <strong>{isApply ? ko.updatesBusyApply : ko.updatesBusyCheck}</strong>
              <p>{currentStageText}...</p>
            </div>
          </div>
          <span className="sx-update-pct">{displayPct}%</span>
        </div>

        <div
          className="sx-update-progress-track"
          role="progressbar"
          aria-label={isApply ? "보안 업데이트 설치 진행률" : "업데이트 확인 진행률"}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={displayPct}
        >
          <div className="sx-update-progress-fill" style={{ width: `${displayPct}%` }} />
        </div>

        <ol className="sx-update-stages">
          {stages.map((item, idx) => {
            const state = idx < activeIdx ? "done" : idx === activeIdx ? "active" : "pending";
            return (
              <li key={item.id} className={`sx-update-stage is-${state}`}>
                <span className="sx-update-stage-dot" aria-hidden="true">
                  {state === "done" ? <Check size={11} strokeWidth={2.6} /> : idx + 1}
                </span>
                <span>{item.label}</span>
              </li>
            );
          })}
        </ol>
      </CardPanel>
    </Card>
  );
}

export function SystemUpdatesView({
  snapshot,
  loading = false,
  failed = false,
  busy = false,
  activeOperation = null,
  actionError = "",
  notice = "",
  onRetry,
  onSavePolicy,
  onCheckUpdates,
  onApplyUpdates,
  onReboot,
}: {
  snapshot: UpdatesSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  activeOperation?: "apply" | "check" | null;
  actionError?: string;
  notice?: string;
  onRetry?: () => void;
  onSavePolicy?: (policy: UpdatesPolicy) => Promise<boolean>;
  onCheckUpdates?: () => Promise<void>;
  onApplyUpdates?: () => Promise<boolean>;
  onReboot?: () => Promise<boolean>;
}) {
  const [autoEnabled, setAutoEnabled] = useState(snapshot?.policy.autoEnabled ?? false);
  const [cleanupUnused, setCleanupUnused] = useState(snapshot?.policy.cleanupUnused ?? false);
  const [autoReboot, setAutoReboot] = useState(snapshot?.policy.autoReboot ?? false);
  const [rebootTime, setRebootTime] = useState(snapshot?.policy.rebootTime || "03:00");
  const [applyOpen, setApplyOpen] = useState(false);
  const [rebootOpen, setRebootOpen] = useState(false);

  useEffect(() => {
    if (!snapshot) return;
    setAutoEnabled(snapshot.policy.autoEnabled);
    setCleanupUnused(snapshot.policy.cleanupUnused);
    setAutoReboot(snapshot.policy.autoReboot);
    setRebootTime(snapshot.policy.rebootTime || "03:00");
  }, [
    snapshot?.policy.autoEnabled,
    snapshot?.policy.cleanupUnused,
    snapshot?.policy.autoReboot,
    snapshot?.policy.rebootTime,
    snapshot?.revision,
  ]);

  if (loading && !snapshot) {
    return <PageSkeleton cards={2} kpis={3} />;
  }

  if (failed || !snapshot) {
    return (
      <InfoCard title={ko.updatesSummaryTitle}>
        <div className="network-empty">
          <p>{ko.updatesUnavailable}</p>
          {onRetry && (
            <Button size="sm" variant="outline" onClick={onRetry}>
              <RefreshCw size={14} /> {ko.retry}
            </Button>
          )}
        </div>
      </InfoCard>
    );
  }

  const locked = busy || snapshot.busy;
  const timeValid = /^([01][0-9]|2[0-3]):([0-5][0-9])$/.test(rebootTime.trim());

  return (
    <div className="updates-stack">
      <StatusKpiStrip
        items={[
          { label: ko.updatesTypeSecurity, value: snapshot.securityPendingCount },
          { label: ko.updatesPendingLabel, value: snapshot.pendingCount },
          { label: ko.updatesPolicyTitle, value: snapshot.policy.autoEnabled ? "켜짐" : "꺼짐" },
        ]}
      />
      {(actionError || snapshot.lastError) && (
        <Alert variant="error">
          <AlertTriangle size={16} />
          <AlertTitle>{actionError || errorForUpdates(snapshot.lastError ?? "")}</AlertTitle>
        </Alert>
      )}

      {notice && !actionError && (
        <Alert variant="success">
          <CheckCircle2 size={16} />
          <AlertTitle>{notice}</AlertTitle>
        </Alert>
      )}

      {(snapshot.busy || activeOperation !== null) && (
        <UpdatesProgressCard
          action={
            (snapshot.busyAction === "apply" || activeOperation === "apply")
              ? "apply"
              : "check"
          }
          progressPercent={snapshot.progressPercent}
          progressStage={snapshot.progressStage}
        />
      )}

      {snapshot.rebootRequired && (
        <Alert variant="warning">
          <Power size={16} />
          <AlertTitle>{ko.updatesRebootTitle}</AlertTitle>
          <AlertDescription>
            <p>{ko.updatesRebootDesc}</p>
            {snapshot.rebootPackages.length > 0 && (
              <p className="updates-reboot-pkgs">
                <code>{snapshot.rebootPackages.join(", ")}</code>
              </p>
            )}
            <div className="button-row" style={{ marginTop: 10 }}>
              <Dialog open={rebootOpen} onOpenChange={setRebootOpen}>
                <DialogTrigger render={<Button disabled={locked} size="sm" variant="outline" />}>
                  <Power size={14} /> {ko.updatesRebootNow}
                </DialogTrigger>
                <DialogPopup>
                  <DialogHeader>
                    <DialogTitle>{ko.updatesRebootDialogTitle}</DialogTitle>
                    <DialogDescription>{ko.updatesRebootDialogDesc}</DialogDescription>
                  </DialogHeader>
                  <DialogFooter>
                    <DialogClose render={<Button type="button" variant="outline" />}>{ko.tlsCancel}</DialogClose>
                    <Button
                      disabled={locked}
                      type="button"
                      onClick={async () => {
                        const ok = await onReboot?.();
                        if (ok) setRebootOpen(false);
                      }}
                    >
                      {ko.updatesRebootNow}
                    </Button>
                  </DialogFooter>
                </DialogPopup>
              </Dialog>
            </div>
          </AlertDescription>
        </Alert>
      )}

      {snapshot.configConflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.updatesConflictTitle}</AlertTitle>
          <AlertDescription>
            <p>{ko.updatesConflictDesc}{snapshot.configIssue ? ` (${snapshot.configIssue})` : ""}</p>
            {snapshot.configDiff && <pre className="updates-code-block">{snapshot.configDiff}</pre>}
          </AlertDescription>
        </Alert>
      )}

      <InfoCard title={ko.updatesSummaryTitle}>
        <InfoRows
          rows={[
            { label: ko.updatesOsLabel, value: snapshot.osName },
            { label: ko.updatesArchLabel, value: snapshot.architecture },
            {
              label: ko.updatesPendingLabel,
              value: `${ko.updatesTypeSecurity} ${snapshot.securityPendingCount} · ${ko.auditLynisFilterAll} ${snapshot.pendingCount}`,
            },
            { label: ko.updatesLastCheckLabel, value: formatDateTime(snapshot.lastCheckAt) },
            { label: ko.updatesLastApplyLabel, value: formatDateTime(snapshot.lastAppliedAt) },
          ]}
        />
        <div className="button-row" style={{ marginTop: 14 }}>
          <Button disabled={locked} variant="outline" onClick={() => void onCheckUpdates?.()}>
            <RefreshCw size={14} /> {ko.updatesCheckAction}
          </Button>
          <Dialog open={applyOpen} onOpenChange={setApplyOpen}>
            <DialogTrigger render={<Button disabled={locked || snapshot.configConflict || !snapshot.unattendedInstalled} />}>
              <Download size={14} /> {ko.updatesApplyAction}
            </DialogTrigger>
            <DialogPopup>
              <DialogHeader>
                <DialogTitle>{ko.updatesApplyDialogTitle}</DialogTitle>
                <DialogDescription>{ko.updatesApplyDialogDesc}</DialogDescription>
              </DialogHeader>
              <DialogPanel>
                <InfoRows
                  rows={[
                    { label: ko.updatesPendingLabel, value: `${ko.updatesTypeSecurity} ${snapshot.securityPendingCount} · ${ko.auditLynisFilterAll} ${snapshot.pendingCount}` },
                  ]}
                />
              </DialogPanel>
              <DialogFooter>
                <DialogClose render={<Button type="button" variant="outline" />}>{ko.tlsCancel}</DialogClose>
                <Button
                  disabled={locked}
                  type="button"
                  onClick={async () => {
                    const ok = await onApplyUpdates?.();
                    if (ok) setApplyOpen(false);
                  }}
                >
                  {ko.updatesApplyAction}
                </Button>
              </DialogFooter>
            </DialogPopup>
          </Dialog>
        </div>
      </InfoCard>

      <InfoCard title={ko.updatesPolicyTitle}>
        <div className="network-form" style={{ marginTop: 0, paddingTop: 0, borderTop: 0 }}>
          <label className="network-switch-row">
            <Switch
              checked={autoEnabled}
              disabled={locked || snapshot.configConflict || !snapshot.unattendedInstalled}
              onCheckedChange={(checked) => setAutoEnabled(Boolean(checked))}
            />
            <span>{ko.updatesAutoToggle}</span>
          </label>

          <label className="network-switch-row">
            <Switch
              checked={cleanupUnused}
              disabled={locked || snapshot.configConflict || !snapshot.unattendedInstalled}
              onCheckedChange={(checked) => setCleanupUnused(Boolean(checked))}
            />
            <span>{ko.updatesCleanupToggle}</span>
          </label>

          <label className="network-switch-row">
            <Switch
              checked={autoReboot}
              disabled={locked || snapshot.configConflict || !snapshot.unattendedInstalled}
              onCheckedChange={(checked) => setAutoReboot(Boolean(checked))}
            />
            <span>{ko.updatesAutoRebootToggle}</span>
          </label>

          {autoReboot && (
            <div className="tls-policy-grid">
              <label className="network-input-group">
                <span>{ko.updatesRebootTimeLabel}</span>
                <Input
                  disabled={locked || snapshot.configConflict}
                  placeholder="03:00"
                  value={rebootTime}
                  onChange={(event) => setRebootTime(event.target.value)}
                />
              </label>
            </div>
          )}

          <div className="button-row">
            <Button
              disabled={locked || snapshot.configConflict || !snapshot.unattendedInstalled || (autoReboot && !timeValid)}
              onClick={() =>
                void onSavePolicy?.({
                  autoEnabled,
                  cleanupUnused,
                  autoReboot,
                  rebootTime: rebootTime.trim() || "03:00",
                })
              }
            >
              {ko.updatesSavePolicy}
            </Button>
          </div>
        </div>

        {snapshot.lastUnattendedLog && (
          <div className="updates-log-section">
            <h3>{ko.updatesLogTitle}</h3>
            <pre className="updates-code-block">{snapshot.lastUnattendedLog}</pre>
          </div>
        )}
      </InfoCard>

      <InfoCard title={ko.updatesTableTitle}>
        {snapshot.packages.length === 0 ? (
          <p className="empty-copy">{ko.updatesNonePending}</p>
        ) : (
          <div className="table-wrap">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{ko.updatesColPackage}</TableHead>
                  <TableHead>{ko.updatesColVersion}</TableHead>
                  <TableHead>{ko.updatesColType}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {snapshot.packages.map((pkg) => (
                  <TableRow key={pkg.name}>
                    <TableCell><code>{pkg.name}</code></TableCell>
                    <TableCell>
                      {pkg.currentVersion ? `${pkg.currentVersion} → ${pkg.candidateVersion}` : pkg.candidateVersion}
                    </TableCell>
                    <TableCell>
                      <Badge variant={pkg.security ? "warning" : "outline"}>
                        {pkg.security ? ko.updatesTypeSecurity : ko.updatesTypeNormal}
                      </Badge>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </InfoCard>
    </div>
  );
}

export function SystemUpdatesPage({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const { snapshot, setSnapshot, loading, failed, refresh } = useSystemUpdates(onSessionExpired ?? (() => {}));
  const [busy, setBusy] = useState(false);
  const [activeOperation, setActiveOperation] = useState<"apply" | "check" | null>(null);
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");

  async function runRequest(
    url: string,
    method: "POST" | "PUT",
    body: unknown,
    successNotice?: string,
    opKind: "apply" | "check" | null = null,
  ): Promise<boolean> {
    setBusy(true);
    if (opKind) setActiveOperation(opKind);
    setActionError("");
    setNotice("");
    try {
      const res = await fetch(url, {
        method,
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify(body ?? {}),
        signal: AbortSignal.timeout(20000),
      });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!res.ok) {
        const data = (await res.json().catch(() => ({}))) as { error?: string };
        setActionError(errorForUpdates(data.error ?? ""));
        return false;
      }
      const next = (await res.json()) as UpdatesSnapshot;
      if (url === "/api/system/reboot") {
        triggerPowerTransition("reboot");
      } else {
        setSnapshot(next);
      }
      if (successNotice) setNotice(successNotice);
      return true;
    } catch {
      setActionError(ko.updatesErrFailed);
      return false;
    } finally {
      setBusy(false);
      setActiveOperation(null);
    }
  }

  return (
    <SystemUpdatesView
      snapshot={snapshot}
      loading={loading}
      failed={failed}
      busy={busy}
      activeOperation={activeOperation}
      actionError={actionError}
      notice={notice}
      onRetry={() => void refresh()}
      onSavePolicy={(policy) =>
        runRequest("/api/system/updates/policy", "PUT", policy, ko.updatesPolicySaved)
      }
      onCheckUpdates={async () => {
        await runRequest("/api/system/updates/check", "POST", {}, undefined, "check");
      }}
      onApplyUpdates={() =>
        runRequest("/api/system/updates/apply", "POST", {}, undefined, "apply")
      }
      onReboot={() =>
        runRequest("/api/system/reboot", "POST", {}, ko.updatesRebootTriggered)
      }
    />
  );
}
