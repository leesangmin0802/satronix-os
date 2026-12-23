import { useCallback, useEffect, useState, type ChangeEvent } from "react";
import { AlertTriangle, CheckCircle2, Download, RefreshCw, RotateCcw, ShieldAlert, Upload } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Checkbox } from "./components/ui/checkbox";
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
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { Textarea } from "./components/ui/textarea";
import { ko } from "./messages";
import type { ServerStatus } from "./server-status";
import { InfoCard, InfoRows } from "./system-information";
import { PageSkeleton } from "./ui-helpers";

export type ConfigSummary = {
  available: boolean;
  hostname: string;
  architecture: string;
  sensitiveExcluded: boolean;
  counts: Record<string, number>;
  sections: string[];
};

export type SectionPreview = {
  section: string;
  summary: string;
};

export type ConfigBundle = {
  format: string;
  version: number;
  product: string;
  architecture: string;
  hostname: string;
  exportedAt: string;
  checksumSha256: string;
  settings: Record<string, unknown>;
};

export type ValidateResult = {
  valid: boolean;
  format?: string;
  version?: number;
  checksumValid: boolean;
  architecture?: string;
  sourceHostname?: string;
  exportedAt?: string;
  presentSections: string[];
  previews: SectionPreview[];
  warnings: string[];
  errors: string[];
  bundle?: ConfigBundle;
};

export type RestoreSectionResult = {
  section: string;
  status: "applied" | "skipped" | "warning" | "failed" | string;
  message: string;
  details?: string[];
};

export type RestoreResult = {
  restoredAt: string;
  results: RestoreSectionResult[];
};

const sectionLabels: Record<string, string> = {
  network: ko.configSecNetwork,
  firewall: ko.configSecFirewall,
  tls: ko.configSecTls,
  system: ko.configSecSystem,
  updates: ko.configSecUpdates,
  sharing: ko.configSecSharing,
  fileServices: ko.configSecFileServices,
  docker: ko.configSecDocker,
  backup: ko.configSecBackup,
};

function restoreStatusLabel(status: string): { label: string; variant: "success" | "warning" | "error" | "outline" } {
  switch (status) {
    case "applied":
      return { label: ko.configStatusApplied, variant: "success" };
    case "warning":
      return { label: ko.configStatusWarning, variant: "warning" };
    case "failed":
      return { label: ko.configStatusFailed, variant: "error" };
    default:
      return { label: ko.configStatusSkipped, variant: "outline" };
  }
}

export function useConfigSummary(onSessionExpired: () => void) {
  const [summary, setSummary] = useState<ConfigSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const res = await fetch("/api/system/config/summary", { signal: AbortSignal.timeout(8000) });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired();
        return;
      }
      if (!res.ok) {
        setFailed(true);
        return;
      }
      setSummary((await res.json()) as ConfigSummary);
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

  return { summary, loading, failed, refresh };
}

export function SettingsBackupView({
  summary,
  loading = false,
  failed = false,
  busy = false,
  actionError = "",
  notice = "",
  rawJson = "",
  validation = null,
  selectedSections = [],
  restoreResult = null,
  onRetry,
  onExport,
  onChangeRawJson,
  onToggleSection,
  onValidate,
  onRestore,
}: {
  summary: ConfigSummary | null;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  actionError?: string;
  notice?: string;
  rawJson?: string;
  validation?: ValidateResult | null;
  selectedSections?: string[];
  restoreResult?: RestoreResult | null;
  onRetry?: () => void;
  onExport?: () => Promise<void>;
  onChangeRawJson?: (value: string) => void;
  onToggleSection?: (section: string, checked: boolean) => void;
  onValidate?: () => Promise<void>;
  onRestore?: () => Promise<boolean>;
}) {
  const [restoreOpen, setRestoreOpen] = useState(false);

  if (loading && !summary) {
    return <PageSkeleton cards={2} kpis={0} />;
  }

  if (failed || !summary) {
    return (
      <InfoCard title={ko.configExportCardTitle}>
        <div className="network-empty">
          <p>{ko.configUnavailable}</p>
          {onRetry && (
            <Button size="sm" variant="outline" onClick={onRetry}>
              <RefreshCw size={14} /> {ko.retry}
            </Button>
          )}
        </div>
      </InfoCard>
    );
  }

  function handleFileUpload(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") {
        onChangeRawJson?.(reader.result);
      }
    };
    reader.readAsText(file);
  }

  return (
    <div className="config-stack">
      {actionError && (
        <Alert variant="error">
          <AlertTriangle size={16} />
          <AlertTitle>{actionError}</AlertTitle>
        </Alert>
      )}

      {notice && !actionError && (
        <Alert variant="success">
          <CheckCircle2 size={16} />
          <AlertTitle>{notice}</AlertTitle>
        </Alert>
      )}

      <InfoCard title={ko.configExportCardTitle}>
        <p className="field-hint">{ko.configExportCardDesc}</p>
        <InfoRows
          rows={[
            { label: ko.configHostnameLabel, value: summary.hostname },
            { label: ko.architecture, value: summary.architecture },
            { label: ko.configSectionSelectTitle, value: summary.sections.map((s) => sectionLabels[s] ?? s).join(", ") },
          ]}
        />
        <Alert variant="info" className="mt-3">
          <ShieldAlert size={16} />
          <AlertDescription>{ko.configSensitiveNotice}</AlertDescription>
        </Alert>
        <div className="button-row" style={{ marginTop: 14 }}>
          <Button disabled={busy} onClick={() => void onExport?.()}>
            <Download size={14} /> {ko.configExportBtn}
          </Button>
        </div>
      </InfoCard>

      <InfoCard title={ko.configRestoreCardTitle}>
        <div className="tls-tab-form" style={{ paddingTop: 0 }}>
          <label className="network-input-group">
            <span className="tls-pem-head">
              <span>{ko.configRawJsonLabel}</span>
              <label className="tls-file-picker">
                <input accept=".json,application/json,text/plain" type="file" onChange={handleFileUpload} />
                <span>{ko.configFileLabel}</span>
              </label>
            </span>
            <Textarea
              disabled={busy}
              placeholder='{"format":"satronix-config-v1","version":1,...}'
              rows={6}
              value={rawJson}
              onChange={(event) => onChangeRawJson?.(event.target.value)}
            />
          </label>
          <div className="button-row">
            <Button disabled={busy || !rawJson.trim()} variant="outline" onClick={() => void onValidate?.()}>
              <Upload size={14} /> {ko.configValidateBtn}
            </Button>
          </div>
        </div>

        {validation && (
          <div className="config-validation-box">
            <div className="network-card-badges">
              <Badge variant={validation.valid ? "success" : "error"}>
                {validation.valid ? ko.configValidBadge : ko.configInvalidBadge}
              </Badge>
              <Badge variant={validation.checksumValid ? "success" : "error"}>
                {validation.checksumValid ? ko.configChecksumValid : ko.configChecksumInvalid}
              </Badge>
              {validation.sourceHostname && <Badge variant="outline">{validation.sourceHostname}</Badge>}
              {validation.architecture && <Badge variant="outline">{validation.architecture}</Badge>}
            </div>

            {validation.errors.length > 0 && (
              <Alert variant="error">
                <AlertTriangle size={16} />
                <AlertTitle>{ko.configErrorsTitle}</AlertTitle>
                <AlertDescription>
                  <ul className="smart-reason-list">
                    {validation.errors.map((err, i) => <li key={i}>{err}</li>)}
                  </ul>
                </AlertDescription>
              </Alert>
            )}

            {validation.warnings.length > 0 && (
              <Alert variant="warning">
                <AlertTriangle size={16} />
                <AlertTitle>{ko.configWarningsTitle}</AlertTitle>
                <AlertDescription>
                  <ul className="smart-reason-list">
                    {validation.warnings.map((w, i) => <li key={i}>{w}</li>)}
                  </ul>
                </AlertDescription>
              </Alert>
            )}

            {validation.previews.length > 0 && (
              <div className="config-section-list">
                <h3>{ko.configSectionSelectTitle}</h3>
                {validation.previews.map((item) => {
                  const checked = selectedSections.includes(item.section);
                  return (
                    <label key={item.section} className="config-section-row">
                      <Checkbox
                        checked={checked}
                        disabled={busy || !validation.valid}
                        onCheckedChange={(val) => onToggleSection?.(item.section, Boolean(val))}
                      />
                      <div>
                        <strong>{sectionLabels[item.section] ?? item.section}</strong>
                        <small>{item.summary}</small>
                      </div>
                    </label>
                  );
                })}
              </div>
            )}

            {validation.valid && (
              <div className="button-row">
                <Dialog open={restoreOpen} onOpenChange={setRestoreOpen}>
                  <DialogTrigger render={<Button disabled={busy || selectedSections.length === 0} />}>
                    {ko.configRestoreBtn}
                  </DialogTrigger>
                  <DialogPopup>
                    <DialogHeader>
                      <DialogTitle>{ko.configRestoreDialogTitle}</DialogTitle>
                      <DialogDescription>{ko.configRestoreDialogDesc}</DialogDescription>
                    </DialogHeader>
                    <DialogPanel>
                      <InfoRows
                        rows={[
                          { label: ko.configSectionSelectTitle, value: selectedSections.map((s) => sectionLabels[s] ?? s).join(", ") },
                        ]}
                      />
                    </DialogPanel>
                    <DialogFooter>
                      <DialogClose render={<Button type="button" variant="outline" />}>{ko.tlsCancel}</DialogClose>
                      <Button
                        disabled={busy}
                        type="button"
                        onClick={async () => {
                          const ok = await onRestore?.();
                          if (ok) setRestoreOpen(false);
                        }}
                      >
                        {ko.configRestoreBtn}
                      </Button>
                    </DialogFooter>
                  </DialogPopup>
                </Dialog>
              </div>
            )}
          </div>
        )}

        {restoreResult && (
          <div className="config-results">
            <h3>{ko.configResultTitle}</h3>
            <div className="table-wrap">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{ko.configResultColSection}</TableHead>
                    <TableHead>{ko.configResultColStatus}</TableHead>
                    <TableHead>{ko.configResultColMessage}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {restoreResult.results.map((r) => {
                    const st = restoreStatusLabel(r.status);
                    return (
                      <TableRow key={r.section}>
                        <TableCell><strong>{sectionLabels[r.section] ?? r.section}</strong></TableCell>
                        <TableCell><Badge variant={st.variant}>{st.label}</Badge></TableCell>
                        <TableCell>
                          <span>{r.message}</span>
                          {r.details && r.details.length > 0 && (
                            <div className="config-detail-notes">{r.details.join(" · ")}</div>
                          )}
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          </div>
        )}
      </InfoCard>
    </div>
  );
}

export function SettingsBackupPage({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const { summary, loading, failed, refresh } = useConfigSummary(onSessionExpired ?? (() => {}));
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");
  const [rawJson, setRawJson] = useState("");
  const [validation, setValidation] = useState<ValidateResult | null>(null);
  const [selectedSections, setSelectedSections] = useState<string[]>([]);
  const [restoreResult, setRestoreResult] = useState<RestoreResult | null>(null);

  async function handleExport() {
    setBusy(true);
    setActionError("");
    setNotice("");
    try {
      const res = await fetch("/api/system/config/export?download=1", { signal: AbortSignal.timeout(15000) });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        setActionError(ko.configErrFailed);
        return;
      }
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `satronix-config-${new Date().toISOString().slice(0, 10)}.json`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      setNotice(ko.configExportSuccess);
    } catch {
      setActionError(ko.configErrFailed);
    } finally {
      setBusy(false);
    }
  }

  async function handleValidate() {
    setBusy(true);
    setActionError("");
    setNotice("");
    setRestoreResult(null);
    try {
      const res = await fetch("/api/system/config/validate", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ rawJson }),
        signal: AbortSignal.timeout(15000),
      });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        setActionError(ko.configErrInvalidBundle);
        return;
      }
      const next = (await res.json()) as ValidateResult;
      setValidation(next);
      setSelectedSections(next.valid ? next.presentSections : []);
    } catch {
      setActionError(ko.configErrFailed);
    } finally {
      setBusy(false);
    }
  }

  async function handleRestore(): Promise<boolean> {
    if (!validation?.bundle) return false;
    setBusy(true);
    setActionError("");
    setNotice("");
    try {
      const res = await fetch("/api/system/config/restore", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ bundle: validation.bundle, sections: selectedSections }),
        signal: AbortSignal.timeout(30000),
      });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!res.ok) {
        setActionError(ko.configErrInvalidBundle);
        return false;
      }
      setRestoreResult((await res.json()) as RestoreResult);
      void refresh();
      return true;
    } catch {
      setActionError(ko.configErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return (
    <SettingsBackupView
      summary={summary}
      loading={loading}
      failed={failed}
      busy={busy}
      actionError={actionError}
      notice={notice}
      rawJson={rawJson}
      validation={validation}
      selectedSections={selectedSections}
      restoreResult={restoreResult}
      onRetry={() => void refresh()}
      onExport={handleExport}
      onChangeRawJson={(v) => {
        setRawJson(v);
        setValidation(null);
        setRestoreResult(null);
      }}
      onToggleSection={(section, checked) => {
        setSelectedSections((prev) =>
          checked ? (prev.includes(section) ? prev : [...prev, section]) : prev.filter((item) => item !== section),
        );
      }}
      onValidate={handleValidate}
      onRestore={handleRestore}
    />
  );
}

export function SystemResetView({
  hostname = "",
  busy = false,
  actionError = "",
  onReset,
}: {
  hostname?: string;
  busy?: boolean;
  actionError?: string;
  onReset?: (confirmation: string, currentPassword: string) => Promise<boolean>;
}) {
  const [dialogOpen, setDialogOpen] = useState(false);
  const [confirmation, setConfirmation] = useState("");
  const [currentPassword, setCurrentPassword] = useState("");
  const trimmed = confirmation.trim();
  const matched = trimmed !== "" && (trimmed === "INITIALIZE" || (hostname !== "" && trimmed === hostname));
  const readyToReset = matched && currentPassword.length > 0;

  return (
    <div className="config-stack">
      {actionError && (
        <Alert variant="error">
          <AlertTriangle size={16} />
          <AlertTitle>{actionError}</AlertTitle>
        </Alert>
      )}

      <Alert variant="warning">
        <RotateCcw size={16} />
        <AlertTitle>{ko.resetWarningTitle}</AlertTitle>
        <AlertDescription>{ko.resetWarningDesc}</AlertDescription>
      </Alert>

      <div className="reset-scope-grid">
        <InfoCard title={ko.resetScopeResetTitle}>
          <ul className="smart-reason-list">
            <li>{ko.resetItemAdmin}</li>
            <li>{ko.resetItemSecurity}</li>
            <li>{ko.resetItemNetwork}</li>
            <li>{ko.resetItemServices}</li>
          </ul>
        </InfoCard>

        <InfoCard title={ko.resetScopePreservedTitle}>
          <ul className="smart-reason-list">
            <li>{ko.resetPreservedOs}</li>
            <li>{ko.resetPreservedVolumes}</li>
            <li>{ko.resetPreservedBackupDisk}</li>
            <li>{ko.resetPreservedAccess}</li>
          </ul>
        </InfoCard>
      </div>

      <InfoCard title={ko.systemReset}>
        <div className="button-row">
          <Dialog open={dialogOpen} onOpenChange={(open) => { setDialogOpen(open); if (!open) { setCurrentPassword(""); setConfirmation(""); } }}>
            <DialogTrigger render={<Button disabled={busy} variant="destructive" />}>
              <RotateCcw size={14} /> {ko.resetActionBtn}
            </DialogTrigger>
            <DialogPopup>
              <DialogHeader>
                <DialogTitle>{ko.resetDialogTitle}</DialogTitle>
                <DialogDescription>{ko.resetDialogDesc}</DialogDescription>
              </DialogHeader>
              <DialogPanel className="grid gap-3">
                <label className="network-input-group">
                  <span>{ko.resetConfirmInputLabel}</span>
                  <Input
                    disabled={busy}
                    placeholder={hostname ? `INITIALIZE / ${hostname}` : ko.resetConfirmPlaceholder}
                    value={confirmation}
                    onChange={(event) => setConfirmation(event.target.value)}
                  />
                </label>
                <label className="network-input-group">
                  <span>{ko.resetPasswordLabel}</span>
                  <Input
                    disabled={busy}
                    type="password"
                    autoComplete="current-password"
                    placeholder={ko.resetPasswordPlaceholder}
                    value={currentPassword}
                    onChange={(event) => setCurrentPassword(event.target.value)}
                  />
                </label>
              </DialogPanel>
              <DialogFooter>
                <DialogClose render={<Button type="button" variant="outline" />}>{ko.tlsCancel}</DialogClose>
                <Button
                  disabled={busy || !readyToReset}
                  type="button"
                  variant="destructive"
                  onClick={async () => {
                    const ok = await onReset?.(trimmed, currentPassword);
                    if (ok) {
                      setCurrentPassword("");
                      setConfirmation("");
                      setDialogOpen(false);
                    }
                  }}
                >
                  {ko.resetActionBtn}
                </Button>
              </DialogFooter>
            </DialogPopup>
          </Dialog>
        </div>
      </InfoCard>
    </div>
  );
}

export function SystemResetPage({
  status,
  onSessionExpired,
}: {
  status: ServerStatus | null;
  onSessionExpired?: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");

  async function handleReset(confirmation: string, currentPassword: string): Promise<boolean> {
    setBusy(true);
    setActionError("");
    try {
      const res = await fetch("/api/system/reset", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ confirmation, currentPassword }),
        signal: AbortSignal.timeout(30000),
      });
      if (res.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!res.ok) {
        const data = (await res.json().catch(() => ({}))) as { error?: string };
        if (data.error === "reset_password_invalid") {
          setActionError(ko.resetErrInvalidPassword);
        } else if (data.error === "login_locked") {
          setActionError(ko.loginLocked);
        } else if (data.error === "reset_confirmation_mismatch") {
          setActionError(ko.resetErrConfirmMismatch);
        } else {
          setActionError(ko.resetErrFailed);
        }
        return false;
      }
      onSessionExpired?.();
      return true;
    } catch {
      setActionError(ko.resetErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return (
    <SystemResetView
      hostname={status?.hostname ?? ""}
      busy={busy}
      actionError={actionError}
      onReset={handleReset}
    />
  );
}
