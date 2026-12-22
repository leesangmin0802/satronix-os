import { useCallback, useEffect, useState, type ChangeEvent, type FormEvent } from "react";
import { AlertTriangle, CheckCircle2, FileKey2, Globe, Lock, RefreshCw, RotateCcw, ShieldCheck } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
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
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { Textarea } from "./components/ui/textarea";
import { ko } from "./messages";
import { InfoCard, InfoRows } from "./system-information";

export type TLSCertificateInfo = {
  present: boolean;
  source?: "self_signed" | "custom" | "letsencrypt" | string;
  subject?: string;
  issuer?: string;
  dnsNames?: string[];
  ipAddresses?: string[];
  notBefore?: string;
  notAfter?: string;
  fingerprintSha256?: string;
  selfSigned?: boolean;
};

export type TLSACMEConfig = {
  autoRenew: boolean;
  domain?: string;
  email?: string;
  staging: boolean;
  lastAttempt?: string;
  lastSuccess?: string;
  lastError?: string;
};

export type TLSPendingState = {
  previousEnabled: boolean;
  previousPort?: number;
  targetEnabled: boolean;
  targetPort: number;
  appliedAt: string;
  deadline: string;
  secondsRemaining: number;
  applying: boolean;
  lastError?: string;
};

export type TLSSnapshot = {
  available: boolean;
  enabled: boolean;
  httpsPort: number;
  redirectHttp: boolean;
  certificate: TLSCertificateInfo;
  acme: TLSACMEConfig;
  pending?: TLSPendingState | null;
  issuing: boolean;
  configConflict: boolean;
  configIssue?: string;
  lastRollbackReason?: string;
  revision: number;
};

async function readTLSErrorCode(response: Response): Promise<string> {
  try {
    const payload = (await response.json()) as { error?: string };
    return payload.error ?? "";
  } catch {
    return "";
  }
}

function messageForTLSError(code: string): string {
  switch (code) {
    case "invalid_https_port":
      return ko.tlsErrInvalidPort;
    case "https_port_reserved":
      return ko.tlsErrReservedPort;
    case "invalid_domain":
      return ko.tlsErrInvalidDomain;
    case "invalid_email":
      return ko.tlsErrInvalidEmail;
    case "tls_certificate_invalid":
      return ko.tlsErrCertInvalid;
    case "tls_certificate_expired":
      return ko.tlsErrCertExpired;
    case "tls_certificate_required":
      return ko.tlsErrCertRequired;
    case "tls_pending_confirmation":
    case "tls_not_pending":
      return ko.tlsErrPending;
    case "tls_config_changed":
      return ko.tlsErrConflict;
    case "tls_applying":
    case "tls_busy":
      return ko.tlsErrBusy;
    case "acme_register_failed":
      return ko.tlsErrAcmeRegister;
    case "acme_order_failed":
      return ko.tlsErrAcmeOrder;
    case "acme_authorization_failed":
    case "acme_challenge_unavailable":
    case "acme_challenge_failed":
      return ko.tlsErrAcmeChallenge;
    case "acme_finalize_failed":
      return ko.tlsErrAcmeFinalize;
    default:
      return ko.tlsErrFailed;
  }
}

function certSourceLabel(source?: string): string {
  switch (source) {
    case "self_signed":
      return ko.tlsSourceSelfSigned;
    case "custom":
      return ko.tlsSourceCustom;
    case "letsencrypt":
      return ko.tlsSourceLetsEncrypt;
    default:
      return ko.tlsNoCertBadge;
  }
}

function formatDateTime(value?: string): string {
  if (!value) return "-";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleString("ko-KR");
}

function buildTargetHTTPSURL(port: number): string {
  if (typeof window === "undefined") {
    return port === 443 ? "https://satronix.local" : `https://satronix.local:${port}`;
  }
  const host = window.location.hostname || "satronix.local";
  const formattedHost = host.includes(":") && !host.startsWith("[") ? `[${host}]` : host;
  return port === 443 ? `https://${formattedHost}` : `https://${formattedHost}:${port}`;
}

export function useTLS(onSessionExpired: () => void) {
  const [snapshot, setSnapshot] = useState<TLSSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/security/tls", { signal: AbortSignal.timeout(8000) });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired();
        return;
      }
      if (!response.ok) {
        setFailed(true);
        return;
      }
      const next = (await response.json()) as TLSSnapshot;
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

  const fastPoll = Boolean(snapshot?.pending || snapshot?.issuing);
  useEffect(() => {
    const intervalMs = fastPoll ? 1500 : 12000;
    const timer = setInterval(() => void refresh(), intervalMs);
    return () => clearInterval(timer);
  }, [fastPoll, refresh]);

  return { snapshot, setSnapshot, loading, failed, refresh };
}

export function TLSView({
  snapshot,
  loading = false,
  failed = false,
  busy = false,
  actionError = "",
  notice = "",
  onRetry,
  onApplyPolicy,
  onConfirm,
  onRollback,
  onGenerateSelfSigned,
  onUploadCustom,
  onSaveACMEConfig,
  onIssueACME,
}: {
  snapshot: TLSSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  actionError?: string;
  notice?: string;
  onRetry?: () => void;
  onApplyPolicy?: (payload: { enabled: boolean; httpsPort: number; redirectHttp: boolean }) => Promise<boolean>;
  onConfirm?: () => Promise<void>;
  onRollback?: () => Promise<void>;
  onGenerateSelfSigned?: (payload: { commonName?: string; days?: number }) => Promise<boolean>;
  onUploadCustom?: (payload: { certificatePem: string; privateKeyPem: string }) => Promise<boolean>;
  onSaveACMEConfig?: (payload: { autoRenew: boolean; domain?: string; email?: string; staging: boolean }) => Promise<boolean>;
  onIssueACME?: (payload: { domain: string; email?: string; staging: boolean; autoRenew: boolean }) => Promise<boolean>;
}) {
  const [enabled, setEnabled] = useState(snapshot?.enabled ?? false);
  const [httpsPortText, setHttpsPortText] = useState(String(snapshot?.httpsPort ?? 443));
  const [redirectHttp, setRedirectHttp] = useState(snapshot?.redirectHttp ?? false);
  const [policyConfirmOpen, setPolicyConfirmOpen] = useState(false);

  const [commonName, setCommonName] = useState("");
  const [validDays, setValidDays] = useState("365");

  const [certPem, setCertPem] = useState("");
  const [keyPem, setKeyPem] = useState("");

  const [acmeDomain, setAcmeDomain] = useState(snapshot?.acme.domain ?? "");
  const [acmeEmail, setAcmeEmail] = useState(snapshot?.acme.email ?? "");
  const [acmeStaging, setAcmeStaging] = useState(snapshot?.acme.staging ?? false);
  const [acmeAutoRenew, setAcmeAutoRenew] = useState(snapshot?.acme.autoRenew ?? false);

  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    if (!snapshot) return;
    setEnabled(snapshot.enabled);
    setHttpsPortText(String(snapshot.httpsPort || 443));
    setRedirectHttp(snapshot.redirectHttp);
    setAcmeDomain(snapshot.acme.domain ?? "");
    setAcmeEmail(snapshot.acme.email ?? "");
    setAcmeStaging(snapshot.acme.staging);
    setAcmeAutoRenew(snapshot.acme.autoRenew);
  }, [
    snapshot?.enabled,
    snapshot?.httpsPort,
    snapshot?.redirectHttp,
    snapshot?.acme.domain,
    snapshot?.acme.email,
    snapshot?.acme.staging,
    snapshot?.acme.autoRenew,
    snapshot?.revision,
  ]);

  useEffect(() => {
    if (!snapshot?.pending) return;
    setNowMs(Date.now());
    const timer = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [snapshot?.pending?.deadline]);

  if (loading && !snapshot) {
    return (
      <InfoCard title={ko.firewallHttpsTitle}>
        <p className="empty-copy">{ko.tlsLoading}</p>
      </InfoCard>
    );
  }

  if (failed || !snapshot) {
    return (
      <InfoCard title={ko.firewallHttpsTitle}>
        <div className="network-empty">
          <p>{ko.tlsUnavailable}</p>
          {onRetry && (
            <Button size="sm" variant="outline" onClick={onRetry}>
              <RefreshCw size={14} /> {ko.retry}
            </Button>
          )}
        </div>
      </InfoCard>
    );
  }

  const pending = snapshot.pending ?? null;
  const remainingSeconds = pending
    ? Math.max(0, Math.ceil((new Date(pending.deadline).getTime() - nowMs) / 1000))
    : 0;
  const parsedPort = Number.parseInt(httpsPortText.trim(), 10);
  const validPort = Number.isInteger(parsedPort) && (parsedPort === 443 || (parsedPort >= 1024 && parsedPort <= 65535));
  const controlsLocked = busy || snapshot.configConflict || Boolean(pending) || snapshot.issuing;
  const cert = snapshot.certificate;
  const sans = [...(cert.dnsNames ?? []), ...(cert.ipAddresses ?? [])];
  const targetHttpsUrl = pending ? buildTargetHTTPSURL(pending.targetPort) : "";

  function handleFileRead(target: "cert" | "key") {
    return (event: ChangeEvent<HTMLInputElement>) => {
      const file = event.target.files?.[0];
      if (!file) return;
      const reader = new FileReader();
      reader.onload = () => {
        if (typeof reader.result === "string") {
          if (target === "cert") setCertPem(reader.result);
          else setKeyPem(reader.result);
        }
      };
      reader.readAsText(file);
    };
  }

  return (
    <div className="tls-stack">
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

      {snapshot.lastRollbackReason && (
        <Alert variant="warning">
          <RotateCcw size={16} />
          <AlertTitle>{ko.tlsLastRollbackNotice}</AlertTitle>
        </Alert>
      )}

      {snapshot.issuing && (
        <Alert variant="info">
          <RefreshCw size={16} />
          <AlertTitle>{ko.tlsAcmeIssuing}</AlertTitle>
        </Alert>
      )}

      {snapshot.configConflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.tlsConflictTitle}</AlertTitle>
          <AlertDescription>
            {ko.tlsConflictDesc}
            {snapshot.configIssue ? ` (${snapshot.configIssue})` : ""}
          </AlertDescription>
        </Alert>
      )}

      {pending && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>
            {ko.tlsPendingTitle} ({remainingSeconds}s)
          </AlertTitle>
          <AlertDescription>
            <p>{ko.tlsPendingDesc}</p>
            <InfoRows
              rows={[
                { label: ko.tlsPendingPortLabel, value: pending.targetEnabled ? `HTTPS ${pending.targetPort}/tcp` : "HTTP 전용 (HTTPS 꺼짐)" },
                { label: ko.tlsPendingRemainingLabel, value: `${remainingSeconds}초` },
              ]}
            />
            <div className="button-row" style={{ marginTop: 10 }}>
              {pending.targetEnabled && (
                <a className="tls-link-btn" href={targetHttpsUrl} rel="noreferrer" target="_blank">
                  {ko.tlsOpenHttpsLink} ({targetHttpsUrl})
                </a>
              )}
              <Button disabled={busy || pending.applying} size="sm" onClick={() => void onConfirm?.()}>
                <CheckCircle2 size={14} /> {ko.tlsConfirmAction}
              </Button>
              <Button disabled={busy || pending.applying} size="sm" variant="outline" onClick={() => void onRollback?.()}>
                <RotateCcw size={14} /> {ko.tlsRollbackAction}
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      )}

      <InfoCard title={ko.firewallHttpsTitle}>
        <div className="network-card-badges">
          <Badge variant={snapshot.enabled ? "success" : "secondary"}>
            {snapshot.enabled ? ko.tlsEnabledBadge : ko.tlsDisabledBadge}
          </Badge>
          <Badge variant={cert.present ? "outline" : "warning"}>
            {cert.present ? certSourceLabel(cert.source) : ko.tlsNoCertBadge}
          </Badge>
          {snapshot.redirectHttp && <Badge variant="outline">{ko.tlsRedirectBadge}</Badge>}
        </div>
        <div className="network-form" style={{ marginTop: 0, paddingTop: 0, borderTop: 0 }}>
          <label className="network-switch-row">
            <Switch
              checked={enabled}
              disabled={controlsLocked || (!cert.present && !enabled)}
              onCheckedChange={(checked) => setEnabled(Boolean(checked))}
            />
            <span>{ko.tlsEnableToggle}</span>
          </label>
          {!cert.present && (
            <p className="field-hint">{ko.tlsErrCertRequired}</p>
          )}

          <div className="tls-policy-grid">
            <label className="network-input-group">
              <span>{ko.tlsPortLabel}</span>
              <Input
                disabled={controlsLocked}
                inputMode="numeric"
                value={httpsPortText}
                onChange={(event) => setHttpsPortText(event.target.value)}
              />
              <small>{ko.tlsPortHint}</small>
            </label>
          </div>

          <label className="network-switch-row">
            <Switch
              checked={redirectHttp}
              disabled={controlsLocked}
              onCheckedChange={(checked) => setRedirectHttp(Boolean(checked))}
            />
            <span>{ko.tlsRedirectToggle}</span>
          </label>
          <p className="field-hint">{ko.tlsRedirectHint}</p>

          <div className="network-apply-row">
            <small>{snapshot.enabled ? `https://<host>:${snapshot.httpsPort}` : `HTTPS 꺼짐`}</small>
            <Dialog open={policyConfirmOpen} onOpenChange={setPolicyConfirmOpen}>
              <DialogTrigger render={<Button disabled={controlsLocked || !validPort || (enabled && !cert.present)} type="button" />}>
                <Lock size={14} /> {ko.tlsApplyPolicy}
              </DialogTrigger>
              <DialogPopup>
                <DialogHeader>
                  <DialogTitle>{ko.tlsPolicyDialogTitle}</DialogTitle>
                  <DialogDescription>{ko.tlsPolicyDialogBody}</DialogDescription>
                </DialogHeader>
                <DialogPanel>
                  <InfoRows
                    rows={[
                      { label: ko.tlsEnableToggle, value: enabled ? ko.tlsEnabledBadge : ko.tlsDisabledBadge },
                      { label: ko.tlsPortLabel, value: String(parsedPort || 443) },
                      { label: ko.tlsRedirectToggle, value: redirectHttp ? "사용" : "미사용" },
                    ]}
                  />
                </DialogPanel>
                <DialogFooter>
                  <DialogClose render={<Button type="button" variant="outline" />}>{ko.tlsCancel}</DialogClose>
                  <Button
                    disabled={busy || !validPort}
                    type="button"
                    onClick={async () => {
                      const ok = await onApplyPolicy?.({ enabled, httpsPort: parsedPort, redirectHttp });
                      if (ok) setPolicyConfirmOpen(false);
                    }}
                  >
                    {ko.tlsApplyPolicy}
                  </Button>
                </DialogFooter>
              </DialogPopup>
            </Dialog>
          </div>
        </div>
      </InfoCard>

      <InfoCard title={ko.tlsCertCardTitle}>
        {cert.present ? (
          <InfoRows
            rows={[
              { label: ko.tlsCertSource, value: certSourceLabel(cert.source) },
              { label: ko.tlsCertSubject, value: cert.subject || "-" },
              { label: ko.tlsCertIssuer, value: cert.issuer || "-" },
              { label: ko.tlsCertSans, value: sans.length > 0 ? sans.join(", ") : "-" },
              {
                label: ko.tlsCertValidity,
                value: `${formatDateTime(cert.notBefore)} ~ ${formatDateTime(cert.notAfter)}`,
              },
              { label: ko.tlsCertFingerprint, value: cert.fingerprintSha256 || "-" },
            ]}
          />
        ) : (
          <p className="empty-copy">{ko.tlsCertMissing}</p>
        )}
      </InfoCard>

      <InfoCard title={ko.tlsCertManageTitle}>
        <Tabs defaultValue="self-signed">
          <TabsList variant="underline">
            <TabsTab value="self-signed">
              <ShieldCheck size={14} /> {ko.tlsTabSelfSigned}
            </TabsTab>
            <TabsTab value="custom">
              <FileKey2 size={14} /> {ko.tlsTabCustom}
            </TabsTab>
            <TabsTab value="letsencrypt">
              <Globe size={14} /> {ko.tlsTabLetsEncrypt}
            </TabsTab>
          </TabsList>

          <TabsPanel value="self-signed">
            <form
              className="tls-tab-form"
              onSubmit={(event: FormEvent) => {
                event.preventDefault();
                const days = Number.parseInt(validDays.trim(), 10);
                void onGenerateSelfSigned?.({
                  commonName: commonName.trim() || undefined,
                  days: Number.isInteger(days) && days > 0 ? days : 365,
                });
              }}
            >
              <p className="field-hint">{ko.tlsSelfSignedHint}</p>
              <div className="tls-policy-grid">
                <label className="network-input-group">
                  <span>{ko.tlsSelfSignedCn}</span>
                  <Input
                    disabled={controlsLocked}
                    placeholder="satronix.local"
                    value={commonName}
                    onChange={(event) => setCommonName(event.target.value)}
                  />
                </label>
                <label className="network-input-group">
                  <span>{ko.tlsSelfSignedDays}</span>
                  <Input
                    disabled={controlsLocked}
                    inputMode="numeric"
                    value={validDays}
                    onChange={(event) => setValidDays(event.target.value)}
                  />
                </label>
              </div>
              <div className="button-row">
                <Button disabled={controlsLocked} type="submit">
                  <ShieldCheck size={14} /> {ko.tlsSelfSignedGenerate}
                </Button>
              </div>
            </form>
          </TabsPanel>

          <TabsPanel value="custom">
            <form
              className="tls-tab-form"
              onSubmit={(event: FormEvent) => {
                event.preventDefault();
                void onUploadCustom?.({ certificatePem: certPem, privateKeyPem: keyPem });
              }}
            >
              <p className="field-hint">{ko.tlsCustomHint}</p>
              <label className="network-input-group">
                <span className="tls-pem-head">
                  <span>{ko.tlsCustomCertLabel}</span>
                  <label className="tls-file-picker">
                    <input accept=".pem,.crt,.cer,.txt" type="file" onChange={handleFileRead("cert")} />
                    <span>{ko.tlsCustomUploadFile}</span>
                  </label>
                </span>
                <Textarea
                  disabled={controlsLocked}
                  placeholder="-----BEGIN CERTIFICATE-----"
                  rows={5}
                  value={certPem}
                  onChange={(event) => setCertPem(event.target.value)}
                />
              </label>

              <label className="network-input-group">
                <span className="tls-pem-head">
                  <span>{ko.tlsCustomKeyLabel}</span>
                  <label className="tls-file-picker">
                    <input accept=".pem,.key,.txt" type="file" onChange={handleFileRead("key")} />
                    <span>{ko.tlsCustomUploadFile}</span>
                  </label>
                </span>
                <Textarea
                  disabled={controlsLocked}
                  placeholder="-----BEGIN PRIVATE KEY-----"
                  rows={5}
                  value={keyPem}
                  onChange={(event) => setKeyPem(event.target.value)}
                />
              </label>

              <div className="button-row">
                <Button disabled={controlsLocked || !certPem.trim() || !keyPem.trim()} type="submit">
                  <FileKey2 size={14} /> {ko.tlsCustomSave}
                </Button>
              </div>
            </form>
          </TabsPanel>

          <TabsPanel value="letsencrypt">
            <form
              className="tls-tab-form"
              onSubmit={(event: FormEvent) => {
                event.preventDefault();
                void onIssueACME?.({
                  domain: acmeDomain.trim(),
                  email: acmeEmail.trim() || undefined,
                  staging: acmeStaging,
                  autoRenew: acmeAutoRenew,
                });
              }}
            >
              <p className="field-hint">{ko.tlsAcmeHint}</p>
              <div className="tls-policy-grid">
                <label className="network-input-group">
                  <span>{ko.tlsAcmeDomainLabel}</span>
                  <Input
                    disabled={controlsLocked}
                    placeholder="nas.example.com"
                    value={acmeDomain}
                    onChange={(event) => setAcmeDomain(event.target.value)}
                  />
                </label>
                <label className="network-input-group">
                  <span>{ko.tlsAcmeEmailLabel}</span>
                  <Input
                    disabled={controlsLocked}
                    placeholder="admin@example.com"
                    type="email"
                    value={acmeEmail}
                    onChange={(event) => setAcmeEmail(event.target.value)}
                  />
                </label>
              </div>

              <label className="network-switch-row">
                <Switch
                  checked={acmeStaging}
                  disabled={controlsLocked}
                  onCheckedChange={(checked) => setAcmeStaging(Boolean(checked))}
                />
                <span>{ko.tlsAcmeStagingToggle}</span>
              </label>
              <p className="field-hint">{ko.tlsAcmeStagingHint}</p>

              <label className="network-switch-row">
                <Switch
                  checked={acmeAutoRenew}
                  disabled={controlsLocked}
                  onCheckedChange={(checked) => setAcmeAutoRenew(Boolean(checked))}
                />
                <span>{ko.tlsAcmeAutoRenewToggle}</span>
              </label>

              {(snapshot.acme.lastAttempt || snapshot.acme.lastSuccess || snapshot.acme.lastError) && (
                <InfoRows
                  rows={[
                    { label: ko.tlsAcmeLastAttempt, value: formatDateTime(snapshot.acme.lastAttempt) },
                    { label: ko.tlsAcmeLastSuccess, value: formatDateTime(snapshot.acme.lastSuccess) },
                    ...(snapshot.acme.lastError
                      ? [{ label: ko.tlsAcmeLastError, value: messageForTLSError(snapshot.acme.lastError) }]
                      : []),
                  ]}
                />
              )}

              <div className="button-row">
                <Button disabled={controlsLocked || !acmeDomain.trim()} type="submit">
                  <Globe size={14} /> {ko.tlsAcmeIssue}
                </Button>
                <Button
                  disabled={controlsLocked}
                  type="button"
                  variant="outline"
                  onClick={() =>
                    void onSaveACMEConfig?.({
                      autoRenew: acmeAutoRenew,
                      domain: acmeDomain.trim() || undefined,
                      email: acmeEmail.trim() || undefined,
                      staging: acmeStaging,
                    })
                  }
                >
                  {ko.tlsAcmeSaveConfig}
                </Button>
              </div>
            </form>
          </TabsPanel>
        </Tabs>
      </InfoCard>
    </div>
  );
}

export function TLSSection({
  onSessionExpired,
  onPolicyChanged,
}: {
  onSessionExpired?: () => void;
  onPolicyChanged?: () => void;
}) {
  const { snapshot, setSnapshot, loading, failed, refresh } = useTLS(onSessionExpired ?? (() => {}));
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");

  async function runRequest(
    url: string,
    method: "POST" | "PUT",
    body: unknown,
    successNotice?: string,
  ): Promise<boolean> {
    setBusy(true);
    setActionError("");
    setNotice("");
    try {
      const response = await fetch(url, {
        method,
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify(body ?? {}),
        signal: AbortSignal.timeout(20000),
      });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!response.ok) {
        const code = await readTLSErrorCode(response);
        setActionError(messageForTLSError(code));
        return false;
      }
      const next = (await response.json()) as TLSSnapshot;
      setSnapshot(next);
      if (successNotice) setNotice(successNotice);
      onPolicyChanged?.();
      return true;
    } catch {
      setActionError(ko.tlsErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return (
    <TLSView
      snapshot={snapshot}
      loading={loading}
      failed={failed}
      busy={busy}
      actionError={actionError}
      notice={notice}
      onRetry={() => void refresh()}
      onApplyPolicy={(payload) => runRequest("/api/security/tls/policy", "POST", payload)}
      onConfirm={async () => {
        await runRequest("/api/security/tls/confirm", "POST", {});
      }}
      onRollback={async () => {
        await runRequest("/api/security/tls/rollback", "POST", {});
      }}
      onGenerateSelfSigned={(payload) =>
        runRequest("/api/security/tls/self-signed", "POST", payload, ko.tlsSelfSignedSuccess)
      }
      onUploadCustom={(payload) =>
        runRequest("/api/security/tls/custom", "POST", payload, ko.tlsCustomSuccess)
      }
      onSaveACMEConfig={(payload) =>
        runRequest("/api/security/tls/acme/config", "PUT", payload, ko.tlsAcmeConfigSaved)
      }
      onIssueACME={(payload) => runRequest("/api/security/tls/acme/issue", "POST", payload)}
    />
  );
}
