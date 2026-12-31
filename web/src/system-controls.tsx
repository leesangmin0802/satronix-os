import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Play, Power, RefreshCw, RotateCw, Server, SlidersHorizontal, Square, X } from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogPopup,
  DialogTitle,
  DialogTrigger,
} from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Tabs, TabsList, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";
import { triggerPowerTransition } from "./power-screen";
import { useToast } from "./toast";

export type PowerAction = "reboot" | "shutdown";

export type ManagedServiceStatus = {
  unit: string;
  label: string;
  href: string;
  installed: boolean;
  enabled: boolean;
  active: boolean;
  subState: string;
};

type ManagedServicesSnapshot = {
  available: boolean;
  services: ManagedServiceStatus[];
};

const powerErrorText: Record<string, string> = {
  power_password_invalid: ko.powerPasswordInvalid,
  login_locked: ko.loginLocked,
  invalid_power_action: ko.powerRequestFailed,
};

export function PowerDialog({
  open: controlledOpen,
  onOpenChange,
  initialAction = "reboot",
  hideTrigger = false,
  hostname,
  onSessionExpired,
}: {
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  initialAction?: PowerAction;
  hideTrigger?: boolean;
  hostname?: string;
  onSessionExpired?: () => void;
}) {
  const toast = useToast();
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const open = controlledOpen ?? uncontrolledOpen;
  const [action, setAction] = useState<PowerAction>(initialAction);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState<PowerAction | null>(null);

  useEffect(() => {
    if (open) {
      setAction(initialAction);
      setPassword("");
      setError("");
      setDone(null);
    }
  }, [open, initialAction]);

  function handleOpenChange(next: boolean) {
    if (controlledOpen === undefined) setUncontrolledOpen(next);
    onOpenChange?.(next);
    if (!next) {
      setPassword("");
      setError("");
      setDone(null);
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!password) return;
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/system/power", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ action, currentPassword: password }),
      });
      if (res.status === 401) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        const body = (await res.json().catch(() => null)) as { code?: string; error?: string } | null;
        const code = body?.code || body?.error || "";
        setError(powerErrorText[code] || ko.powerRequestFailed);
        toast.error(powerErrorText[code] || ko.powerRequestFailed);
        return;
      }
      setDone(action);
      setPassword("");
      handleOpenChange(false);
      triggerPowerTransition(action, hostname);
    } catch {
      setError(ko.powerRequestFailed);
      toast.error(ko.powerRequestFailed);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      {!hideTrigger && (
        <DialogTrigger render={<Button type="button" variant="outline" size="sm" className="power-trigger-btn" />}>
          <Power size={14} aria-hidden="true" />
          <span>{ko.powerMenu}</span>
        </DialogTrigger>
      )}
      <DialogPopup className="max-w-md" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>{ko.powerDialogTitle}</DialogTitle>
            <DialogDescription>{ko.powerDialogDescription}</DialogDescription>
          </div>
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={18} />
          </DialogClose>
        </DialogHeader>
        <form className="volume-form" onSubmit={submit}>
          <div className="package-dialog-panel volume-fields">
            <Tabs value={action} onValueChange={(v) => { setAction(v as PowerAction); setError(""); setDone(null); }}>
              <TabsList className="w-full" aria-label={ko.powerDialogTitle}>
                <TabsTab value="reboot" className="flex-1 justify-center">{ko.powerReboot}</TabsTab>
                <TabsTab value="shutdown" className="flex-1 justify-center">{ko.powerShutdown}</TabsTab>
              </TabsList>
            </Tabs>
            <p className="field-hint">
              {action === "reboot" ? ko.powerRebootHint : ko.powerShutdownHint}
            </p>
            <label className="auth-field">
              <span>{ko.powerPasswordLabel}</span>
              <Input
                className="auth-input"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                maxLength={512}
                disabled={busy || done !== null}
              />
            </label>
            {error && <p className="volume-error" role="alert">{error}</p>}
            {done && (
              <p className="auth-form-success" role="status">
                {done === "reboot" ? ko.powerRebootingNotice : ko.powerShuttingDownNotice}
              </p>
            )}
          </div>
          <DialogFooter className="items-center justify-end gap-2">
            <DialogClose render={<Button type="button" variant="outline" />}>{ko.close}</DialogClose>
            <Button type="submit" variant="destructive" disabled={busy || !password || done !== null}>
              <Power size={14} aria-hidden="true" />
              {action === "reboot" ? ko.powerRebootConfirm : ko.powerShutdownConfirm}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}

export function ServiceControlDialog({
  onChanged,
  onSessionExpired,
}: {
  onChanged?: () => void;
  onSessionExpired?: () => void;
}) {
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busyUnit, setBusyUnit] = useState<string | null>(null);
  const [services, setServices] = useState<ManagedServiceStatus[]>([]);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const res = await fetch("/api/system/services", { cache: "no-store", signal: AbortSignal.timeout(5000) });
      if (res.status === 401 || res.status === 403) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) throw new Error("services_unavailable");
      const data = (await res.json()) as ManagedServicesSnapshot;
      setServices(Array.isArray(data?.services) ? data.services : []);
    } catch {
      setError(ko.serviceControlLoadFailed);
    } finally {
      setLoading(false);
    }
  }, [onSessionExpired]);

  useEffect(() => {
    if (open) void load();
  }, [open, load]);

  async function act(unit: string, label: string, action: "start" | "stop" | "restart") {
    setBusyUnit(unit);
    setError("");
    try {
      const res = await fetch(`/api/system/services/${encodeURIComponent(unit)}`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ action }),
      });
      if (res.status === 401) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        setError(ko.serviceControlActionFailed);
        toast.error(`${label}: ${ko.serviceControlActionFailed}`);
        return;
      }
      const data = (await res.json()) as ManagedServicesSnapshot;
      setServices(Array.isArray(data?.services) ? data.services : []);
      const verb = action === "start" ? ko.serviceStarted : action === "stop" ? ko.serviceStopped : ko.serviceRestarted;
      toast.success(`${label} ${verb}`);
      onChanged?.();
    } catch {
      setError(ko.serviceControlActionFailed);
      toast.error(`${label}: ${ko.serviceControlActionFailed}`);
    } finally {
      setBusyUnit(null);
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button type="button" variant="outline" size="sm" className="service-control-btn" />}>
        <SlidersHorizontal size={13} aria-hidden="true" />
        <span>{ko.serviceControlTitle}</span>
      </DialogTrigger>
      <DialogPopup className="max-w-2xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle className="flex items-center gap-2">
              <Server size={17} aria-hidden="true" />
              {ko.serviceControlTitle}
            </DialogTitle>
            <DialogDescription>{ko.serviceControlDescription}</DialogDescription>
          </div>
          <div className="flex items-center gap-1">
            <Button type="button" variant="ghost" size="icon-sm" aria-label={ko.refresh} disabled={loading} onClick={() => void load()}>
              <RefreshCw size={15} className={loading ? "volume-spinner" : undefined} />
            </Button>
            <DialogClose render={<Button variant="ghost" size="icon-sm" aria-label={ko.close} />}>
              <X size={18} />
            </DialogClose>
          </div>
        </DialogHeader>
        <div className="package-dialog-panel">
          {error && <p className="volume-error mb-3" role="alert">{error}</p>}
          {loading && services.length === 0 ? (
            <p className="empty-copy">{ko.pendingData}</p>
          ) : (
            <ul className="service-control-list">
              {services.map((svc) => {
                const isBusy = busyUnit === svc.unit;
                return (
                  <li key={svc.unit} className="service-control-row">
                    <div className="service-control-info">
                      <div className="service-control-name">
                        <i className={`service-status-dot${svc.active ? " on" : ""}`} aria-hidden="true" />
                        <strong>{svc.label}</strong>
                        <Badge variant={svc.active ? "success" : svc.installed ? "outline" : "secondary"}>
                          {!svc.installed ? ko.serviceNotInstalled : svc.active ? ko.active : ko.inactive}
                        </Badge>
                      </div>
                      <small className="service-control-unit">
                        <code>{svc.unit}</code> · {svc.subState}
                        {svc.installed ? (svc.enabled ? ` · ${ko.serviceEnabled}` : ` · ${ko.serviceDisabled}`) : ""}
                      </small>
                    </div>
                    <div className="service-control-actions">
                      {svc.active ? (
                        <>
                          <Button type="button" variant="outline" size="sm" disabled={!svc.installed || isBusy} onClick={() => void act(svc.unit, svc.label, "restart")}>
                            <RotateCw size={13} aria-hidden="true" />
                            {ko.serviceRestart}
                          </Button>
                          <Button type="button" variant="outline" size="sm" disabled={!svc.installed || isBusy} onClick={() => void act(svc.unit, svc.label, "stop")}>
                            <Square size={12} aria-hidden="true" />
                            {ko.serviceStop}
                          </Button>
                        </>
                      ) : (
                        <Button type="button" variant="outline" size="sm" disabled={!svc.installed || isBusy} onClick={() => void act(svc.unit, svc.label, "start")}>
                          <Play size={13} aria-hidden="true" />
                          {ko.serviceStart}
                        </Button>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
        <DialogFooter className="items-center justify-end">
          <DialogClose render={<Button type="button" variant="outline" />}>{ko.close}</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}
