import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertTriangle, CheckCircle2, Globe, Network, RefreshCw, RotateCcw } from "lucide-react";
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
} from "./components/ui/dialog";
import { Input } from "./components/ui/input";
import { Radio, RadioGroup } from "./components/ui/radio-group";
import { Switch } from "./components/ui/switch";
import { ko } from "./messages";
import type { ServerStatus } from "./server-status";
import { InfoCard, InfoRows } from "./system-information";

export type NetworkMode = "dhcp" | "static";

export type NetworkInterfaceConfig = {
  name: string;
  mode: NetworkMode;
  address?: string;
  prefix?: number;
  gateway?: string;
  dns?: string[];
};

export type NetworkInterfaceInfo = {
  name: string;
  up: boolean;
  state: string;
  macAddress: string;
  speedMbps?: number | null;
  addresses: { address: string; subnetMask: string; prefix: number }[];
  mode: NetworkMode;
  configured: NetworkInterfaceConfig;
};

export type NetworkPendingState = {
  interface: string;
  mode: NetworkMode;
  previousMode: NetworkMode;
  targetAddress?: string;
  appliedAt: string;
  deadline: string;
  secondsRemaining: number;
  applying: boolean;
  lastError?: string;
};

export type NetworkSnapshot = {
  available: boolean;
  hostname: string;
  defaultGateway: string;
  dnsServers: string[];
  interfaces: NetworkInterfaceInfo[];
  mdns: {
    enabled: boolean;
    active: boolean;
    hostname: string;
    fqdn: string;
    packageInstalled: boolean;
    conflict: boolean;
    conflictIssue?: string;
  };
  pending?: NetworkPendingState | null;
  netplanConflict: boolean;
  netplanIssue?: string;
  lastRollbackReason?: string;
  revision: number;
};

const errorMessages: Record<string, string> = {
  invalid_interface: ko.networkErrInvalidInterface,
  invalid_ip_address: ko.networkErrInvalidIp,
  invalid_prefix: ko.networkErrInvalidPrefix,
  invalid_gateway: ko.networkErrInvalidGateway,
  invalid_dns: ko.networkErrInvalidDns,
  invalid_mdns_hostname: ko.networkErrInvalidMdns,
  network_pending_confirmation: ko.networkErrPending,
  network_not_pending: ko.networkErrNotPending,
  network_applying: ko.networkErrApplying,
  network_config_changed: ko.networkErrConfigChanged,
  mdns_config_changed: ko.networkErrConfigChanged,
  network_config_invalid: ko.networkErrInvalidConfig,
  mdns_unavailable: ko.networkErrMdnsUnavailable,
};

function messageForError(code?: string): string {
  return errorMessages[code ?? ""] ?? ko.networkErrFailed;
}

function prefixToMask(prefix: number): string {
  if (!Number.isInteger(prefix) || prefix < 1 || prefix > 32) return "—";
  const mask = prefix === 32 ? 0xffffffff : (~0 << (32 - prefix)) >>> 0;
  return [(mask >>> 24) & 255, (mask >>> 16) & 255, (mask >>> 8) & 255, mask & 255].join(".");
}

function accessPort(): string {
  if (typeof window === "undefined") return ":8080";
  return window.location.port ? `:${window.location.port}` : "";
}

function protocol(): string {
  if (typeof window === "undefined") return "http:";
  return window.location.protocol;
}

function buildTargetUrl(host: string): string {
  return `${protocol()}//${host}${accessPort()}/#/connectivity/network`;
}

async function readErrorCode(response: Response): Promise<string> {
  try {
    const data = (await response.json()) as { code?: string };
    return data.code ?? "";
  } catch {
    return "";
  }
}

export function useNetwork(onSessionExpired: () => void) {
  const [snapshot, setSnapshot] = useState<NetworkSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/network", {
        cache: "no-store",
        signal: AbortSignal.timeout(6000),
      });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired();
        return;
      }
      if (!response.ok) throw new Error("unavailable");
      const data = (await response.json()) as NetworkSnapshot;
      setSnapshot(data);
      setFailed(!data.available);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, [onSessionExpired]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const isPending = Boolean(snapshot?.pending);
  useEffect(() => {
    const intervalMs = isPending ? 1500 : 12000;
    const timer = setInterval(() => void refresh(), intervalMs);
    return () => clearInterval(timer);
  }, [isPending, refresh]);

  return { snapshot, setSnapshot, loading, failed, refresh };
}

type InterfaceDraft = {
  mode: NetworkMode;
  address: string;
  prefix: string;
  gateway: string;
  dns: string;
};

function draftFromInterface(iface: NetworkInterfaceInfo, snapshot: NetworkSnapshot): InterfaceDraft {
  const live = iface.addresses[0];
  if (iface.configured.mode === "static") {
    return {
      mode: "static",
      address: iface.configured.address ?? live?.address ?? "",
      prefix: String(iface.configured.prefix ?? live?.prefix ?? 24),
      gateway: iface.configured.gateway ?? snapshot.defaultGateway ?? "",
      dns: (iface.configured.dns ?? snapshot.dnsServers ?? []).join(", "),
    };
  }
  return {
    mode: "dhcp",
    address: live?.address ?? "",
    prefix: String(live?.prefix ?? 24),
    gateway: snapshot.defaultGateway ?? "",
    dns: (snapshot.dnsServers ?? []).join(", "),
  };
}

function InterfaceCard({
  iface,
  index,
  snapshot,
  busy,
  onApply,
}: {
  iface: NetworkInterfaceInfo;
  index: number;
  snapshot: NetworkSnapshot;
  busy: boolean;
  onApply: (payload: {
    interface: string;
    mode: NetworkMode;
    address?: string;
    prefix?: number;
    gateway?: string;
    dns?: string[];
  }) => Promise<boolean>;
}) {
  const [draft, setDraft] = useState<InterfaceDraft>(() => draftFromInterface(iface, snapshot));
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    setDraft(draftFromInterface(iface, snapshot));
  }, [iface.name, iface.mode, iface.configured.address, iface.configured.prefix, iface.configured.gateway, snapshot.revision]);

  const parsedPrefix = Number.parseInt(draft.prefix.trim(), 10);
  const dnsList = draft.dns
    .split(",")
    .map((v) => v.trim())
    .filter(Boolean);

  function submitForm(event: FormEvent) {
    event.preventDefault();
    setError("");
    if (draft.mode === "static") {
      if (!draft.address.trim()) {
        setError(ko.networkErrInvalidIp);
        return;
      }
      if (!Number.isInteger(parsedPrefix) || parsedPrefix < 1 || parsedPrefix > 30) {
        setError(ko.networkErrInvalidPrefix);
        return;
      }
    }
    setConfirmOpen(true);
  }

  async function executeApply() {
    setError("");
    const ok = await onApply(
      draft.mode === "dhcp"
        ? { interface: iface.name, mode: "dhcp" }
        : {
            interface: iface.name,
            mode: "static",
            address: draft.address.trim(),
            prefix: parsedPrefix,
            gateway: draft.gateway.trim(),
            dns: dnsList,
          },
    );
    if (ok) {
      setConfirmOpen(false);
    }
  }

  const modeBadge = iface.mode === "static" ? ko.networkBadgeStatic : ko.networkBadgeDhcp;
  const blocked = busy || Boolean(snapshot.pending) || snapshot.netplanConflict;

  return (
    <InfoCard title={`${ko.lanPort} ${index + 1} · ${iface.name}`} className="network-interface-card">
      <div className="network-card-badges">
        <Badge variant={iface.up ? "success" : "secondary"}>{iface.up ? ko.connected : ko.disconnected}</Badge>
        <Badge variant="outline">{modeBadge}</Badge>
        {iface.speedMbps != null && <Badge variant="outline">{iface.speedMbps} Mbps</Badge>}
      </div>
      <InfoRows
        rows={[
          { label: ko.macAddress, value: iface.macAddress || ko.unavailable },
          {
            label: ko.ipAddress,
            value: iface.addresses.length ? iface.addresses.map((a) => a.address).join(", ") : ko.unavailable,
          },
          {
            label: ko.subnetMask,
            value: iface.addresses.length
              ? iface.addresses.map((a) => `${a.subnetMask} (/${a.prefix})`).join(", ")
              : ko.unavailable,
          },
        ]}
      />
      <form className="network-form" onSubmit={submitForm}>
        <div className="network-field-block">
          <span className="network-field-label">{ko.networkMode}</span>
          <RadioGroup
            className="network-radio-row"
            value={draft.mode}
            onValueChange={(value) => {
              setDraft((prev) => ({ ...prev, mode: value as NetworkMode }));
              setError("");
            }}
          >
            <label className="network-radio-option">
              <Radio value="dhcp" disabled={blocked} />
              <span>{ko.networkModeDhcp}</span>
            </label>
            <label className="network-radio-option">
              <Radio value="static" disabled={blocked} />
              <span>{ko.networkModeStatic}</span>
            </label>
          </RadioGroup>
        </div>

        {draft.mode === "static" && (
          <div className="network-static-grid">
            <label className="network-input-group">
              <span>{ko.ipAddress}</span>
              <Input
                value={draft.address}
                onChange={(e) => setDraft((prev) => ({ ...prev, address: e.target.value }))}
                placeholder="192.168.64.50"
                disabled={blocked}
              />
            </label>
            <label className="network-input-group">
              <span>{ko.networkPrefixLength}</span>
              <div className="network-prefix-row">
                <Input
                  type="number"
                  min={1}
                  max={30}
                  value={draft.prefix}
                  onChange={(e) => setDraft((prev) => ({ ...prev, prefix: e.target.value }))}
                  placeholder="24"
                  disabled={blocked}
                />
                <small>{prefixToMask(parsedPrefix)}</small>
              </div>
            </label>
            <label className="network-input-group">
              <span>{ko.gateway}</span>
              <Input
                value={draft.gateway}
                onChange={(e) => setDraft((prev) => ({ ...prev, gateway: e.target.value }))}
                placeholder="192.168.64.1"
                disabled={blocked}
              />
            </label>
            <label className="network-input-group">
              <span>{ko.dns}</span>
              <Input
                value={draft.dns}
                onChange={(e) => setDraft((prev) => ({ ...prev, dns: e.target.value }))}
                placeholder="192.168.64.1, 1.1.1.1"
                disabled={blocked}
              />
              <small>{ko.networkDnsHint}</small>
            </label>
          </div>
        )}

        {error && (
          <Alert variant="warning">
            <AlertTriangle size={16} />
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        <div className="network-apply-row">
          <small>{ko.networkAutoRollbackHint}</small>
          <Button type="submit" disabled={blocked}>
            {ko.networkApply}
          </Button>
        </div>
      </form>

      <Dialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <DialogPopup>
          <DialogHeader>
            <DialogTitle>{ko.networkApplyDialogTitle}</DialogTitle>
            <DialogDescription>{ko.networkApplyDialogDescription}</DialogDescription>
          </DialogHeader>
          <DialogPanel>
            <InfoRows
              rows={[
                { label: ko.lanPort, value: iface.name },
                {
                  label: ko.networkMode,
                  value: draft.mode === "dhcp" ? ko.networkModeDhcp : ko.networkModeStatic,
                },
                ...(draft.mode === "static"
                  ? [
                      { label: ko.ipAddress, value: `${draft.address.trim()}/${parsedPrefix}` },
                      { label: ko.gateway, value: draft.gateway.trim() || ko.notConfigured },
                      { label: ko.dns, value: dnsList.length ? dnsList.join(", ") : ko.notConfigured },
                    ]
                  : []),
              ]}
            />
          </DialogPanel>
          <DialogFooter>
            <DialogClose render={<Button variant="outline" disabled={busy} />}>{ko.networkCancel}</DialogClose>
            <Button loading={busy} onClick={() => void executeApply()}>
              {ko.networkApplyConfirmButton}
            </Button>
          </DialogFooter>
        </DialogPopup>
      </Dialog>
    </InfoCard>
  );
}

export function NetworkView({
  snapshot,
  loading = false,
  failed = false,
  status,
  busy = false,
  actionError = "",
  onRetry,
  onApplyInterface,
  onConfirm,
  onRollback,
  onSaveMDNS,
}: {
  snapshot: NetworkSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  status?: ServerStatus | null;
  busy?: boolean;
  actionError?: string;
  onRetry?: () => void;
  onApplyInterface?: (payload: {
    interface: string;
    mode: NetworkMode;
    address?: string;
    prefix?: number;
    gateway?: string;
    dns?: string[];
  }) => Promise<boolean>;
  onConfirm?: () => Promise<void>;
  onRollback?: () => Promise<void>;
  onSaveMDNS?: (payload: { enabled: boolean; hostname: string }) => Promise<void>;
}) {
  const [mdnsEnabled, setMdnsEnabled] = useState(snapshot?.mdns.enabled ?? true);
  const [mdnsHost, setMdnsHost] = useState(snapshot?.mdns.hostname ?? "satronix");
  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    if (!snapshot) return;
    setMdnsEnabled(snapshot.mdns.enabled);
    setMdnsHost(snapshot.mdns.hostname);
  }, [snapshot?.mdns.enabled, snapshot?.mdns.hostname, snapshot?.revision]);

  useEffect(() => {
    if (!snapshot?.pending) return;
    setNowMs(Date.now());
    const timer = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [snapshot?.pending?.deadline]);

  if (loading && !snapshot) {
    return (
      <InfoCard title={ko.network}>
        <p className="empty-copy">{ko.networkLoading}</p>
      </InfoCard>
    );
  }

  if (failed || !snapshot) {
    return (
      <InfoCard title={ko.network}>
        <p className="empty-copy">{ko.networkUnavailable}</p>
        {onRetry && (
          <div className="action-row">
            <Button variant="outline" onClick={onRetry}>
              <RefreshCw size={15} />
              {ko.retry}
            </Button>
          </div>
        )}
      </InfoCard>
    );
  }

  const pending = snapshot.pending;
  const remainingSec = pending
    ? Math.max(0, Math.ceil((new Date(pending.deadline).getTime() - nowMs) / 1000))
    : 0;
  const cleanMdnsHost = (mdnsHost || "satronix").trim().toLowerCase();
  const previewFqdn = `${cleanMdnsHost || "satronix"}.local`;

  const rollbackBanner =
    !pending && snapshot.lastRollbackReason
      ? snapshot.lastRollbackReason === "timeout"
        ? ko.networkRevertedTimeout
        : snapshot.lastRollbackReason === "apply_failed"
          ? ko.networkRevertedFailed
          : ko.networkRevertedUser
      : "";

  return (
    <div className="network-stack">
      {actionError && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertDescription>{actionError}</AlertDescription>
        </Alert>
      )}

      {rollbackBanner && (
        <Alert>
          <CheckCircle2 size={16} />
          <AlertDescription>{rollbackBanner}</AlertDescription>
        </Alert>
      )}

      {snapshot.netplanConflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.networkConfigConflictTitle}</AlertTitle>
          <AlertDescription>
            {ko.networkConflictBody} {snapshot.netplanIssue}
          </AlertDescription>
        </Alert>
      )}

      {snapshot.mdns.conflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.networkMdnsConflictTitle}</AlertTitle>
          <AlertDescription>
            {ko.networkConflictBody} {snapshot.mdns.conflictIssue}
          </AlertDescription>
        </Alert>
      )}

      {pending && (
        <Alert variant="warning" className="network-pending-banner">
          <AlertTriangle size={16} />
          <AlertTitle>
            {ko.networkPendingTitle} · {ko.networkRemainingPrefix} {remainingSec}
            {ko.networkSeconds}
          </AlertTitle>
          <AlertDescription>
            <p>{pending.applying ? ko.networkApplyingChanges : ko.networkPendingDescription}</p>
            {(pending.targetAddress || snapshot.mdns.active) && (
              <p className="network-target-links">
                <span>{ko.networkTargetUrl}:</span>{" "}
                {pending.targetAddress && (
                  <a href={buildTargetUrl(pending.targetAddress)}>{buildTargetUrl(pending.targetAddress)}</a>
                )}
                {snapshot.mdns.active && (
                  <a href={buildTargetUrl(snapshot.mdns.fqdn)}>{buildTargetUrl(snapshot.mdns.fqdn)}</a>
                )}
              </p>
            )}
            <div className="action-row">
              <Button disabled={busy || pending.applying} onClick={() => void onConfirm?.()}>
                {ko.networkConfirmKeep}
              </Button>
              <Button variant="outline" disabled={busy || pending.applying} onClick={() => void onRollback?.()}>
                <RotateCcw size={15} />
                {ko.networkRollbackNow}
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      )}

      <div className="info-grid">
        <InfoCard title={ko.networkMdnsTitle}>
          <div className="network-card-badges">
            <Badge
              variant={
                !snapshot.mdns.packageInstalled ? "secondary" : snapshot.mdns.active ? "success" : "outline"
              }
            >
              {!snapshot.mdns.packageInstalled
                ? ko.networkMdnsNotInstalled
                : snapshot.mdns.active
                  ? ko.networkMdnsActive
                  : ko.networkMdnsInactive}
            </Badge>
          </div>
          <form
            className="network-form"
            onSubmit={(event) => {
              event.preventDefault();
              void onSaveMDNS?.({ enabled: mdnsEnabled, hostname: mdnsHost.trim() });
            }}
          >
            <label className="network-switch-row">
              <Switch
                checked={mdnsEnabled}
                onCheckedChange={setMdnsEnabled}
                disabled={busy || !snapshot.mdns.packageInstalled || snapshot.mdns.conflict}
              />
              <span>{ko.networkMdnsToggle}</span>
            </label>
            <label className="network-input-group">
              <span>{ko.networkMdnsHostname}</span>
              <div className="network-mdns-input">
                <Input
                  value={mdnsHost}
                  onChange={(e) => setMdnsHost(e.target.value)}
                  placeholder="satronix"
                  disabled={busy || !snapshot.mdns.packageInstalled || snapshot.mdns.conflict}
                />
                <span>.local</span>
              </div>
            </label>
            <InfoRows
              rows={[
                {
                  label: ko.networkMdnsAccessAddress,
                  value: (
                    <span className="network-fqdn">
                      <Globe size={14} />
                      {`${protocol()}//${previewFqdn}${accessPort()}`}
                    </span>
                  ),
                },
              ]}
            />
            <div className="action-row">
              <Button
                type="submit"
                variant="outline"
                disabled={busy || !snapshot.mdns.packageInstalled || snapshot.mdns.conflict}
              >
                {ko.networkMdnsApply}
              </Button>
            </div>
          </form>
        </InfoCard>

        <InfoCard title={ko.networkHostTitle}>
          <InfoRows
            rows={[
              { label: ko.networkHostname, value: snapshot.hostname || status?.hostname || ko.pendingData },
              { label: ko.gateway, value: snapshot.defaultGateway || ko.unavailable },
              {
                label: ko.dns,
                value: snapshot.dnsServers?.length ? snapshot.dnsServers.join(", ") : ko.unavailable,
              },
            ]}
          />
        </InfoCard>
      </div>

      {snapshot.interfaces.length > 0 ? (
        <div className="network-interfaces">
          {snapshot.interfaces.map((iface, index) => (
            <InterfaceCard
              key={iface.name}
              iface={iface}
              index={index}
              snapshot={snapshot}
              busy={busy}
              onApply={async (payload) => (onApplyInterface ? onApplyInterface(payload) : false)}
            />
          ))}
        </div>
      ) : (
        <InfoCard title={ko.network}>
          <div className="network-empty">
            <Network size={22} />
            <p className="empty-copy">{ko.networkNoInterfaces}</p>
          </div>
        </InfoCard>
      )}
    </div>
  );
}

export function NetworkPage({
  status,
  onSessionExpired,
}: {
  status: ServerStatus | null;
  onSessionExpired?: () => void;
}) {
  const { snapshot, setSnapshot, loading, failed, refresh } = useNetwork(onSessionExpired ?? (() => {}));
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");

  async function runRequest(url: string, method: "POST" | "PUT", body?: unknown): Promise<boolean> {
    setBusy(true);
    setActionError("");
    try {
      const response = await fetch(url, {
        method,
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify(body ?? {}),
        signal: AbortSignal.timeout(15000),
      });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired?.();
        return false;
      }
      if (!response.ok) {
        const code = await readErrorCode(response);
        setActionError(messageForError(code));
        return false;
      }
      const next = (await response.json()) as NetworkSnapshot;
      setSnapshot(next);
      return true;
    } catch {
      setActionError(ko.networkErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return (
    <NetworkView
      snapshot={snapshot}
      loading={loading}
      failed={failed}
      status={status}
      busy={busy}
      actionError={actionError}
      onRetry={() => void refresh()}
      onApplyInterface={(payload) => runRequest("/api/network/interface", "POST", payload)}
      onConfirm={async () => {
        await runRequest("/api/network/confirm", "POST", {});
      }}
      onRollback={async () => {
        await runRequest("/api/network/rollback", "POST", {});
      }}
      onSaveMDNS={async (payload) => {
        await runRequest("/api/network/mdns", "PUT", payload);
      }}
    />
  );
}
