import { useCallback, useEffect, useState, type FormEvent } from "react";
import { CircleAlert, Clock, HardDrive, Network } from "lucide-react";
import { AuthLayout, LogoutButton, type AdminActions, type SessionInfo } from "./auth";
import { formatCapacity } from "./capacity";
import { Alert, AlertDescription } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { Input } from "./components/ui/input";
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "./components/ui/select";
import { Switch } from "./components/ui/switch";
import { ko } from "./messages";
import { useStorageInventory, type StorageView } from "./storage";
import { VolumeCreation } from "./volume-jobs";

export type WizardStep = 2 | 3 | 4;

type NetworkMDNSSnapshot = {
  hostname?: string;
  mdns?: {
    enabled: boolean;
    hostname: string;
    fqdn: string;
    packageInstalled: boolean;
    conflict: boolean;
  };
};

type TimeWizardSnapshot = {
  available: boolean;
  timezone: string;
  timezones: string[];
  ntpEnabled: boolean;
  ntpServers: string[];
  conflict: boolean;
};

export function SetupWizardView({
  step,
  busy = false,
  error = "",
  mdnsEnabled = true,
  mdnsHostname = "satronix",
  timezone = "Asia/Seoul",
  timezones = ["Asia/Seoul", "UTC"],
  ntpEnabled = true,
  storage,
  onChangeMdnsEnabled,
  onChangeMdnsHostname,
  onApplyHostname,
  onChangeTimezone,
  onChangeNtpEnabled,
  onApplyTime,
  onBack,
  onSkipToStep,
  onComplete,
  onLogout,
}: {
  step: WizardStep;
  busy?: boolean;
  error?: string;
  mdnsEnabled?: boolean;
  mdnsHostname?: string;
  timezone?: string;
  timezones?: string[];
  ntpEnabled?: boolean;
  storage?: StorageView;
  onChangeMdnsEnabled?: (v: boolean) => void;
  onChangeMdnsHostname?: (v: string) => void;
  onApplyHostname?: () => Promise<void>;
  onChangeTimezone?: (v: string) => void;
  onChangeNtpEnabled?: (v: boolean) => void;
  onApplyTime?: () => Promise<void>;
  onBack?: (target: WizardStep) => void;
  onSkipToStep?: (target: WizardStep) => void;
  onComplete?: () => Promise<void>;
  onLogout: AdminActions["onLogout"];
}) {
  const dataVolumes = storage?.inventory?.volumes.filter((v) => v.role === "data") ?? [];
  const trimmedHost = mdnsHostname.trim() || "satronix";

  return (
    <AuthLayout>
      <Card className="auth-card setup-card">
        <div className="setup-steps" aria-label={ko.wizardTitle}>
          <span className="setup-step done">{ko.wizardStepAccount}</span>
          <span className={`setup-step${step === 2 ? " active" : step > 2 ? " done" : ""}`}>{ko.wizardStepHostname}</span>
          <span className={`setup-step${step === 3 ? " active" : step > 3 ? " done" : ""}`}>{ko.wizardStepTime}</span>
          <span className={`setup-step${step === 4 ? " active" : ""}`}>{ko.wizardStepStorage}</span>
        </div>

        {step === 2 && (
          <>
            <CardHeader>
              <span className="auth-security-icon"><Network size={20} aria-hidden="true" /></span>
              <CardTitle render={<h1 />}>{ko.wizardHostnameTitle}</CardTitle>
              <p>{ko.wizardHostnameDesc}</p>
            </CardHeader>
            <CardPanel>
              <form
                className="auth-form"
                onSubmit={(e: FormEvent) => {
                  e.preventDefault();
                  void onApplyHostname?.();
                }}
              >
                <label className="network-switch-row">
                  <Switch
                    checked={mdnsEnabled}
                    disabled={busy}
                    onCheckedChange={(checked) => onChangeMdnsEnabled?.(Boolean(checked))}
                  />
                  <span>{ko.wizardMdnsToggle}</span>
                </label>

                <label className="network-input-group">
                  <span>{ko.wizardMdnsNameLabel}</span>
                  <div className="network-mdns-input">
                    <Input
                      disabled={busy || !mdnsEnabled}
                      placeholder="satronix"
                      value={mdnsHostname}
                      onChange={(e) => onChangeMdnsHostname?.(e.target.value)}
                    />
                    <span>.local</span>
                  </div>
                </label>

                {mdnsEnabled && (
                  <p className="field-hint">
                    {ko.wizardMdnsPreview}: <code>{trimmedHost}.local</code>
                  </p>
                )}

                {error && (
                  <p className="auth-form-error" role="alert">
                    <CircleAlert size={15} aria-hidden="true" />
                    {error}
                  </p>
                )}

                <div className="setup-actions">
                  <Button disabled={busy} type="submit">
                    {ko.wizardApplyNext}
                  </Button>
                  <Button disabled={busy} type="button" variant="outline" onClick={() => onSkipToStep?.(3)}>
                    {ko.wizardSkipStep}
                  </Button>
                </div>
              </form>
              <div className="auth-footer"><LogoutButton onLogout={onLogout} /></div>
            </CardPanel>
          </>
        )}

        {step === 3 && (
          <>
            <CardHeader>
              <span className="auth-security-icon"><Clock size={20} aria-hidden="true" /></span>
              <CardTitle render={<h1 />}>{ko.wizardTimeTitle}</CardTitle>
              <p>{ko.wizardTimeDesc}</p>
            </CardHeader>
            <CardPanel>
              <form
                className="auth-form"
                onSubmit={(e: FormEvent) => {
                  e.preventDefault();
                  void onApplyTime?.();
                }}
              >
                <label className="network-input-group">
                  <span>{ko.wizardTimezoneLabel}</span>
                  <Select value={timezone} onValueChange={(v) => v && onChangeTimezone?.(String(v))}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectPopup>
                      {timezones.map((tz) => (
                        <SelectItem key={tz} value={tz}>{tz}</SelectItem>
                      ))}
                    </SelectPopup>
                  </Select>
                </label>

                <label className="network-switch-row">
                  <Switch
                    checked={ntpEnabled}
                    disabled={busy}
                    onCheckedChange={(checked) => onChangeNtpEnabled?.(Boolean(checked))}
                  />
                  <span>{ko.timeNtpToggle}</span>
                </label>

                {error && (
                  <p className="auth-form-error" role="alert">
                    <CircleAlert size={15} aria-hidden="true" />
                    {error}
                  </p>
                )}

                <div className="setup-actions">
                  <Button disabled={busy} type="button" variant="outline" onClick={() => onBack?.(2)}>
                    {ko.wizardBack}
                  </Button>
                  <Button disabled={busy} type="submit">
                    {ko.wizardApplyNext}
                  </Button>
                  <Button disabled={busy} type="button" variant="outline" onClick={() => onSkipToStep?.(4)}>
                    {ko.wizardSkipStep}
                  </Button>
                </div>
              </form>
              <div className="auth-footer"><LogoutButton onLogout={onLogout} /></div>
            </CardPanel>
          </>
        )}

        {step === 4 && (
          <>
            <CardHeader>
              <span className="auth-security-icon"><HardDrive size={20} aria-hidden="true" /></span>
              <CardTitle render={<h1 />}>{ko.wizardStorageTitle}</CardTitle>
              <p>{ko.wizardStorageDesc}</p>
            </CardHeader>
            <CardPanel>
              <div className="auth-form">
                {dataVolumes.length > 0 ? (
                  <div className="setup-volumes">
                    <h3>{ko.wizardStorageExisting}</h3>
                    <ul>
                      {dataVolumes.map((v) => (
                        <li key={v.device}>
                          <code>{v.device}</code>
                          <span>{v.label || v.mountPoints[0] || "-"}</span>
                          <Badge variant="success">{formatCapacity(v.sizeBytes, "GB")} GB</Badge>
                        </li>
                      ))}
                    </ul>
                  </div>
                ) : (
                  <Alert variant="info">
                    <AlertDescription>{ko.wizardStorageNoData}</AlertDescription>
                  </Alert>
                )}

                {storage && <VolumeCreation storage={storage} />}

                {error && (
                  <p className="auth-form-error" role="alert">
                    <CircleAlert size={15} aria-hidden="true" />
                    {error}
                  </p>
                )}

                <div className="setup-actions">
                  <Button disabled={busy} type="button" variant="outline" onClick={() => onBack?.(3)}>
                    {ko.wizardBack}
                  </Button>
                  <Button disabled={busy} type="button" onClick={() => void onComplete?.()}>
                    {dataVolumes.length > 0 ? ko.wizardComplete : ko.wizardSkipComplete}
                  </Button>
                </div>
              </div>
              <div className="auth-footer"><LogoutButton onLogout={onLogout} /></div>
            </CardPanel>
          </>
        )}
      </Card>
    </AuthLayout>
  );
}

export function SetupWizard({
  onComplete,
  onLogout,
  onSessionExpired,
}: {
  onComplete: (next: SessionInfo) => void;
  onLogout: AdminActions["onLogout"];
  onSessionExpired: () => void;
}) {
  const [step, setStep] = useState<WizardStep>(2);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const [mdnsEnabled, setMdnsEnabled] = useState(true);
  const [mdnsHostname, setMdnsHostname] = useState("satronix");

  const [timezone, setTimezone] = useState("Asia/Seoul");
  const [timezones, setTimezones] = useState<string[]>(["Asia/Seoul", "UTC"]);
  const [ntpEnabled, setNtpEnabled] = useState(true);
  const [ntpServers, setNtpServers] = useState<string[]>([]);

  const stableExpire = useCallback(() => onSessionExpired(), [onSessionExpired]);
  const storage = useStorageInventory("volumes", stableExpire);

  useEffect(() => {
    let cancelled = false;
    async function loadInitial() {
      try {
        const netRes = await fetch("/api/network", { signal: AbortSignal.timeout(6000) });
        if (netRes.status === 401 || netRes.status === 403) {
          stableExpire();
          return;
        }
        if (netRes.ok) {
          const net = (await netRes.json()) as NetworkMDNSSnapshot;
          if (!cancelled && net.mdns) {
            setMdnsEnabled(net.mdns.enabled);
            if (net.mdns.hostname) setMdnsHostname(net.mdns.hostname);
          }
        }
        const timeRes = await fetch("/api/system/time", { signal: AbortSignal.timeout(6000) });
        if (timeRes.ok) {
          const t = (await timeRes.json()) as TimeWizardSnapshot;
          if (!cancelled) {
            if (Array.isArray(t.timezones) && t.timezones.length > 0) {
              setTimezones(t.timezones);
            }
            if (t.timezone) setTimezone(t.timezone);
            setNtpEnabled(t.ntpEnabled);
            setNtpServers(t.ntpServers ?? []);
          }
        }
      } catch {
        // Ignore transient fetch failure; defaults stay editable.
      }
    }
    void loadInitial();
    return () => { cancelled = true; };
  }, [stableExpire]);

  async function readWizardError(res: Response): Promise<string> {
    try {
      const body = (await res.json()) as { code?: string };
      switch (body.code) {
        case "invalid_timezone":
          return ko.timeErrInvalidTimezone;
        case "invalid_ntp_server":
          return ko.timeErrInvalidNtp;
        case "time_config_changed":
          return ko.timeErrConflict;
        case "time_apply_failed":
        case "time_unavailable":
          return ko.timeErrFailed;
        default:
          return body.code ? `${ko.wizardErrFailed} (${body.code})` : ko.wizardErrFailed;
      }
    } catch {
      return ko.wizardErrFailed;
    }
  }

  async function applyHostname() {
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/network/mdns", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ enabled: mdnsEnabled, hostname: mdnsHostname.trim() || "satronix" }),
        signal: AbortSignal.timeout(15000),
      });
      if (res.status === 401 || res.status === 403) {
        stableExpire();
        return;
      }
      if (!res.ok) {
        setError(await readWizardError(res));
        return;
      }
      setStep(3);
    } catch {
      setError(ko.wizardErrFailed);
    } finally {
      setBusy(false);
    }
  }

  async function applyTime() {
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/system/time", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ timezone, ntpEnabled, ntpServers }),
        signal: AbortSignal.timeout(15000),
      });
      if (res.status === 401 || res.status === 403) {
        stableExpire();
        return;
      }
      if (!res.ok) {
        setError(await readWizardError(res));
        return;
      }
      setStep(4);
    } catch {
      setError(ko.wizardErrFailed);
    } finally {
      setBusy(false);
    }
  }

  async function finishWizard() {
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/auth/setup-complete", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({}),
        signal: AbortSignal.timeout(10000),
      });
      if (res.status === 401 || res.status === 403) {
        stableExpire();
        return;
      }
      if (!res.ok) {
        setError(await readWizardError(res));
        return;
      }
      onComplete((await res.json()) as SessionInfo);
    } catch {
      setError(ko.wizardErrFailed);
    } finally {
      setBusy(false);
    }
  }

  return (
    <SetupWizardView
      step={step}
      busy={busy}
      error={error}
      mdnsEnabled={mdnsEnabled}
      mdnsHostname={mdnsHostname}
      timezone={timezone}
      timezones={timezones}
      ntpEnabled={ntpEnabled}
      storage={storage}
      onChangeMdnsEnabled={setMdnsEnabled}
      onChangeMdnsHostname={setMdnsHostname}
      onApplyHostname={applyHostname}
      onChangeTimezone={setTimezone}
      onChangeNtpEnabled={setNtpEnabled}
      onApplyTime={applyTime}
      onBack={(target) => {
        setError("");
        setStep(target);
      }}
      onSkipToStep={(target) => {
        setError("");
        setStep(target);
      }}
      onComplete={finishWizard}
      onLogout={onLogout}
    />
  );
}
