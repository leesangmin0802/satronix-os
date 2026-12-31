import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertTriangle, CheckCircle2, Globe, Network, Plus, RefreshCw, RotateCcw, Trash2 } from "lucide-react";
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
import { Radio, RadioGroup } from "./components/ui/radio-group";
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "./components/ui/select";
import { Switch } from "./components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";
import type { ServerStatus } from "./server-status";
import { InfoCard, InfoRows } from "./system-information";
import { StatusKpiStrip } from "./ui-helpers";

export type NetworkMode = "dhcp" | "static";

export type TrafficRule = {
  id: string;
  interface: string;
  protocol: "all" | "tcp" | "udp";
  portStart?: number;
  portEnd?: number;
  guaranteedKbps?: number;
  maxKbps: number;
  priority: "high" | "normal" | "low";
  comment?: string;
  enabled: boolean;
};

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
  trafficRules?: TrafficRule[];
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
  invalid_traffic_limit: ko.trafficErrLimit,
  traffic_apply_failed: ko.trafficErrApply,
  invalid_port: ko.firewallErrInvalidPort,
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
  onAddTrafficRule,
  onToggleTrafficRule,
  onDeleteTrafficRule,
  defaultTab = "interfaces",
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
  onAddTrafficRule?: (payload: {
    interface: string;
    protocol: "all" | "tcp" | "udp";
    port?: string;
    guaranteedKbps?: number;
    maxKbps: number;
    priority: "high" | "normal" | "low";
    comment?: string;
    enabled: boolean;
  }) => Promise<boolean>;
  onToggleTrafficRule?: (payload: { id: string; enabled: boolean }) => Promise<void>;
  onDeleteTrafficRule?: (id: string) => Promise<void>;
  defaultTab?: "interfaces" | "traffic";
}) {
  const [mdnsEnabled, setMdnsEnabled] = useState(snapshot?.mdns.enabled ?? true);
  const [mdnsHost, setMdnsHost] = useState(snapshot?.mdns.hostname ?? "satronix");
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [qosOpen, setQosOpen] = useState(false);
  const [qosIface, setQosIface] = useState(snapshot?.interfaces[0]?.name ?? "");
  const [qosProto, setQosProto] = useState<"all" | "tcp" | "udp">("tcp");
  const [qosPort, setQosPort] = useState("");
  const [qosGuaranteed, setQosGuaranteed] = useState("0");
  const [qosMax, setQosMax] = useState("10000");
  const [qosPrio, setQosPrio] = useState<"high" | "normal" | "low">("normal");
  const [qosComment, setQosComment] = useState("");
  const [qosError, setQosError] = useState("");

  useEffect(() => {
    if (!snapshot) return;
    setMdnsEnabled(snapshot.mdns.enabled);
    setMdnsHost(snapshot.mdns.hostname);
    if (!qosIface && snapshot.interfaces.length > 0) {
      setQosIface(snapshot.interfaces[0].name);
    }
  }, [snapshot?.mdns.enabled, snapshot?.mdns.hostname, snapshot?.interfaces, snapshot?.revision, qosIface]);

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

      <StatusKpiStrip
        items={[
          { label: ko.networkHostname, value: snapshot.hostname || status?.hostname || ko.pendingData },
          { label: ko.gateway, value: snapshot.defaultGateway || ko.unavailable },
          { label: ko.dns, value: snapshot.dnsServers?.length ? snapshot.dnsServers.join(", ") : ko.unavailable },
        ]}
      />

      <Tabs defaultValue={defaultTab}>
        <TabsList variant="underline">
          <TabsTab value="interfaces">{ko.networkTabGeneral}</TabsTab>
          <TabsTab value="traffic">{ko.networkTabTraffic}</TabsTab>
        </TabsList>

        <TabsPanel value="interfaces">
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
                <div className="network-apply-row">
                  <span />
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

            {snapshot.interfaces.length > 0 ? (
              snapshot.interfaces.map((iface, index) => (
                <InterfaceCard
                  key={iface.name}
                  iface={iface}
                  index={index}
                  snapshot={snapshot}
                  busy={busy}
                  onApply={async (payload) => (onApplyInterface ? onApplyInterface(payload) : false)}
                />
              ))
            ) : (
              <InfoCard title={ko.network}>
                <div className="network-empty">
                  <Network size={22} />
                  <p className="empty-copy">{ko.networkNoInterfaces}</p>
                </div>
              </InfoCard>
            )}
          </div>
        </TabsPanel>

        <TabsPanel value="traffic">
          <InfoCard title={ko.trafficTitle}>
            <div className="firewall-section-head">
              <p className="empty-copy">{ko.trafficDescription}</p>
              <Dialog
                open={qosOpen}
                onOpenChange={(next) => {
                  setQosOpen(next);
                  if (next) {
                    setQosError("");
                    setQosIface((prev) => prev || snapshot.interfaces[0]?.name || "");
                  }
                }}
              >
                <DialogTrigger render={<Button variant="outline" size="sm" disabled={busy || snapshot.interfaces.length === 0} />}>
                  <Plus size={14} />
                  {ko.trafficAddRule}
                </DialogTrigger>
                <DialogPopup>
                  <DialogHeader>
                    <DialogTitle>{ko.trafficAddRule}</DialogTitle>
                    <DialogDescription>{ko.trafficDescription}</DialogDescription>
                  </DialogHeader>
                  <form
                    onSubmit={async (event) => {
                      event.preventDefault();
                      setQosError("");
                      const g = Number.parseInt(qosGuaranteed.trim() || "0", 10);
                      const m = Number.parseInt(qosMax.trim() || "0", 10);
                      if (!Number.isInteger(m) || m < 1 || !Number.isInteger(g) || g < 0 || g > m) {
                        setQosError(ko.trafficErrLimit);
                        return;
                      }
                      const ok = await onAddTrafficRule?.({
                        interface: qosIface || snapshot.interfaces[0]?.name || "",
                        protocol: qosProto,
                        port: qosProto === "all" ? "" : qosPort.trim(),
                        guaranteedKbps: g,
                        maxKbps: m,
                        priority: qosPrio,
                        comment: qosComment.trim(),
                        enabled: true,
                      });
                      if (ok) {
                        setQosPort("");
                        setQosComment("");
                        setQosOpen(false);
                      }
                    }}
                  >
                    <DialogPanel>
                      <div className="firewall-rule-form">
                        <label className="network-input-group">
                          <span>{ko.trafficInterface}</span>
                          <Select
                            items={snapshot.interfaces.map((iface) => ({ value: iface.name, label: iface.name }))}
                            value={qosIface}
                            onValueChange={(v) => v && setQosIface(v)}
                          >
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectPopup>
                              {snapshot.interfaces.map((iface) => (
                                <SelectItem key={iface.name} value={iface.name}>
                                  {iface.name}
                                </SelectItem>
                              ))}
                            </SelectPopup>
                          </Select>
                        </label>
                        <label className="network-input-group">
                          <span>{ko.trafficProtocol}</span>
                          <Select
                            items={[
                              { value: "tcp", label: "TCP" },
                              { value: "udp", label: "UDP" },
                              { value: "all", label: "전체 (ALL)" },
                            ]}
                            value={qosProto}
                            onValueChange={(v) => setQosProto(v as "all" | "tcp" | "udp")}
                          >
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectPopup>
                              <SelectItem value="tcp">TCP</SelectItem>
                              <SelectItem value="udp">UDP</SelectItem>
                              <SelectItem value="all">전체 (ALL)</SelectItem>
                            </SelectPopup>
                          </Select>
                        </label>
                        {qosProto !== "all" && (
                          <label className="network-input-group">
                            <span>{ko.trafficPort}</span>
                            <Input value={qosPort} onChange={(e) => setQosPort(e.target.value)} placeholder="445 또는 8000-8010" />
                            <small>{ko.trafficPortHint}</small>
                          </label>
                        )}
                        <div className="sharing-limits-grid">
                          <label className="network-input-group">
                            <span>{ko.trafficGuaranteed}</span>
                            <Input inputMode="numeric" value={qosGuaranteed} onChange={(e) => setQosGuaranteed(e.target.value)} />
                          </label>
                          <label className="network-input-group">
                            <span>{ko.trafficMaxLimit}</span>
                            <Input inputMode="numeric" value={qosMax} onChange={(e) => setQosMax(e.target.value)} />
                          </label>
                        </div>
                        <label className="network-input-group">
                          <span>{ko.trafficPriority}</span>
                          <Select
                            items={[
                              { value: "high", label: ko.trafficPriorityHigh },
                              { value: "normal", label: ko.trafficPriorityNormal },
                              { value: "low", label: ko.trafficPriorityLow },
                            ]}
                            value={qosPrio}
                            onValueChange={(v) => setQosPrio(v as "high" | "normal" | "low")}
                          >
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectPopup>
                              <SelectItem value="high">{ko.trafficPriorityHigh}</SelectItem>
                              <SelectItem value="normal">{ko.trafficPriorityNormal}</SelectItem>
                              <SelectItem value="low">{ko.trafficPriorityLow}</SelectItem>
                            </SelectPopup>
                          </Select>
                        </label>
                        <label className="network-input-group">
                          <span>{ko.firewallRuleComment}</span>
                          <Input value={qosComment} onChange={(e) => setQosComment(e.target.value)} placeholder="SMB 대역폭 제한" maxLength={64} />
                        </label>
                        {qosError && (
                          <Alert variant="warning">
                            <AlertTriangle size={16} />
                            <AlertDescription>{qosError}</AlertDescription>
                          </Alert>
                        )}
                      </div>
                    </DialogPanel>
                    <DialogFooter>
                      <DialogClose render={<Button type="button" variant="outline" disabled={busy} />}>{ko.networkCancel}</DialogClose>
                      <Button type="submit" loading={busy}>{ko.add}</Button>
                    </DialogFooter>
                  </form>
                </DialogPopup>
              </Dialog>
            </div>

            <div className="table-scroll">
              <Table variant="card" className="data-table">
                <TableHeader>
                  <TableRow>
                    <TableHead>{ko.trafficInterface}</TableHead>
                    <TableHead>{ko.trafficProtocol} · {ko.trafficPort}</TableHead>
                    <TableHead>{ko.trafficGuaranteed} / {ko.trafficMaxLimit}</TableHead>
                    <TableHead>{ko.trafficPriority}</TableHead>
                    <TableHead>{ko.firewallRuleComment}</TableHead>
                    <TableHead>{ko.status}</TableHead>
                    <TableHead />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(snapshot.trafficRules ?? []).length > 0 ? (
                    (snapshot.trafficRules ?? []).map((rule) => {
                      const portLabel =
                        rule.portStart && rule.portStart > 0
                          ? rule.portEnd && rule.portEnd > rule.portStart
                            ? `${rule.portStart}-${rule.portEnd}`
                            : String(rule.portStart)
                          : ko.trafficPortAll;
                      const prioLabel =
                        rule.priority === "high"
                          ? ko.trafficPriorityHigh
                          : rule.priority === "low"
                            ? ko.trafficPriorityLow
                            : ko.trafficPriorityNormal;
                      return (
                        <TableRow key={rule.id}>
                          <TableCell><code>{rule.interface}</code></TableCell>
                          <TableCell><code>{rule.protocol.toUpperCase()} · {portLabel}</code></TableCell>
                          <TableCell className="tabular-nums">
                            {`${(rule.guaranteedKbps ?? 0).toLocaleString("ko-KR")} / ${rule.maxKbps.toLocaleString("ko-KR")} KB/s`}
                          </TableCell>
                          <TableCell><Badge variant="outline">{prioLabel}</Badge></TableCell>
                          <TableCell>{rule.comment || "—"}</TableCell>
                          <TableCell>
                            <Switch
                              checked={rule.enabled}
                              disabled={busy}
                              onCheckedChange={(checked) => void onToggleTrafficRule?.({ id: rule.id, enabled: checked })}
                            />
                          </TableCell>
                          <TableCell>
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={busy}
                              aria-label={ko.trafficDeleteRule}
                              onClick={() => void onDeleteTrafficRule?.(rule.id)}
                            >
                              <Trash2 size={14} />
                            </Button>
                          </TableCell>
                        </TableRow>
                      );
                    })
                  ) : (
                    <TableRow>
                      <TableCell colSpan={7} className="table-empty">
                        {ko.trafficNoRules}
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </div>
          </InfoCard>
        </TabsPanel>
      </Tabs>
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

  async function runRequest(url: string, method: "POST" | "PUT" | "DELETE", body?: unknown): Promise<boolean> {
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
      onAddTrafficRule={(payload) => runRequest("/api/network/traffic", "POST", payload)}
      onToggleTrafficRule={async (payload) => {
        await runRequest("/api/network/traffic/toggle", "PUT", payload);
      }}
      onDeleteTrafficRule={async (id) => {
        await runRequest(`/api/network/traffic/${encodeURIComponent(id)}`, "DELETE", {});
      }}
    />
  );
}
