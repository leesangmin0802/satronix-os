import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { AlertTriangle, ArrowDown, ArrowUp, CheckCircle2, Plus, RefreshCw, RotateCcw, Shield, ShieldBan, Trash2 } from "lucide-react";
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
import { Select, SelectItem, SelectPopup, SelectTrigger, SelectValue } from "./components/ui/select";
import { Switch } from "./components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";
import { SecurityAuditSection } from "./security-audit";
import { InfoCard, InfoRows } from "./system-information";
import { TLSSection } from "./tls";

export type FirewallServicePort = {
  id: string;
  protocol: "tcp" | "udp";
  port: number;
  serviceActive: boolean;
  allowed: boolean;
  sourceCidr?: string;
};

export type FirewallRule = {
  id: string;
  action?: "accept" | "drop";
  protocol: "tcp" | "udp" | "all";
  portStart: number;
  portEnd: number;
  sourceCidr?: string;
  comment?: string;
  enabled: boolean;
};

export type AutoBlockPolicy = {
  enabled: boolean;
  maxAttempts: number;
  windowMinutes: number;
  blockMinutes: number;
  allowCidrs: string[];
};

export type BlockedIP = {
  cidr: string;
  reason?: string;
  expiresAt?: string;
  createdAt: string;
};

export type FirewallPendingState = {
  action: string;
  previousEnabled: boolean;
  targetEnabled: boolean;
  appliedAt: string;
  deadline: string;
  secondsRemaining: number;
  applying: boolean;
  lastError?: string;
};

export type FirewallSnapshot = {
  available: boolean;
  packageInstalled: boolean;
  active: boolean;
  enabled: boolean;
  allowSsh: boolean;
  webUiSourceCidr?: string;
  services: FirewallServicePort[];
  rules: FirewallRule[];
  autoBlock?: AutoBlockPolicy;
  blockedIps?: BlockedIP[];
  pending?: FirewallPendingState | null;
  configConflict: boolean;
  configIssue?: string;
  lastRollbackReason?: string;
  revision: number;
};

const serviceLabels: Record<string, string> = {
  "web-ui": ko.firewallServiceWebUi,
  https: ko.firewallServiceHttps,
  "acme-http": ko.firewallServiceAcmeHttp,
  ssh: ko.firewallServiceSsh,
  smb: ko.firewallServiceSmb,
  sftp: ko.firewallServiceSftp,
  mdns: ko.firewallServiceMdns,
};

const errorMessages: Record<string, string> = {
  invalid_port: ko.firewallErrInvalidPort,
  invalid_protocol: ko.firewallErrInvalidProtocol,
  invalid_source_cidr: ko.firewallErrInvalidSource,
  firewall_pending_confirmation: ko.firewallErrPending,
  firewall_not_pending: ko.firewallErrNotPending,
  firewall_applying: ko.firewallErrApplying,
  firewall_config_changed: ko.firewallErrConfigChanged,
  firewall_rule_exists: ko.firewallErrRuleExists,
  firewall_rule_limit: ko.firewallErrRuleLimit,
  firewall_config_invalid: ko.firewallErrInvalidPort,
};

function messageForError(code?: string): string {
  return errorMessages[code ?? ""] ?? ko.firewallErrFailed;
}

async function readErrorCode(response: Response): Promise<string> {
  try {
    const data = (await response.json()) as { code?: string };
    return data.code ?? "";
  } catch {
    return "";
  }
}

export function useFirewall(onSessionExpired: () => void) {
  const [snapshot, setSnapshot] = useState<FirewallSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/security/firewall", {
        cache: "no-store",
        signal: AbortSignal.timeout(6000),
      });
      if (response.status === 401 || response.status === 403) {
        onSessionExpired();
        return;
      }
      if (!response.ok) throw new Error("unavailable");
      const data = (await response.json()) as FirewallSnapshot;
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

export function FirewallView({
  snapshot,
  loading = false,
  failed = false,
  busy = false,
  actionError = "",
  onRetry,
  onApplyPolicy,
  onConfirm,
  onRollback,
  onSync,
  onAddRule,
  onToggleRule,
  onDeleteRule,
  onMoveRule,
  onSaveAutoBlock,
  onAddBlockIP,
  onRemoveBlockIP,
  tlsSection,
}: {
  snapshot: FirewallSnapshot | null;
  loading?: boolean;
  failed?: boolean;
  busy?: boolean;
  actionError?: string;
  onRetry?: () => void;
  onApplyPolicy?: (payload: { enabled: boolean; allowSsh: boolean; webUiSourceCidr?: string }) => Promise<boolean>;
  onConfirm?: () => Promise<void>;
  onRollback?: () => Promise<void>;
  onSync?: () => Promise<void>;
  onAddRule?: (payload: { action: "accept" | "drop"; protocol: "tcp" | "udp" | "all"; port: string; sourceCidr?: string; comment?: string; enabled: boolean }) => Promise<boolean>;
  onToggleRule?: (payload: { id: string; enabled: boolean }) => Promise<void>;
  onDeleteRule?: (id: string) => Promise<void>;
  onMoveRule?: (payload: { id: string; direction: "up" | "down" }) => Promise<void>;
  onSaveAutoBlock?: (payload: AutoBlockPolicy) => Promise<boolean>;
  onAddBlockIP?: (payload: { cidr: string; reason?: string; blockMinutes?: number }) => Promise<boolean>;
  onRemoveBlockIP?: (cidr: string) => Promise<void>;
  tlsSection?: ReactNode;
}) {
  const [enabled, setEnabled] = useState(snapshot?.enabled ?? false);
  const [allowSsh, setAllowSsh] = useState(snapshot?.allowSsh ?? true);
  const [webUiCidr, setWebUiCidr] = useState(snapshot?.webUiSourceCidr ?? "");
  const [policyConfirmOpen, setPolicyConfirmOpen] = useState(false);

  const [ruleDialogOpen, setRuleDialogOpen] = useState(false);
  const [ruleAction, setRuleAction] = useState<"accept" | "drop">("accept");
  const [ruleProto, setRuleProto] = useState<"tcp" | "udp" | "all">("tcp");
  const [rulePort, setRulePort] = useState("");
  const [ruleSource, setRuleSource] = useState("");
  const [ruleComment, setRuleComment] = useState("");
  const [ruleError, setRuleError] = useState("");

  const [abEnabled, setAbEnabled] = useState(snapshot?.autoBlock?.enabled ?? false);
  const [abAttempts, setAbAttempts] = useState(String(snapshot?.autoBlock?.maxAttempts ?? 5));
  const [abWindow, setAbWindow] = useState(String(snapshot?.autoBlock?.windowMinutes ?? 5));
  const [abDuration, setAbDuration] = useState(String(snapshot?.autoBlock?.blockMinutes ?? 60));
  const [abAllow, setAbAllow] = useState((snapshot?.autoBlock?.allowCidrs ?? []).join(", "));
  const [blockOpen, setBlockOpen] = useState(false);
  const [blockCidr, setBlockCidr] = useState("");
  const [blockDuration, setBlockDuration] = useState("0");
  const [blockError, setBlockError] = useState("");

  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    if (!snapshot) return;
    setEnabled(snapshot.enabled);
    setAllowSsh(snapshot.allowSsh);
    setWebUiCidr(snapshot.webUiSourceCidr ?? "");
    if (snapshot.autoBlock) {
      setAbEnabled(snapshot.autoBlock.enabled);
      setAbAttempts(String(snapshot.autoBlock.maxAttempts || 5));
      setAbWindow(String(snapshot.autoBlock.windowMinutes || 5));
      setAbDuration(String(snapshot.autoBlock.blockMinutes ?? 60));
      setAbAllow((snapshot.autoBlock.allowCidrs ?? []).join(", "));
    }
  }, [snapshot?.enabled, snapshot?.allowSsh, snapshot?.webUiSourceCidr, snapshot?.autoBlock, snapshot?.revision]);

  useEffect(() => {
    if (!snapshot?.pending) return;
    setNowMs(Date.now());
    const timer = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [snapshot?.pending?.deadline]);

  if (loading && !snapshot) {
    return (
      <InfoCard title={ko.firewall}>
        <p className="empty-copy">{ko.firewallLoading}</p>
      </InfoCard>
    );
  }

  if (failed || !snapshot) {
    return (
      <InfoCard title={ko.firewall}>
        <p className="empty-copy">{ko.firewallUnavailable}</p>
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
  const blocked = busy || !snapshot.packageInstalled || Boolean(pending) || snapshot.configConflict;

  const rollbackBanner =
    !pending && snapshot.lastRollbackReason
      ? snapshot.lastRollbackReason === "timeout"
        ? ko.firewallRevertedTimeout
        : snapshot.lastRollbackReason === "apply_failed"
          ? ko.firewallRevertedFailed
          : ko.firewallRevertedUser
      : "";

  async function submitPolicy() {
    const ok = await onApplyPolicy?.({
      enabled,
      allowSsh,
      webUiSourceCidr: webUiCidr.trim(),
    });
    if (ok) {
      setPolicyConfirmOpen(false);
    }
  }

  async function submitRule(event: FormEvent) {
    event.preventDefault();
    setRuleError("");
    if (ruleProto === "all" && !ruleSource.trim()) {
      setRuleError(ko.firewallErrInvalidSource);
      return;
    }
    if (ruleProto !== "all" && !rulePort.trim() && !ruleSource.trim()) {
      setRuleError(ko.firewallErrInvalidPort);
      return;
    }
    const ok = await onAddRule?.({
      action: ruleAction,
      protocol: ruleProto,
      port: ruleProto === "all" ? "" : rulePort.trim(),
      sourceCidr: ruleSource.trim(),
      comment: ruleComment.trim(),
      enabled: true,
    });
    if (ok) {
      setRulePort("");
      setRuleSource("");
      setRuleComment("");
      setRuleDialogOpen(false);
    }
  }

  return (
    <div className="firewall-stack">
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

      {snapshot.configConflict && (
        <Alert variant="warning">
          <AlertTriangle size={16} />
          <AlertTitle>{ko.firewallConflictTitle}</AlertTitle>
          <AlertDescription>
            {ko.firewallConflictBody} {snapshot.configIssue}
          </AlertDescription>
        </Alert>
      )}

      {pending && (
        <Alert variant="warning" className="network-pending-banner">
          <AlertTriangle size={16} />
          <AlertTitle>
            {ko.firewallPendingTitle} · {ko.networkRemainingPrefix} {remainingSec}
            {ko.networkSeconds}
          </AlertTitle>
          <AlertDescription>
            <p>{pending.applying ? ko.firewallApplyingChanges : ko.firewallPendingDescription}</p>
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

      <InfoCard title={ko.firewall}>
        <div className="network-card-badges">
          <Badge
            variant={
              !snapshot.packageInstalled
                ? "secondary"
                : snapshot.active
                  ? "success"
                  : "outline"
            }
          >
            {!snapshot.packageInstalled
              ? ko.firewallNotInstalled
              : snapshot.active
                ? ko.firewallActive
                : ko.firewallInactive}
          </Badge>
        </div>
        <p className="empty-copy">{ko.firewallPolicyDescription}</p>

        <form
          className="network-form"
          onSubmit={(event) => {
            event.preventDefault();
            setPolicyConfirmOpen(true);
          }}
        >
          <label className="network-switch-row">
            <Switch checked={enabled} onCheckedChange={setEnabled} disabled={blocked} />
            <span>{ko.firewallEnableToggle}</span>
          </label>
          <label className="network-switch-row">
            <Switch checked={allowSsh} onCheckedChange={setAllowSsh} disabled={blocked} />
            <span>{ko.firewallAllowSsh}</span>
          </label>
          {enabled && !allowSsh && (
            <Alert variant="warning">
              <AlertTriangle size={16} />
              <AlertDescription>{ko.firewallSshWarning}</AlertDescription>
            </Alert>
          )}
          <label className="network-input-group">
            <span>{ko.firewallWebUiSource}</span>
            <Input
              value={webUiCidr}
              onChange={(e) => setWebUiCidr(e.target.value)}
              placeholder="192.168.64.0/24"
              disabled={blocked}
            />
            <small>{ko.firewallWebUiSourceHint}</small>
          </label>
          <div className="network-apply-row">
            <small>{ko.networkAutoRollbackHint}</small>
            <Button type="submit" disabled={blocked}>
              <Shield size={15} />
              {ko.firewallApplyPolicy}
            </Button>
          </div>
        </form>

        <Dialog open={policyConfirmOpen} onOpenChange={setPolicyConfirmOpen}>
          <DialogPopup>
            <DialogHeader>
              <DialogTitle>{ko.firewallPolicyDialogTitle}</DialogTitle>
              <DialogDescription>{ko.firewallPolicyDialogDescription}</DialogDescription>
            </DialogHeader>
            <DialogPanel>
              <InfoRows
                rows={[
                  { label: ko.firewall, value: enabled ? ko.firewallActive : ko.firewallInactive },
                  { label: ko.firewallAllowSsh, value: allowSsh ? ko.firewallAllowed : ko.firewallClosed },
                  { label: ko.firewallWebUiSource, value: webUiCidr.trim() || ko.firewallRuleAnySource },
                ]}
              />
            </DialogPanel>
            <DialogFooter>
              <DialogClose render={<Button variant="outline" disabled={busy} />}>{ko.networkCancel}</DialogClose>
              <Button loading={busy} onClick={() => void submitPolicy()}>
                {ko.networkApplyConfirmButton}
              </Button>
            </DialogFooter>
          </DialogPopup>
        </Dialog>
      </InfoCard>

      <InfoCard title={ko.firewallServicesTitle}>
        <div className="firewall-section-head">
          <p className="empty-copy">{ko.firewallServicesDescription}</p>
          <Button variant="outline" size="sm" disabled={blocked} onClick={() => void onSync?.()}>
            <RefreshCw size={14} />
            {ko.firewallSyncServices}
          </Button>
        </div>
        <div className="table-scroll">
          <Table variant="card" className="data-table">
            <TableHeader>
              <TableRow>
                <TableHead>{ko.firewallServiceHeader}</TableHead>
                <TableHead>{ko.firewallPortHeader}</TableHead>
                <TableHead>{ko.firewallServiceStateHeader}</TableHead>
                <TableHead>{ko.firewallRuleStateHeader}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {snapshot.services.map((svc) => (
                <TableRow key={svc.id}>
                  <TableCell>{serviceLabels[svc.id] ?? svc.id}</TableCell>
                  <TableCell>
                    <code>{`${svc.port}/${svc.protocol}`}</code>
                    {svc.sourceCidr ? ` (${svc.sourceCidr})` : ""}
                  </TableCell>
                  <TableCell>
                    <Badge variant={svc.serviceActive ? "success" : "secondary"}>
                      {svc.serviceActive ? ko.active : ko.inactive}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <Badge variant={svc.allowed ? "success" : "outline"}>
                      {svc.allowed ? ko.firewallAllowed : ko.firewallClosed}
                    </Badge>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      </InfoCard>

      <InfoCard title={ko.firewallCustomRulesTitle}>
        <div className="firewall-section-head">
          <span />
          <Dialog open={ruleDialogOpen} onOpenChange={setRuleDialogOpen}>
            <DialogTrigger render={<Button variant="outline" size="sm" disabled={blocked} />}>
              <Plus size={14} />
              {ko.firewallAddRule}
            </DialogTrigger>
            <DialogPopup>
              <DialogHeader>
                <DialogTitle>{ko.firewallAddRule}</DialogTitle>
              </DialogHeader>
              <form onSubmit={(e) => void submitRule(e)}>
                <DialogPanel>
                  <div className="firewall-rule-form">
                    <label className="network-input-group">
                      <span>{ko.firewallRuleActionHeader}</span>
                      <Select
                        items={[
                          { value: "accept", label: ko.firewallActionAccept },
                          { value: "drop", label: ko.firewallActionDrop },
                        ]}
                        value={ruleAction}
                        onValueChange={(v) => setRuleAction(v as "accept" | "drop")}
                      >
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectPopup>
                          <SelectItem value="accept">{ko.firewallActionAccept}</SelectItem>
                          <SelectItem value="drop">{ko.firewallActionDrop}</SelectItem>
                        </SelectPopup>
                      </Select>
                    </label>
                    <label className="network-input-group">
                      <span>{ko.firewallProtocol}</span>
                      <Select
                        items={[
                          { value: "tcp", label: "TCP" },
                          { value: "udp", label: "UDP" },
                          { value: "all", label: ko.firewallProtoAll },
                        ]}
                        value={ruleProto}
                        onValueChange={(v) => setRuleProto(v as "tcp" | "udp" | "all")}
                      >
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectPopup>
                          <SelectItem value="tcp">TCP</SelectItem>
                          <SelectItem value="udp">UDP</SelectItem>
                          <SelectItem value="all">{ko.firewallProtoAll}</SelectItem>
                        </SelectPopup>
                      </Select>
                    </label>
                    {ruleProto !== "all" && (
                      <label className="network-input-group">
                        <span>{ko.firewallPortRange}</span>
                        <Input
                          value={rulePort}
                          onChange={(e) => setRulePort(e.target.value)}
                          placeholder="8096 또는 8000-8010 (출발지 지정 시 비움=전체)"
                        />
                      </label>
                    )}
                    <label className="network-input-group">
                      <span>{ko.firewallSourceCidr}</span>
                      <Input
                        value={ruleSource}
                        onChange={(e) => setRuleSource(e.target.value)}
                        placeholder="192.168.64.0/24"
                      />
                    </label>
                    <label className="network-input-group">
                      <span>{ko.firewallRuleComment}</span>
                      <Input
                        value={ruleComment}
                        onChange={(e) => setRuleComment(e.target.value)}
                        placeholder="미디어 서버"
                      />
                    </label>
                    {ruleError && (
                      <Alert variant="warning">
                        <AlertTriangle size={16} />
                        <AlertDescription>{ruleError}</AlertDescription>
                      </Alert>
                    )}
                  </div>
                </DialogPanel>
                <DialogFooter>
                  <DialogClose render={<Button variant="outline" disabled={busy} />}>{ko.networkCancel}</DialogClose>
                  <Button type="submit" loading={busy}>
                    {ko.firewallAddRule}
                  </Button>
                </DialogFooter>
              </form>
            </DialogPopup>
          </Dialog>
        </div>

        <div className="table-scroll">
          <Table variant="card" className="data-table">
            <TableHeader>
              <TableRow>
                <TableHead>{ko.firewallOrderHeader}</TableHead>
                <TableHead>{ko.firewallRuleActionHeader}</TableHead>
                <TableHead>{ko.firewallProtocol}</TableHead>
                <TableHead>{ko.firewallPortHeader}</TableHead>
                <TableHead>{ko.firewallSourceCidr}</TableHead>
                <TableHead>{ko.firewallRuleComment}</TableHead>
                <TableHead>{ko.status}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {snapshot.rules.length > 0 ? (
                snapshot.rules.map((rule, index) => {
                  const isDrop = rule.action === "drop";
                  const portText =
                    rule.protocol === "all" || rule.portStart === 0
                      ? ko.trafficPortAll
                      : rule.portStart === rule.portEnd
                        ? String(rule.portStart)
                        : `${rule.portStart}-${rule.portEnd}`;
                  return (
                    <TableRow key={rule.id}>
                      <TableCell>
                        <div className="flex items-center gap-1">
                          <Button
                            variant="ghost"
                            size="icon"
                            disabled={blocked || index === 0}
                            aria-label={ko.firewallMoveUp}
                            onClick={() => void onMoveRule?.({ id: rule.id, direction: "up" })}
                          >
                            <ArrowUp size={13} />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            disabled={blocked || index === snapshot.rules.length - 1}
                            aria-label={ko.firewallMoveDown}
                            onClick={() => void onMoveRule?.({ id: rule.id, direction: "down" })}
                          >
                            <ArrowDown size={13} />
                          </Button>
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant={isDrop ? "error" : "success"}>
                          {isDrop ? ko.firewallActionDrop : ko.firewallActionAccept}
                        </Badge>
                      </TableCell>
                      <TableCell>{rule.protocol.toUpperCase()}</TableCell>
                      <TableCell><code>{portText}</code></TableCell>
                      <TableCell>{rule.sourceCidr || ko.firewallRuleAnySource}</TableCell>
                      <TableCell>{rule.comment || "—"}</TableCell>
                      <TableCell>
                        <Switch
                          checked={rule.enabled}
                          disabled={blocked}
                          onCheckedChange={(checked) => void onToggleRule?.({ id: rule.id, enabled: checked })}
                        />
                      </TableCell>
                      <TableCell>
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={blocked}
                          aria-label={ko.firewallDeleteRule}
                          onClick={() => void onDeleteRule?.(rule.id)}
                        >
                          <Trash2 size={14} />
                        </Button>
                      </TableCell>
                    </TableRow>
                  );
                })
              ) : (
                <TableRow>
                  <TableCell colSpan={8} className="table-empty">
                    {ko.firewallNoRules}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </div>
      </InfoCard>

      <InfoCard title={ko.firewallAutoBlockTitle}>
        <p className="empty-copy">{ko.firewallAutoBlockDesc}</p>
        <form
          className="network-form"
          onSubmit={async (event) => {
            event.preventDefault();
            const allowCidrs = abAllow
              .split(",")
              .map((v) => v.trim())
              .filter(Boolean);
            await onSaveAutoBlock?.({
              enabled: abEnabled,
              maxAttempts: Number.parseInt(abAttempts, 10) || 5,
              windowMinutes: Number.parseInt(abWindow, 10) || 5,
              blockMinutes: Number.parseInt(abDuration, 10) || 0,
              allowCidrs,
            });
          }}
        >
          <label className="network-switch-row">
            <Switch checked={abEnabled} onCheckedChange={setAbEnabled} disabled={blocked} />
            <span>{ko.firewallAutoBlockToggle}</span>
          </label>
          <div className="sharing-limits-grid">
            <label className="network-input-group">
              <span>{ko.firewallAutoBlockAttempts}</span>
              <Input inputMode="numeric" value={abAttempts} onChange={(e) => setAbAttempts(e.target.value)} disabled={blocked} />
            </label>
            <label className="network-input-group">
              <span>{ko.firewallAutoBlockWindow}</span>
              <Input inputMode="numeric" value={abWindow} onChange={(e) => setAbWindow(e.target.value)} disabled={blocked} />
            </label>
            <label className="network-input-group">
              <span>{ko.firewallAutoBlockDuration}</span>
              <Input inputMode="numeric" value={abDuration} onChange={(e) => setAbDuration(e.target.value)} disabled={blocked} />
            </label>
            <label className="network-input-group">
              <span>{ko.firewallAutoBlockAllow}</span>
              <Input value={abAllow} onChange={(e) => setAbAllow(e.target.value)} placeholder="192.168.64.0/24" disabled={blocked} />
            </label>
          </div>
          <div className="network-apply-row">
            <span />
            <Button type="submit" variant="outline" disabled={blocked}>
              <ShieldBan size={15} />
              {ko.firewallAutoBlockSave}
            </Button>
          </div>
        </form>

        <div className="firewall-section-head" style={{ marginTop: 12 }}>
          <span className="empty-copy">{ko.firewallBlockIpAdd}</span>
          <Dialog
            open={blockOpen}
            onOpenChange={(next) => {
              setBlockOpen(next);
              if (next) setBlockError("");
            }}
          >
            <DialogTrigger render={<Button variant="outline" size="sm" disabled={blocked} />}>
              <Plus size={14} />
              {ko.firewallBlockIpAdd}
            </DialogTrigger>
            <DialogPopup>
              <DialogHeader>
                <DialogTitle>{ko.firewallBlockIpAdd}</DialogTitle>
              </DialogHeader>
              <form
                onSubmit={async (event) => {
                  event.preventDefault();
                  setBlockError("");
                  if (!blockCidr.trim()) {
                    setBlockError(ko.firewallErrInvalidSource);
                    return;
                  }
                  const ok = await onAddBlockIP?.({
                    cidr: blockCidr.trim(),
                    reason: "manual",
                    blockMinutes: Number.parseInt(blockDuration, 10) || 0,
                  });
                  if (ok) {
                    setBlockCidr("");
                    setBlockDuration("0");
                    setBlockOpen(false);
                  }
                }}
              >
                <DialogPanel>
                  <div className="firewall-rule-form">
                    <label className="network-input-group">
                      <span>{ko.firewallBlockIpAddr}</span>
                      <Input value={blockCidr} onChange={(e) => setBlockCidr(e.target.value)} placeholder="203.0.113.50 또는 203.0.113.0/24" />
                    </label>
                    <label className="network-input-group">
                      <span>{ko.firewallAutoBlockDuration}</span>
                      <Input inputMode="numeric" value={blockDuration} onChange={(e) => setBlockDuration(e.target.value)} />
                    </label>
                    {blockError && (
                      <Alert variant="warning">
                        <AlertTriangle size={16} />
                        <AlertDescription>{blockError}</AlertDescription>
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
                <TableHead>{ko.firewallBlockIpAddr}</TableHead>
                <TableHead>{ko.firewallBlockIpReason}</TableHead>
                <TableHead>{ko.tlsCertValidity}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {(snapshot.blockedIps ?? []).length > 0 ? (
                (snapshot.blockedIps ?? []).map((entry) => (
                  <TableRow key={entry.cidr}>
                    <TableCell><code>{entry.cidr}</code></TableCell>
                    <TableCell>
                      <Badge variant={entry.reason === "auto" ? "warning" : "error"}>
                        {entry.reason === "auto" ? ko.firewallBlockReasonAuto : ko.firewallBlockReasonManual}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      {entry.expiresAt
                        ? new Date(entry.expiresAt).toLocaleString("ko-KR")
                        : ko.firewallBlockPermanent}
                    </TableCell>
                    <TableCell>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={blocked}
                        onClick={() => void onRemoveBlockIP?.(entry.cidr)}
                      >
                        {ko.firewallBlockIpRemove}
                      </Button>
                    </TableCell>
                  </TableRow>
                ))
              ) : (
                <TableRow>
                  <TableCell colSpan={4} className="table-empty">
                    {ko.firewallBlockIpNone}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </div>
      </InfoCard>

      {tlsSection === null ? null : tlsSection ?? (
        <InfoCard title={ko.firewallHttpsTitle}>
          <InfoRows rows={[{ label: ko.https, value: ko.pendingData }]} />
          <p className="empty-copy">{ko.firewallHttpsPending}</p>
        </InfoCard>
      )}
    </div>
  );
}

export function SecurityPage({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const { snapshot, setSnapshot, loading, failed, refresh } = useFirewall(onSessionExpired ?? (() => {}));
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
      const next = (await response.json()) as FirewallSnapshot;
      setSnapshot(next);
      return true;
    } catch {
      setActionError(ko.firewallErrFailed);
      return false;
    } finally {
      setBusy(false);
    }
  }

  return (
    <Tabs defaultValue="firewall">
      <TabsList variant="underline">
        <TabsTab value="firewall">{ko.securityTabFirewall}</TabsTab>
        <TabsTab value="https">{ko.securityTabHttps}</TabsTab>
        <TabsTab value="audit">{ko.securityTabAudit}</TabsTab>
      </TabsList>

      <TabsPanel value="firewall">
        <FirewallView
          snapshot={snapshot}
          loading={loading}
          failed={failed}
          busy={busy}
          actionError={actionError}
          onRetry={() => void refresh()}
          onApplyPolicy={(payload) => runRequest("/api/security/firewall/policy", "POST", payload)}
          onConfirm={async () => {
            await runRequest("/api/security/firewall/confirm", "POST", {});
          }}
          onRollback={async () => {
            await runRequest("/api/security/firewall/rollback", "POST", {});
          }}
          onSync={async () => {
            await runRequest("/api/security/firewall/sync", "POST", {});
          }}
          onAddRule={(payload) => runRequest("/api/security/firewall/rules", "POST", payload)}
          onToggleRule={async (payload) => {
            await runRequest("/api/security/firewall/rules/toggle", "PUT", payload);
          }}
          onDeleteRule={async (id) => {
            await runRequest(`/api/security/firewall/rules/${encodeURIComponent(id)}`, "DELETE", {});
          }}
          onMoveRule={async (payload) => {
            await runRequest("/api/security/firewall/rules/move", "POST", payload);
          }}
          onSaveAutoBlock={(payload) => runRequest("/api/security/firewall/autoblock", "PUT", payload)}
          onAddBlockIP={(payload) => runRequest("/api/security/firewall/blocks", "POST", payload)}
          onRemoveBlockIP={async (cidr) => {
            await runRequest("/api/security/firewall/blocks/remove", "POST", { cidr });
          }}
          tlsSection={null}
        />
      </TabsPanel>

      <TabsPanel value="https">
        <TLSSection onSessionExpired={onSessionExpired} onPolicyChanged={refresh} />
      </TabsPanel>

      <TabsPanel value="audit">
        <SecurityAuditSection onSessionExpired={onSessionExpired} />
      </TabsPanel>
    </Tabs>
  );
}
