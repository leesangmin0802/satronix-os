import { Checkbox } from "./components/ui/checkbox";
import { Switch } from "./components/ui/switch";
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectPopup,
  SelectItem,
} from "./components/ui/select";
import { Alert, AlertDescription, AlertTitle } from "./components/ui/alert";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "./components/ui/table";
import { Input } from "./components/ui/input";
import {
  useCallback,
  useEffect,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import {
  Dialog,
  DialogTrigger,
  DialogClose,
  DialogPopup,
  DialogHeader,
  DialogPanel,
  DialogFooter,
  DialogTitle,
  DialogDescription,
} from "./components/ui/dialog";
import {
  Blocks,
  Folder,
  FolderOpen,
  Globe,
  KeyRound,
  Lock,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Users,
  X,
} from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card } from "./components/ui/card";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { InfoCard, InfoRows } from "./system-information";
import { ko } from "./messages";
import { useFileSettings } from "./file-manager";
import {
  fetchAdminSessions,
  LogoutButton,
  PasswordForm,
  revokeOtherSessions,
  updateAdminProfile,
  type ActiveSession,
  type AdminActions,
} from "./auth";
import { CopyButton, PageSkeleton } from "./ui-helpers";

type ServiceAccess = "" | "allow" | "deny";
type ServiceKey = "webFiles" | "smb" | "sftp" | "ftp" | "docker";
type ServicePermissions = Partial<Record<ServiceKey, ServiceAccess>>;
type ShareGrantInput = { shareId: string; access: "" | "read" | "write" };
type User = {
  name: string;
  email?: string;
  description?: string;
  groups: string[];
  enabled: boolean;
  disallowPasswordChange?: boolean;
  quotaMb?: number;
  speedLimitKbps?: number;
  services?: ServicePermissions;
};
type Group = {
  name: string;
  description?: string;
  system?: boolean;
  quotaMb?: number;
  speedLimitKbps?: number;
  services?: ServicePermissions;
};
type Grant = { kind: "user" | "group"; name: string; access: "read" | "write" };
type Share = {
  id: string;
  name: string;
  volumeId: string;
  grants: Grant[];
  recycle: boolean;
  archived: boolean;
  deleting?: boolean;
  deleteError?: string;
};
type Volume = { id: string; name: string; path: string };
type Snapshot = {
  enabled: boolean;
  active: boolean;
  users: User[];
  groups: Group[];
  shares: Share[];
  volumes: Volume[];
  configurationChanged: boolean;
  configurationIssue?: string;
};
type Action = {
  action: string;
  name?: string;
  password?: string;
  email?: string;
  description?: string;
  groups?: string[];
  members?: string[];
  enabled?: boolean;
  disabled?: boolean;
  disallowPasswordChange?: boolean;
  quotaMb?: number;
  speedLimitKbps?: number;
  services?: ServicePermissions;
  sharePermissions?: ShareGrantInput[];
  id?: string;
  volumeId?: string;
  recycle?: boolean;
  grants?: Grant[];
  confirmation?: string;
};
type Apply = (action: Action) => Promise<void>;
const errors: Record<string, string> = {
  invalid_user: ko.shareInvalidAccount,
  invalid_password: ko.shareInvalidPassword,
  invalid_group: ko.shareInvalidAccount,
  invalid_share: ko.shareInvalidName,
  invalid_grant: ko.shareInvalidPermission,
  name_exists: ko.shareNameExists,
  confirmation_required: ko.shareConfirmationRequired,
  sharing_config_changed: ko.shareConfigChanged,
  share_volume_unavailable: ko.shareNoVolume,
  share_path_unsafe: ko.sharePathUnsafe,
  smb_service_failed: ko.shareServiceFailed,
  smb_config_invalid: ko.shareConfigInvalid,
  smb_password_failed: ko.sharePasswordFailed,
  smb_account_failed: ko.shareAccountFailed,
  account_changed: ko.shareAccountChanged,
  entry_limit: ko.shareEntryLimit,
  group_protected: ko.shareProtectedGroup,
  sharing_unavailable: ko.shareUnavailable,
};
function failure(code?: string) {
  return errors[code ?? ""] ?? ko.shareOperationFailed;
}
export function useSharing(poll = false) {
  const [data, setData] = useState<Snapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const response = await fetch("/api/sharing", {
        cache: "no-store",
        signal: AbortSignal.timeout(8000),
      });
      if (!response.ok) throw new Error(ko.shareUnavailable);
      const snapshot = (await response.json()) as Snapshot;
      if (
        !Array.isArray(snapshot.users) ||
        !Array.isArray(snapshot.groups) ||
        !Array.isArray(snapshot.shares) ||
        !Array.isArray(snapshot.volumes)
      )
        throw new Error(ko.shareUnavailable);
      setData(snapshot);
      setError("");
    } catch {
      setError(ko.shareUnavailable);
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    void refresh();
    if (poll) {
      const timer = setInterval(refresh, 10000);
      return () => clearInterval(timer);
    }
  }, [poll, refresh]);
  const apply: Apply = async (action) => {
    const response = await fetch("/api/sharing/actions", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Satronix-Request": "1",
      },
      body: JSON.stringify(action),
      signal: AbortSignal.timeout(15000),
    });
    if (!response.ok) {
      const result = await response.json().catch(() => ({}));
      throw new Error(failure(result.code));
    }
    setData((await response.json()) as Snapshot);
    setError("");
  };
  return { data, loading, error, refresh, apply };
}

function GridTable({
  columns,
  rows,
  empty,
}: {
  columns: string[];
  rows: { key: string; cells: ReactNode[] }[];
  empty: string;
}) {
  return (
    <div className="table-scroll">
      <Table variant="card" className="data-table storage-table">
        <TableHeader>
          <TableRow>
            {columns.map((column) => (
              <TableHead key={column} scope="col">
                {column}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length ? (
            rows.map((row) => (
              <TableRow key={row.key}>
                {row.cells.map((cell, index) => (
                  <TableCell key={columns[index]}>{cell}</TableCell>
                ))}
              </TableRow>
            ))
          ) : (
            <TableRow>
              <TableCell colSpan={columns.length} className="table-empty">
                {empty}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </div>
  );
}

type DialogProps = {
  title: string;
  description?: string;
  trigger: ReactNode;
  disabled?: boolean;
  valid?: boolean;
  submitLabel?: string;
  onSubmit: () => Promise<void>;
  onOpen?: () => void;
  onClose?: () => void;
  children: ReactNode;
};
function SharingDialog({
  title,
  description,
  trigger,
  disabled,
  valid = true,
  submitLabel = ko.save,
  onSubmit,
  onOpen,
  onClose,
  children,
}: DialogProps) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!valid || busy) return;
    setBusy(true);
    setError("");
    try {
      await onSubmit();
      onClose?.();
      setOpen(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (!busy) {
          if (value) onOpen?.();
          else onClose?.();
          setOpen(value);
          setError("");
        }
      }}
    >
      <DialogTrigger render={<Button variant="outline" disabled={disabled} />}>
        {trigger}
      </DialogTrigger>
      <DialogPopup className="max-w-xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>{title}</DialogTitle>
            {description && (
              <DialogDescription>{description}</DialogDescription>
            )}
          </div>
          <DialogClose
            render={
              <Button
                variant="ghost"
                size="icon"
                disabled={busy}
                aria-label={ko.close}
              />
            }
          >
            <X size={18} />
          </DialogClose>
        </DialogHeader>
        <form className="volume-form" onSubmit={submit}>
          <div className="package-dialog-panel volume-fields sharing-fields">
            {children}
            {error && (
              <p className="volume-error" role="alert">
                {error}
              </p>
            )}
          </div>
          <DialogFooter className="items-center justify-between">
            <DialogClose render={<Button variant="outline" disabled={busy} />}>
              {ko.close}
            </DialogClose>
            <Button type="submit" disabled={!valid || busy} loading={busy}>
              {submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  );
}
function ChoiceSelect({
  label,
  value,
  onChange,
  items,
  disabled,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  items: { value: string; label: string }[];
  disabled?: boolean;
}) {
  return (
    <Select
      items={items}
      value={value}
      onValueChange={(next) => {
        if (next !== null) onChange(next);
      }}
      disabled={disabled}
    >
      <SelectTrigger aria-label={label}>
        <SelectValue />
      </SelectTrigger>
      <SelectPopup>
        {items.map((item) => (
          <SelectItem value={item.value} key={item.value}>
            {item.label}
          </SelectItem>
        ))}
      </SelectPopup>
    </Select>
  );
}
function Field({
  label,
  value,
  onChange,
  placeholder,
  secret = false,
  inputType,
  maxLength,
  hint,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  secret?: boolean;
  inputType?: "text" | "email" | "number";
  maxLength?: number;
  hint?: string;
}) {
  return (
    <label className="volume-field">
      {label}
      <Input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        type={secret ? "password" : (inputType ?? "text")}
        min={inputType === "number" ? 0 : undefined}
        autoComplete={secret ? "new-password" : "off"}
        maxLength={secret ? 128 : (maxLength ?? 48)}
      />
      {hint && <small>{hint}</small>}
    </label>
  );
}
const validAccount = (value: string) =>
  /^[a-z][a-z0-9_-]{0,23}$/.test(value) &&
  !["admin", "root", "nobody"].includes(value) &&
  !value.startsWith("satronix");
const validPassword = (value: string) =>
  [...value].length >= 15 &&
  new TextEncoder().encode(value).length <= 128 &&
  !/[\p{Cc}]/u.test(value);
const validShare = (value: string) =>
  /^[A-Za-z0-9][A-Za-z0-9 _-]{0,47}$/.test(value) &&
  value === value.trim() &&
  !["global", "homes", "printers"].includes(value.toLowerCase());
const validEmail = (value: string) =>
  value.trim() === "" || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value.trim());
const parseLimitInput = (value: string) => {
  const trimmed = value.trim();
  if (trimmed === "") return 0;
  const num = Number(trimmed);
  return Number.isInteger(num) && num >= 0 ? num : -1;
};

const serviceDefs: { key: ServiceKey; label: string }[] = [
  { key: "webFiles", label: ko.webFiles },
  { key: "smb", label: ko.smb },
  { key: "sftp", label: "SFTP" },
  { key: "ftp", label: ko.ftpService },
  { key: "docker", label: ko.dockerService },
];

export function effectiveServiceAccess(
  user: User,
  groups: Group[],
  key: ServiceKey,
): "allow" | "deny" {
  const direct = user.services?.[key];
  if (direct === "allow" || direct === "deny") return direct;
  for (const groupName of user.groups) {
    const group = groups.find((g) => g.name === groupName);
    if (group?.services?.[key] === "deny") return "deny";
  }
  return "allow";
}

function shareAccessForSubject(
  share: Share,
  kind: "user" | "group",
  name: string,
): "" | "read" | "write" {
  return (
    share.grants.find((g) => g.kind === kind && g.name === name)?.access ?? ""
  );
}

function effectiveGroupShareAccess(
  userGroups: string[],
  share: Share,
): "" | "read" | "write" {
  let rank = 0;
  for (const g of share.grants) {
    if (g.kind === "group" && userGroups.includes(g.name)) {
      if (g.access === "write") return "write";
      if (g.access === "read") rank = 1;
    }
  }
  return rank === 1 ? "read" : "";
}

export function effectiveShareAccess(
  user: User,
  share: Share,
): "" | "read" | "write" {
  const direct = shareAccessForSubject(share, "user", user.name);
  if (direct) return direct;
  return effectiveGroupShareAccess(user.groups, share);
}

function shareAccessLabel(access: "" | "read" | "write") {
  if (access === "write") return ko.shareWrite;
  if (access === "read") return ko.shareRead;
  return ko.shareNoAccess;
}

function formatQuotaMB(mb?: number) {
  return mb && mb > 0 ? `${mb.toLocaleString("ko-KR")} MB` : ko.unlimited;
}

function formatSpeedKBps(kbps?: number) {
  return kbps && kbps > 0 ? `${kbps.toLocaleString("ko-KR")} KB/s` : ko.unlimited;
}

function AccountDialog({
  groups,
  apply,
  disabled,
}: {
  groups: Group[];
  apply: Apply;
  disabled: boolean;
}) {
  const defaultGroups = groups.some((g) => g.name === "users") ? ["users"] : [];
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [description, setDescription] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [disallowPasswordChange, setDisallowPasswordChange] = useState(false);
  const [quotaInput, setQuotaInput] = useState("0");
  const [speedInput, setSpeedInput] = useState("0");
  const [selected, setSelected] = useState<string[]>(defaultGroups);
  const quotaMb = parseLimitInput(quotaInput);
  const speedLimitKbps = parseLimitInput(speedInput);
  const valid =
    validAccount(name) &&
    validPassword(password) &&
    password === confirm &&
    validEmail(email) &&
    quotaMb >= 0 &&
    speedLimitKbps >= 0;

  function reset() {
    setName("");
    setEmail("");
    setDescription("");
    setPassword("");
    setConfirm("");
    setDisallowPasswordChange(false);
    setQuotaInput("0");
    setSpeedInput("0");
    setSelected(groups.some((g) => g.name === "users") ? ["users"] : []);
  }

  return (
    <SharingDialog
      title={ko.shareAddUser}
      description={ko.shareUserHint}
      trigger={
        <>
          <Plus size={16} />
          {ko.shareAddUser}
        </>
      }
      disabled={disabled}
      valid={valid}
      submitLabel={ko.add}
      onOpen={reset}
      onClose={() => {
        setPassword("");
        setConfirm("");
      }}
      onSubmit={async () => {
        await apply({
          action: "user-create",
          name,
          email: email.trim(),
          description: description.trim(),
          groups: selected,
          enabled: true,
          disallowPasswordChange,
          quotaMb,
          speedLimitKbps,
          password,
        });
        reset();
      }}
    >
      <Field
        label={ko.name}
        value={name}
        onChange={setName}
        hint={ko.shareAccountNameHint}
        placeholder="files-user"
      />
      <Field
        label={ko.email}
        value={email}
        onChange={setEmail}
        inputType="email"
        maxLength={254}
        placeholder={ko.emailPlaceholder}
      />
      <Field
        label={ko.description}
        value={description}
        onChange={setDescription}
        maxLength={200}
        placeholder={ko.descriptionPlaceholder}
      />
      <Field
        label={ko.password}
        value={password}
        onChange={setPassword}
        secret
        hint={ko.sharePasswordHint}
      />
      <Field
        label={ko.confirmPassword}
        value={confirm}
        onChange={setConfirm}
        secret
      />
      <div className="sharing-limits-grid">
        <Field
          label={ko.quotaLimitMB}
          value={quotaInput}
          onChange={setQuotaInput}
          inputType="number"
          maxLength={10}
          hint={ko.quotaUnlimitedHint}
        />
        <Field
          label={ko.speedLimitKBps}
          value={speedInput}
          onChange={setSpeedInput}
          inputType="number"
          maxLength={10}
          hint={ko.speedUnlimitedHint}
        />
      </div>
      <label className="sharing-check">
        <Switch
          checked={disallowPasswordChange}
          onCheckedChange={setDisallowPasswordChange}
          aria-label={ko.disallowPasswordChange}
        />
        {ko.disallowPasswordChange}
      </label>
      <fieldset className="sharing-fieldset">
        <legend>{ko.groups}</legend>
        {groups.length ? (
          groups.map((group) => (
            <label className="sharing-check" key={group.name}>
              <Checkbox
                aria-label={group.name}
                checked={selected.includes(group.name)}
                onCheckedChange={(checked) =>
                  setSelected(
                    checked
                      ? [...selected, group.name]
                      : selected.filter((g) => g !== group.name),
                  )
                }
              />
              {group.name}
            </label>
          ))
        ) : (
          <small>{ko.shareNoGroups}</small>
        )}
      </fieldset>
    </SharingDialog>
  );
}

function UserManageDialog({
  user,
  data,
  apply,
  disabled,
}: {
  user: User;
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
}) {
  const activeShares = data.shares.filter((share) => !share.archived);
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState("info");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [email, setEmail] = useState(user.email ?? "");
  const [description, setDescription] = useState(user.description ?? "");
  const [enabled, setEnabled] = useState(user.enabled);
  const [disallowPasswordChange, setDisallowPasswordChange] = useState(
    Boolean(user.disallowPasswordChange),
  );
  const [selectedGroups, setSelectedGroups] = useState<string[]>(user.groups);
  const [quotaInput, setQuotaInput] = useState(String(user.quotaMb ?? 0));
  const [speedInput, setSpeedInput] = useState(
    String(user.speedLimitKbps ?? 0),
  );
  const [services, setServices] = useState<ServicePermissions>(
    user.services ?? {},
  );
  const [shareGrants, setShareGrants] = useState<
    Record<string, "" | "read" | "write">
  >({});

  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [deleteConfirm, setDeleteConfirm] = useState("");

  function initFromProps() {
    setEmail(user.email ?? "");
    setDescription(user.description ?? "");
    setEnabled(user.enabled);
    setDisallowPasswordChange(Boolean(user.disallowPasswordChange));
    setSelectedGroups(user.groups);
    setQuotaInput(String(user.quotaMb ?? 0));
    setSpeedInput(String(user.speedLimitKbps ?? 0));
    setServices(user.services ?? {});
    const nextGrants: Record<string, "" | "read" | "write"> = {};
    for (const share of activeShares) {
      nextGrants[share.id] = shareAccessForSubject(share, "user", user.name);
    }
    setShareGrants(nextGrants);
    setPassword("");
    setConfirm("");
    setDeleteConfirm("");
    setError("");
    setNotice("");
  }

  const quotaMb = parseLimitInput(quotaInput);
  const speedLimitKbps = parseLimitInput(speedInput);
  const profileValid = validEmail(email) && quotaMb >= 0 && speedLimitKbps >= 0;

  async function runAction(action: Action, okNotice = "", closeAfter = false) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await apply(action);
      if (closeAfter) {
        setOpen(false);
        return;
      }
      if (okNotice) setNotice(okNotice);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setBusy(false);
    }
  }

  async function saveProfileAndGrants(event: FormEvent) {
    event.preventDefault();
    if (!profileValid || busy) return;
    await runAction(
      {
        action: "user-update",
        name: user.name,
        email: email.trim(),
        description: description.trim(),
        groups: selectedGroups,
        enabled,
        disallowPasswordChange,
        quotaMb,
        speedLimitKbps,
        services,
        sharePermissions: activeShares.map((s) => ({
          shareId: s.id,
          access: shareGrants[s.id] ?? "",
        })),
      },
      ko.profileSaved,
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (busy) return;
        if (next) {
          initFromProps();
          setTab("info");
        }
        setOpen(next);
      }}
    >
      <DialogTrigger
        render={<Button size="sm" variant="outline" disabled={disabled} />}
      >
        <SlidersHorizontal size={14} aria-hidden="true" />
        {ko.shareManagement}
      </DialogTrigger>
      <DialogPopup className="max-w-2xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle className="flex items-center gap-2">
              <Users size={18} aria-hidden="true" />
              <span>{user.name}</span>
              <Badge variant={user.enabled ? "success" : "outline"}>
                {user.enabled ? ko.active : ko.inactive}
              </Badge>
            </DialogTitle>
            <DialogDescription>{ko.shareUserHint}</DialogDescription>
          </div>
          <DialogClose
            render={
              <Button
                variant="ghost"
                size="icon"
                disabled={busy}
                aria-label={ko.close}
              />
            }
          >
            <X size={18} />
          </DialogClose>
        </DialogHeader>
        <DialogPanel className="grid gap-4">
          <Tabs value={tab} onValueChange={setTab}>
            <TabsList variant="underline">
              <TabsTab value="info">{ko.userManageTabInfo}</TabsTab>
              <TabsTab value="shares">{ko.userManageTabShares}</TabsTab>
              <TabsTab value="services">{ko.userManageTabServices}</TabsTab>
              <TabsTab value="security">{ko.userManageTabSecurity}</TabsTab>
              <TabsTab value="delete">{ko.userManageTabDelete}</TabsTab>
            </TabsList>

            <TabsPanel value="info">
              <form className="sharing-tabs-panel" onSubmit={saveProfileAndGrants}>
                <Field
                  label={ko.email}
                  value={email}
                  onChange={setEmail}
                  inputType="email"
                  maxLength={254}
                  placeholder={ko.emailPlaceholder}
                />
                <Field
                  label={ko.description}
                  value={description}
                  onChange={setDescription}
                  maxLength={200}
                  placeholder={ko.descriptionPlaceholder}
                />
                <label className="sharing-check">
                  <Switch
                    checked={enabled}
                    onCheckedChange={setEnabled}
                    aria-label={ko.shareAccountEnabled}
                  />
                  {ko.shareAccountEnabled}
                </label>
                <label className="sharing-check">
                  <Switch
                    checked={disallowPasswordChange}
                    onCheckedChange={setDisallowPasswordChange}
                    aria-label={ko.disallowPasswordChange}
                  />
                  {ko.disallowPasswordChange}
                </label>
                <fieldset className="sharing-fieldset">
                  <legend>{ko.groups}</legend>
                  {data.groups.map((group) => (
                    <label className="sharing-check" key={group.name}>
                      <Checkbox
                        aria-label={group.name}
                        checked={selectedGroups.includes(group.name)}
                        onCheckedChange={(checked) =>
                          setSelectedGroups(
                            checked
                              ? [...selectedGroups, group.name]
                              : selectedGroups.filter((g) => g !== group.name),
                          )
                        }
                      />
                      <span>{group.name}</span>
                      {group.system && (
                        <Badge variant="info">{ko.systemBuiltinGroup}</Badge>
                      )}
                    </label>
                  ))}
                </fieldset>
                <DialogFooter className="justify-end">
                  <Button type="submit" disabled={!profileValid || busy} loading={busy}>
                    {ko.save}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>

            <TabsPanel value="shares">
              <form className="sharing-tabs-panel" onSubmit={saveProfileAndGrants}>
                {activeShares.length === 0 ? (
                  <p className="empty-copy">{ko.shareNoShares}</p>
                ) : (
                  <div className="sharing-fieldset">
                    {activeShares.map((share) => {
                      const inherited = effectiveGroupShareAccess(
                        selectedGroups,
                        share,
                      );
                      const direct = shareGrants[share.id] ?? "";
                      const effective = direct || inherited;
                      return (
                        <div className="sharing-permission" key={share.id}>
                          <span>
                            <strong>{share.name}</strong>
                            <small>
                              {ko.inheritedFromGroup}:{" "}
                              {shareAccessLabel(inherited)} ·{" "}
                              {ko.effectivePermission}:{" "}
                              {shareAccessLabel(effective)}
                            </small>
                          </span>
                          <ChoiceSelect
                            label={share.name}
                            value={direct}
                            disabled={busy}
                            onChange={(val) =>
                              setShareGrants((prev) => ({
                                ...prev,
                                [share.id]: val as "" | "read" | "write",
                              }))
                            }
                            items={[
                              { value: "", label: ko.shareNoDirectAccess },
                              { value: "read", label: ko.shareRead },
                              { value: "write", label: ko.shareWrite },
                            ]}
                          />
                        </div>
                      );
                    })}
                  </div>
                )}
                <DialogFooter className="justify-end">
                  <Button type="submit" disabled={!profileValid || busy} loading={busy}>
                    {ko.save}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>

            <TabsPanel value="services">
              <form className="sharing-tabs-panel" onSubmit={saveProfileAndGrants}>
                <div className="sharing-limits-grid">
                  <Field
                    label={ko.quotaLimitMB}
                    value={quotaInput}
                    onChange={setQuotaInput}
                    inputType="number"
                    maxLength={10}
                    hint={ko.quotaUnlimitedHint}
                  />
                  <Field
                    label={ko.speedLimitKBps}
                    value={speedInput}
                    onChange={setSpeedInput}
                    inputType="number"
                    maxLength={10}
                    hint={ko.speedUnlimitedHint}
                  />
                </div>
                <fieldset className="sharing-fieldset">
                  <legend>{ko.servicePermissionsTitle}</legend>
                  {serviceDefs.map(({ key, label }) => {
                    const effective = effectiveServiceAccess(
                      { ...user, groups: selectedGroups, services },
                      data.groups,
                      key,
                    );
                    return (
                      <div className="sharing-permission" key={key}>
                        <span>
                          <strong>{label}</strong>
                          <small>
                            {ko.effectivePermission}:{" "}
                            {effective === "deny" ? ko.deny : ko.allow}
                          </small>
                        </span>
                        <ChoiceSelect
                          label={label}
                          value={services[key] ?? ""}
                          disabled={busy}
                          onChange={(val) =>
                            setServices((prev) => ({
                              ...prev,
                              [key]: val as ServiceAccess,
                            }))
                          }
                          items={[
                            { value: "", label: ko.inheritGroup },
                            { value: "allow", label: ko.allow },
                            { value: "deny", label: ko.deny },
                          ]}
                        />
                      </div>
                    );
                  })}
                </fieldset>
                <DialogFooter className="justify-end">
                  <Button type="submit" disabled={!profileValid || busy} loading={busy}>
                    {ko.save}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>

            <TabsPanel value="security">
              <div className="sharing-tabs-panel">
                <form
                  className="sharing-fieldset"
                  onSubmit={async (e) => {
                    e.preventDefault();
                    if (
                      !validPassword(password) ||
                      password !== confirm ||
                      busy
                    )
                      return;
                    await runAction(
                      {
                        action: "user-password",
                        name: user.name,
                        password,
                      },
                      ko.passwordChanged,
                    );
                    setPassword("");
                    setConfirm("");
                  }}
                >
                  <legend className="flex items-center gap-1.5">
                    <KeyRound size={14} aria-hidden="true" />
                    {ko.changePassword}
                  </legend>
                  <Field
                    label={ko.newPassword}
                    value={password}
                    onChange={setPassword}
                    secret
                    hint={ko.sharePasswordHint}
                  />
                  <Field
                    label={ko.confirmPassword}
                    value={confirm}
                    onChange={setConfirm}
                    secret
                  />
                  <DialogFooter className="justify-end">
                    <Button
                      type="submit"
                      disabled={
                        !validPassword(password) || password !== confirm || busy
                      }
                      loading={busy}
                    >
                      {ko.changePassword}
                    </Button>
                  </DialogFooter>
                </form>

                <div className="sharing-fieldset">
                  <div className="sharing-permission">
                    <span>
                      <strong>{ko.forceLogoutUser}</strong>
                      <small>{ko.sessionPolicyValue}</small>
                    </span>
                    <Button
                      type="button"
                      variant="outline"
                      disabled={busy}
                      onClick={() =>
                        runAction(
                          { action: "user-revoke-sessions", name: user.name },
                          ko.forceLogoutDone,
                        )
                      }
                    >
                      {ko.forceLogoutUser}
                    </Button>
                  </div>
                </div>
              </div>
            </TabsPanel>

            <TabsPanel value="delete">
              <form
                className="sharing-tabs-panel"
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (deleteConfirm !== user.name || busy) return;
                  await runAction(
                    {
                      action: "user-delete",
                      name: user.name,
                      confirmation: deleteConfirm,
                    },
                    "",
                    true,
                  );
                }}
              >
                <p className="empty-copy">{ko.shareDeleteUserHint}</p>
                <Field
                  label={ko.shareTypeName}
                  value={deleteConfirm}
                  onChange={setDeleteConfirm}
                  placeholder={user.name}
                />
                <DialogFooter className="justify-end">
                  <Button
                    type="submit"
                    variant="destructive"
                    disabled={deleteConfirm !== user.name || busy}
                    loading={busy}
                  >
                    <Trash2 size={14} aria-hidden="true" />
                    {ko.delete}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>
          </Tabs>
          {error && (
            <p className="volume-error" role="alert">
              {error}
            </p>
          )}
          {notice && <p className="empty-copy">{notice}</p>}
        </DialogPanel>
      </DialogPopup>
    </Dialog>
  );
}

function GroupDialog({
  users,
  apply,
  disabled,
}: {
  users: User[];
  apply: Apply;
  disabled: boolean;
}) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [members, setMembers] = useState<string[]>([]);
  const [quotaInput, setQuotaInput] = useState("0");
  const [speedInput, setSpeedInput] = useState("0");
  const quotaMb = parseLimitInput(quotaInput);
  const speedLimitKbps = parseLimitInput(speedInput);

  function reset() {
    setName("");
    setDescription("");
    setMembers([]);
    setQuotaInput("0");
    setSpeedInput("0");
  }

  return (
    <SharingDialog
      title={ko.shareAddGroup}
      trigger={
        <>
          <Plus size={16} />
          {ko.shareAddGroup}
        </>
      }
      disabled={disabled}
      valid={validAccount(name) && quotaMb >= 0 && speedLimitKbps >= 0}
      onOpen={reset}
      onSubmit={async () => {
        await apply({
          action: "group-create",
          name,
          description: description.trim(),
          members,
          quotaMb,
          speedLimitKbps,
        });
        reset();
      }}
      submitLabel={ko.add}
    >
      <Field
        label={ko.name}
        value={name}
        onChange={setName}
        placeholder="team"
        hint={ko.shareAccountNameHint}
      />
      <Field
        label={ko.description}
        value={description}
        onChange={setDescription}
        maxLength={200}
        placeholder={ko.descriptionPlaceholder}
      />
      <div className="sharing-limits-grid">
        <Field
          label={ko.quotaLimitMB}
          value={quotaInput}
          onChange={setQuotaInput}
          inputType="number"
          maxLength={10}
          hint={ko.quotaUnlimitedHint}
        />
        <Field
          label={ko.speedLimitKBps}
          value={speedInput}
          onChange={setSpeedInput}
          inputType="number"
          maxLength={10}
          hint={ko.speedUnlimitedHint}
        />
      </div>
      <fieldset className="sharing-fieldset">
        <legend>{ko.shareMembers}</legend>
        {users.length ? (
          users.map((user) => (
            <label className="sharing-check" key={user.name}>
              <Checkbox
                aria-label={user.name}
                checked={members.includes(user.name)}
                onCheckedChange={(checked) =>
                  setMembers(
                    checked
                      ? [...members, user.name]
                      : members.filter((u) => u !== user.name),
                  )
                }
              />
              {user.name}
            </label>
          ))
        ) : (
          <small>{ko.shareNoUsers}</small>
        )}
      </fieldset>
    </SharingDialog>
  );
}

function GroupManageDialog({
  group,
  data,
  apply,
  disabled,
}: {
  group: Group;
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
}) {
  const activeShares = data.shares.filter((share) => !share.archived);
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState("info");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [description, setDescription] = useState(group.description ?? "");
  const [members, setMembers] = useState<string[]>([]);
  const [quotaInput, setQuotaInput] = useState(String(group.quotaMb ?? 0));
  const [speedInput, setSpeedInput] = useState(
    String(group.speedLimitKbps ?? 0),
  );
  const [services, setServices] = useState<ServicePermissions>(
    group.services ?? {},
  );
  const [shareGrants, setShareGrants] = useState<
    Record<string, "" | "read" | "write">
  >({});
  const [deleteConfirm, setDeleteConfirm] = useState("");

  function initFromProps() {
    setDescription(group.description ?? "");
    setMembers(
      data.users
        .filter((u) => u.groups.includes(group.name))
        .map((u) => u.name),
    );
    setQuotaInput(String(group.quotaMb ?? 0));
    setSpeedInput(String(group.speedLimitKbps ?? 0));
    setServices(group.services ?? {});
    const nextGrants: Record<string, "" | "read" | "write"> = {};
    for (const share of activeShares) {
      nextGrants[share.id] = shareAccessForSubject(share, "group", group.name);
    }
    setShareGrants(nextGrants);
    setDeleteConfirm("");
    setError("");
    setNotice("");
  }

  const quotaMb = parseLimitInput(quotaInput);
  const speedLimitKbps = parseLimitInput(speedInput);
  const valid = quotaMb >= 0 && speedLimitKbps >= 0;

  async function runAction(action: Action, okNotice = "", closeAfter = false) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await apply(action);
      if (closeAfter) {
        setOpen(false);
        return;
      }
      if (okNotice) setNotice(okNotice);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setBusy(false);
    }
  }

  async function saveGroup(event: FormEvent) {
    event.preventDefault();
    if (!valid || busy) return;
    await runAction(
      {
        action: "group-update",
        name: group.name,
        description: description.trim(),
        members,
        quotaMb,
        speedLimitKbps,
        services,
        sharePermissions: activeShares.map((s) => ({
          shareId: s.id,
          access: shareGrants[s.id] ?? "",
        })),
      },
      ko.profileSaved,
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (busy) return;
        if (next) {
          initFromProps();
          setTab("info");
        }
        setOpen(next);
      }}
    >
      <DialogTrigger
        render={<Button size="sm" variant="outline" disabled={disabled} />}
      >
        <SlidersHorizontal size={14} aria-hidden="true" />
        {ko.shareManagement}
      </DialogTrigger>
      <DialogPopup className="max-w-2xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle className="flex items-center gap-2">
              <Users size={18} aria-hidden="true" />
              <span>{group.name}</span>
              {group.system && (
                <Badge variant="info">{ko.systemBuiltinGroup}</Badge>
              )}
            </DialogTitle>
            <DialogDescription>{ko.usersDescription}</DialogDescription>
          </div>
          <DialogClose
            render={
              <Button
                variant="ghost"
                size="icon"
                disabled={busy}
                aria-label={ko.close}
              />
            }
          >
            <X size={18} />
          </DialogClose>
        </DialogHeader>
        <DialogPanel className="grid gap-4">
          <Tabs value={tab} onValueChange={setTab}>
            <TabsList variant="underline">
              <TabsTab value="info">{ko.groupManageTabInfo}</TabsTab>
              <TabsTab value="shares">{ko.userManageTabShares}</TabsTab>
              <TabsTab value="services">{ko.userManageTabServices}</TabsTab>
              <TabsTab value="delete">{ko.userManageTabDelete}</TabsTab>
            </TabsList>

            <TabsPanel value="info">
              <form className="sharing-tabs-panel" onSubmit={saveGroup}>
                <Field
                  label={ko.description}
                  value={description}
                  onChange={setDescription}
                  maxLength={200}
                  placeholder={ko.descriptionPlaceholder}
                />
                <fieldset className="sharing-fieldset">
                  <legend>{ko.shareMembers}</legend>
                  {data.users.length ? (
                    data.users.map((user) => (
                      <label className="sharing-check" key={user.name}>
                        <Checkbox
                          aria-label={user.name}
                          checked={members.includes(user.name)}
                          onCheckedChange={(checked) =>
                            setMembers(
                              checked
                                ? [...members, user.name]
                                : members.filter((u) => u !== user.name),
                            )
                          }
                        />
                        {user.name}
                      </label>
                    ))
                  ) : (
                    <small>{ko.shareNoUsers}</small>
                  )}
                </fieldset>
                <DialogFooter className="justify-end">
                  <Button type="submit" disabled={!valid || busy} loading={busy}>
                    {ko.save}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>

            <TabsPanel value="shares">
              <form className="sharing-tabs-panel" onSubmit={saveGroup}>
                {activeShares.length === 0 ? (
                  <p className="empty-copy">{ko.shareNoShares}</p>
                ) : (
                  <div className="sharing-fieldset">
                    {activeShares.map((share) => (
                      <div className="sharing-permission" key={share.id}>
                        <span>
                          <strong>{share.name}</strong>
                        </span>
                        <ChoiceSelect
                          label={share.name}
                          value={shareGrants[share.id] ?? ""}
                          disabled={busy}
                          onChange={(val) =>
                            setShareGrants((prev) => ({
                              ...prev,
                              [share.id]: val as "" | "read" | "write",
                            }))
                          }
                          items={[
                            { value: "", label: ko.shareNoDirectAccess },
                            { value: "read", label: ko.shareRead },
                            { value: "write", label: ko.shareWrite },
                          ]}
                        />
                      </div>
                    ))}
                  </div>
                )}
                <DialogFooter className="justify-end">
                  <Button type="submit" disabled={!valid || busy} loading={busy}>
                    {ko.save}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>

            <TabsPanel value="services">
              <form className="sharing-tabs-panel" onSubmit={saveGroup}>
                <div className="sharing-limits-grid">
                  <Field
                    label={ko.quotaLimitMB}
                    value={quotaInput}
                    onChange={setQuotaInput}
                    inputType="number"
                    maxLength={10}
                    hint={ko.quotaUnlimitedHint}
                  />
                  <Field
                    label={ko.speedLimitKBps}
                    value={speedInput}
                    onChange={setSpeedInput}
                    inputType="number"
                    maxLength={10}
                    hint={ko.speedUnlimitedHint}
                  />
                </div>
                <fieldset className="sharing-fieldset">
                  <legend>{ko.servicePermissionsTitle}</legend>
                  {serviceDefs.map(({ key, label }) => (
                    <div className="sharing-permission" key={key}>
                      <span>
                        <strong>{label}</strong>
                      </span>
                      <ChoiceSelect
                        label={label}
                        value={services[key] === "deny" ? "deny" : "allow"}
                        disabled={busy}
                        onChange={(val) =>
                          setServices((prev) => ({
                            ...prev,
                            [key]: val === "deny" ? "deny" : "allow",
                          }))
                        }
                        items={[
                          { value: "allow", label: ko.allow },
                          { value: "deny", label: ko.deny },
                        ]}
                      />
                    </div>
                  ))}
                </fieldset>
                <DialogFooter className="justify-end">
                  <Button type="submit" disabled={!valid || busy} loading={busy}>
                    {ko.save}
                  </Button>
                </DialogFooter>
              </form>
            </TabsPanel>

            <TabsPanel value="delete">
              {group.system ? (
                <Alert>
                  <AlertTitle>{ko.systemBuiltinGroup}</AlertTitle>
                  <AlertDescription>
                    {ko.systemGroupProtectedHint}
                  </AlertDescription>
                </Alert>
              ) : (
                <form
                  className="sharing-tabs-panel"
                  onSubmit={async (e) => {
                    e.preventDefault();
                    if (deleteConfirm !== group.name || busy) return;
                    await runAction(
                      {
                        action: "group-delete",
                        name: group.name,
                        confirmation: deleteConfirm,
                      },
                      "",
                      true,
                    );
                  }}
                >
                  <p className="empty-copy">{ko.shareDeleteGroupHint}</p>
                  <Field
                    label={ko.shareTypeName}
                    value={deleteConfirm}
                    onChange={setDeleteConfirm}
                    placeholder={group.name}
                  />
                  <DialogFooter className="justify-end">
                    <Button
                      type="submit"
                      variant="destructive"
                      disabled={deleteConfirm !== group.name || busy}
                      loading={busy}
                    >
                      <Trash2 size={14} aria-hidden="true" />
                      {ko.delete}
                    </Button>
                  </DialogFooter>
                </form>
              )}
            </TabsPanel>
          </Tabs>
          {error && (
            <p className="volume-error" role="alert">
              {error}
            </p>
          )}
          {notice && <p className="empty-copy">{notice}</p>}
        </DialogPanel>
      </DialogPopup>
    </Dialog>
  );
}

function ConfirmDialog({
  name,
  title,
  description,
  action,
  apply,
  disabled,
  trigger = ko.delete,
}: {
  name: string;
  title: string;
  description: string;
  action: Action;
  apply: Apply;
  disabled: boolean;
  trigger?: string;
}) {
  const [confirmation, setConfirm] = useState("");
  return (
    <SharingDialog
      title={title}
      description={description}
      trigger={trigger}
      disabled={disabled}
      valid={confirmation === name}
      onSubmit={async () => {
        await apply({ ...action, confirmation });
        setConfirm("");
      }}
      submitLabel={trigger}
    >
      <Field
        label={ko.shareTypeName}
        value={confirmation}
        onChange={setConfirm}
        placeholder={name}
      />
    </SharingDialog>
  );
}

export function AdminAccountSection({ admin }: { admin: AdminActions }) {
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState("profile");
  const [email, setEmail] = useState(admin.session.email ?? "");
  const [description, setDescription] = useState(
    admin.session.description ?? "",
  );
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [sessions, setSessions] = useState<ActiveSession[]>([]);
  const [sessionsLoading, setSessionsLoading] = useState(false);

  const loadSessions = useCallback(async () => {
    setSessionsLoading(true);
    try {
      setSessions(await fetchAdminSessions());
    } catch {
      setSessions([]);
    } finally {
      setSessionsLoading(false);
    }
  }, []);

  async function saveProfile(event: FormEvent) {
    event.preventDefault();
    if (!validEmail(email) || busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (admin.onProfileUpdate) {
        await admin.onProfileUpdate(email.trim(), description.trim());
      } else {
        await updateAdminProfile(email.trim(), description.trim());
      }
      setNotice(ko.profileSaved);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.invalidProfile);
    } finally {
      setBusy(false);
    }
  }

  async function handleLogoutOthers() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await revokeOtherSessions();
      setNotice(ko.logoutOthersDone);
      await loadSessions();
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.authUnavailable);
    } finally {
      setBusy(false);
    }
  }

  return (
    <InfoCard title={ko.adminAccount}>
      <div className="sharing-toolbar">
        <div className="flex flex-wrap items-center gap-2">
          <span className="storage-device">
            <ShieldCheck size={18} aria-hidden="true" />
            <strong>{admin.session.username ?? "admin"}</strong>
          </span>
          <Badge variant="info">{ko.adminAccountBadge}</Badge>
          <Badge variant="success">{ko.authenticated}</Badge>
          {admin.session.email && (
            <span className="sharing-user-meta">{admin.session.email}</span>
          )}
        </div>
        <div className="sharing-actions">
          <Dialog
            open={open}
            onOpenChange={(next) => {
              if (busy) return;
              if (next) {
                setEmail(admin.session.email ?? "");
                setDescription(admin.session.description ?? "");
                setError("");
                setNotice("");
                setTab("profile");
                void loadSessions();
              }
              setOpen(next);
            }}
          >
            <DialogTrigger render={<Button size="sm" variant="outline" />}>
              <SlidersHorizontal size={14} aria-hidden="true" />
              {ko.adminManage}
            </DialogTrigger>
            <DialogPopup className="max-w-2xl" showCloseButton={false}>
              <DialogHeader className="flex-row items-start justify-between gap-3">
                <div>
                  <DialogTitle>{ko.adminAccount}</DialogTitle>
                  <DialogDescription>{ko.adminAccountScopeNote}</DialogDescription>
                </div>
                <DialogClose
                  render={
                    <Button
                      variant="ghost"
                      size="icon"
                      disabled={busy}
                      aria-label={ko.close}
                    />
                  }
                >
                  <X size={18} />
                </DialogClose>
              </DialogHeader>
              <DialogPanel className="grid gap-4">
                <Tabs
                  value={tab}
                  onValueChange={(next) => {
                    setTab(next);
                    if (next === "sessions") void loadSessions();
                  }}
                >
                  <TabsList variant="underline">
                    <TabsTab value="profile">{ko.adminProfileTab}</TabsTab>
                    <TabsTab value="password">{ko.changePassword}</TabsTab>
                    <TabsTab value="sessions">{ko.adminSessionsTab}</TabsTab>
                  </TabsList>

                  <TabsPanel value="profile">
                    <div className="sharing-tabs-panel">
                      <InfoRows
                        rows={[
                          {
                            label: ko.loginId,
                            value: admin.session.username ?? ko.unavailable,
                          },
                          {
                            label: ko.accountType,
                            value: ko.administrator,
                          },
                          { label: ko.accessScope, value: ko.webManagement },
                          {
                            label: ko.authenticationStatus,
                            value: (
                              <Badge variant="success">
                                {ko.authenticated}
                              </Badge>
                            ),
                          },
                          {
                            label: ko.firstLoginPasswordChange,
                            value: (
                              <Badge variant="success">{ko.completed}</Badge>
                            ),
                          },
                          {
                            label: ko.failedLoginProtection,
                            value: ko.loginProtectionPolicy,
                          },
                          {
                            label: ko.sessionPolicy,
                            value: ko.sessionPolicyValue,
                          },
                        ]}
                      />
                      <form className="sharing-tabs-panel" onSubmit={saveProfile}>
                        <Field
                          label={ko.email}
                          value={email}
                          onChange={setEmail}
                          inputType="email"
                          maxLength={254}
                          placeholder={ko.emailPlaceholder}
                        />
                        <Field
                          label={ko.description}
                          value={description}
                          onChange={setDescription}
                          maxLength={200}
                          placeholder={ko.descriptionPlaceholder}
                        />
                        <DialogFooter className="justify-end">
                          <Button
                            type="submit"
                            disabled={!validEmail(email) || busy}
                            loading={busy}
                          >
                            {ko.save}
                          </Button>
                        </DialogFooter>
                      </form>
                    </div>
                  </TabsPanel>

                  <TabsPanel value="password">
                    <div className="sharing-tabs-panel">
                      <div className="sharing-user-meta flex items-center gap-1.5">
                        <KeyRound size={14} aria-hidden="true" />
                        <span>{ko.passwordRequirements}</span>
                      </div>
                      <PasswordForm
                        onPasswordChange={admin.onPasswordChange}
                      />
                    </div>
                  </TabsPanel>

                  <TabsPanel value="sessions">
                    <div className="sharing-tabs-panel">
                      <div className="sharing-toolbar">
                        <span>
                          {sessions.length}
                          {ko.itemCount}
                        </span>
                        <div className="sharing-actions">
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={handleLogoutOthers}
                          >
                            {ko.logoutOtherDevices}
                          </Button>
                          <LogoutButton size="sm" onLogout={admin.onLogout} />
                        </div>
                      </div>
                      {sessionsLoading ? (
                        <p className="empty-copy">{ko.sessionsLoading}</p>
                      ) : sessions.length === 0 ? (
                        <p className="empty-copy">{ko.noOtherSessions}</p>
                      ) : (
                        <div className="sharing-session-list">
                          {sessions.map((item) => (
                            <div className="sharing-fieldset" key={item.id}>
                              <div className="sharing-permission">
                                <span>
                                  <strong>{item.remoteIp || "unknown"}</strong>
                                  <small>{item.userAgent || "—"}</small>
                                </span>
                                {item.current && (
                                  <Badge variant="success">
                                    {ko.currentSession}
                                  </Badge>
                                )}
                              </div>
                              <small>
                                {ko.sessionStarted}:{" "}
                                {new Date(item.createdAt).toLocaleString(
                                  "ko-KR",
                                )}{" "}
                                · {ko.sessionExpires}:{" "}
                                {new Date(item.expiresAt).toLocaleString(
                                  "ko-KR",
                                )}
                              </small>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  </TabsPanel>
                </Tabs>
                {error && (
                  <p className="volume-error" role="alert">
                    {error}
                  </p>
                )}
                {notice && <p className="empty-copy">{notice}</p>}
              </DialogPanel>
            </DialogPopup>
          </Dialog>
        </div>
      </div>
      <p className="empty-copy">
        {admin.session.description || ko.adminAccountScopeNote}
      </p>
    </InfoCard>
  );
}

export function UsersPage({
  data,
  apply,
  disabled,
  defaultTab = "users",
}: {
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
  defaultTab?: "users" | "groups";
}) {
  return (
    <Tabs defaultValue={defaultTab} className="system-tabs">
      <TabsList variant="underline" aria-label={ko.users}>
        <TabsTab value="users">{ko.userAccounts}</TabsTab>
        <TabsTab value="groups">{ko.groups}</TabsTab>
      </TabsList>
      <TabsPanel value="users">
        <InfoCard title={ko.userAccounts}>
          <div className="sharing-toolbar">
            <span>
              {data.users.length}
              {ko.itemCount}
            </span>
            <AccountDialog
              groups={data.groups}
              apply={apply}
              disabled={disabled}
            />
          </div>
          <GridTable
            columns={[
              ko.name,
              ko.groups,
              ko.quotaAndSpeed,
              ko.status,
              ko.shareManagement,
            ]}
            empty={ko.shareNoUsers}
            rows={data.users.map((user) => ({
              key: user.name,
              cells: [
                <div className="grid gap-0.5">
                  <span className="storage-device">
                    <Users size={18} />
                    <strong>{user.name}</strong>
                  </span>
                  {(user.email || user.description) && (
                    <span className="sharing-user-meta">
                      {[user.email, user.description]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                  )}
                </div>,
                user.groups.join(", ") || "—",
                <span className="sharing-user-meta">
                  {formatQuotaMB(user.quotaMb)} ·{" "}
                  {formatSpeedKBps(user.speedLimitKbps)}
                </span>,
                <div className="flex flex-wrap items-center gap-1.5">
                  <Badge variant={user.enabled ? "success" : "outline"}>
                    {user.enabled ? ko.active : ko.inactive}
                  </Badge>
                  {user.disallowPasswordChange && (
                    <Badge variant="outline">
                      {ko.disallowPasswordChangeShort}
                    </Badge>
                  )}
                </div>,
                <div className="sharing-actions">
                  <UserManageDialog
                    user={user}
                    data={data}
                    apply={apply}
                    disabled={disabled}
                  />
                </div>,
              ],
            }))}
          />
        </InfoCard>
      </TabsPanel>
      <TabsPanel value="groups">
        <InfoCard title={ko.groups}>
          <div className="sharing-toolbar">
            <span>
              {data.groups.length}
              {ko.itemCount}
            </span>
            <GroupDialog
              users={data.users}
              apply={apply}
              disabled={disabled}
            />
          </div>
          <GridTable
            columns={[
              ko.name,
              ko.description,
              ko.shareMembers,
              ko.quotaAndSpeed,
              ko.shareManagement,
            ]}
            empty={ko.shareNoGroups}
            rows={data.groups.map((group) => ({
              key: group.name,
              cells: [
                <div className="flex flex-wrap items-center gap-1.5">
                  <strong>{group.name}</strong>
                  {group.system && (
                    <Badge variant="info">{ko.systemBuiltinGroup}</Badge>
                  )}
                </div>,
                group.description || "—",
                data.users
                  .filter((user) => user.groups.includes(group.name))
                  .map((user) => user.name)
                  .join(", ") || "—",
                <span className="sharing-user-meta">
                  {formatQuotaMB(group.quotaMb)} ·{" "}
                  {formatSpeedKBps(group.speedLimitKbps)}
                </span>,
                <div className="sharing-actions">
                  <GroupManageDialog
                    group={group}
                    data={data}
                    apply={apply}
                    disabled={disabled}
                  />
                </div>,
              ],
            }))}
          />
        </InfoCard>
      </TabsPanel>
    </Tabs>
  );
}
function ShareDialog({
  share,
  data,
  apply,
  disabled,
}: {
  share?: Share;
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
}) {
  const [name, setName] = useState(share?.name ?? "");
  const [volume, setVolume] = useState(share?.volumeId ?? "");
  const [recycle, setRecycle] = useState(share?.recycle ?? true);
  const [grants, setGrants] = useState<Grant[]>(share?.grants ?? []);
  const subjects = [
    ...data.groups.map((group) => ({
      kind: "group" as const,
      name: group.name,
    })),
    ...data.users.map((user) => ({ kind: "user" as const, name: user.name })),
  ];
  function grant(
    subject: { kind: Grant["kind"]; name: string },
    access: string,
  ) {
    setGrants((previous) => {
      const next = previous.filter(
        (g) => g.kind !== subject.kind || g.name !== subject.name,
      );
      return access === "none"
        ? next
        : [...next, { ...subject, access: access as Grant["access"] }];
    });
  }
  return (
    <SharingDialog
      title={share ? ko.shareEdit : ko.shareAdd}
      description={ko.sharePermissionHint}
      trigger={
        share ? (
          ko.edit
        ) : (
          <>
            <Plus size={16} />
            {ko.shareAdd}
          </>
        )
      }
      disabled={disabled || (!share && data.volumes.length === 0)}
      valid={validShare(name) && !!volume && grants.length <= 32}
      onOpen={() => {
        setName(share?.name ?? "");
        setVolume(share?.volumeId ?? "");
        setRecycle(share?.recycle ?? true);
        setGrants(share?.grants ?? []);
      }}
      onSubmit={async () => {
        await apply({
          action: share ? "share-update" : "share-create",
          id: share?.id,
          name,
          volumeId: volume,
          recycle,
          grants,
        });
        if (!share) {
          setName("");
          setVolume("");
          setGrants([]);
        }
      }}
      submitLabel={share ? ko.save : ko.add}
    >
      <Field
        label={ko.name}
        value={name}
        onChange={setName}
        placeholder="Documents"
        hint={ko.shareNameHint}
      />
      <label className="volume-field">
        {ko.volumes}
        <ChoiceSelect
          label={ko.volumes}
          value={volume}
          onChange={setVolume}
          disabled={!!share}
          items={[
            { value: "", label: ko.shareSelectVolume },
            ...data.volumes.map((item) => ({
              value: item.id,
              label: item.name,
            })),
            ...(share && !data.volumes.some((item) => item.id === volume)
              ? [{ value: volume, label: ko.shareNoVolume }]
              : []),
          ]}
        />
      </label>
      {share && (
        <label className="volume-field">
          {ko.path}
          <Input
            readOnly
            value={`/srv/satronix/volumes/${share.volumeId.replaceAll("-", "")}/shares/${share.id.replaceAll("-", "")}`}
          />
        </label>
      )}
      <label className="sharing-check">
        <Switch
          checked={recycle}
          onCheckedChange={setRecycle}
          aria-label={ko.shareRecycle}
        />
        {ko.shareRecycle}
      </label>
      <fieldset className="sharing-fieldset">
        <legend>{ko.permissions}</legend>
        {subjects.length ? (
          subjects.map((subject) => (
            <label
              className="sharing-permission"
              key={`${subject.kind}:${subject.name}`}
            >
              <span>
                <strong>{subject.name}</strong>
                <small>
                  {subject.kind === "group" ? ko.groups : ko.userAccounts}
                </small>
              </span>
              <ChoiceSelect
                label={`${subject.name} ${ko.permissions}`}
                value={
                  grants.find(
                    (g) => g.kind === subject.kind && g.name === subject.name,
                  )?.access ?? "none"
                }
                onChange={(value) => grant(subject, value)}
                items={[
                  {
                    value: "none",
                    label:
                      subject.kind === "user"
                        ? ko.shareNoDirectAccess
                        : ko.shareNoAccess,
                  },
                  { value: "read", label: ko.shareRead },
                  { value: "write", label: ko.shareWrite },
                ]}
              />
            </label>
          ))
        ) : (
          <small>{ko.shareNoSubjects}</small>
        )}
      </fieldset>
    </SharingDialog>
  );
}
function shareStatus(data: Snapshot, share: Share) {
  if (share.deleting) return share.deleteError ? "삭제 실패" : "삭제 중";
  if (share.archived) return ko.shareArchived;
  if (
    !data.active ||
    !data.volumes.some((volume) => volume.id === share.volumeId)
  )
    return ko.inactive;
  for (const user of data.users) {
    if (!user.enabled) continue;
    const granted = share.grants.some((grant) =>
      grant.kind === "user"
        ? grant.name === user.name
        : user.groups.includes(grant.name),
    );
    if (granted) return ko.active;
  }
  return ko.inactive;
}
function SharesPage({
  data,
  apply,
  disabled,
}: {
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
}) {
  return (
    <InfoCard title={ko.shares}>
      <div className="sharing-toolbar">
        <span>
          {data.shares.filter((s) => !s.archived).length}
          {ko.itemCount}
        </span>
        <ShareDialog data={data} apply={apply} disabled={disabled} />
      </div>
      {!data.volumes.length && <p className="empty-copy">{ko.shareNoVolume}</p>}
      <GridTable
        columns={[
          ko.name,
          ko.volumes,
          ko.permissions,
          ko.shareRecycle,
          ko.status,
          ko.shareManagement,
        ]}
        empty={ko.shareNoShares}
        rows={data.shares.map((share) => ({
          key: share.id,
          cells: [
            <span className="storage-device">
              <Folder size={18} />
              <strong>{share.name}</strong>
            </span>,
            data.volumes.find((v) => v.id === share.volumeId)?.name ??
              ko.unavailable,
            <div className="sharing-grant-summary">
              {share.grants.length
                ? share.grants.map((g) => (
                    <span key={`${g.kind}:${g.name}`}>
                      {g.name} ·{" "}
                      {g.access === "write" ? ko.shareWrite : ko.shareRead}
                    </span>
                  ))
                : ko.shareNoAccess}
            </div>,
            share.recycle ? ko.active : ko.inactive,
            <Badge variant="outline">{shareStatus(data, share)}</Badge>,
            <div className="sharing-actions">
              {share.deleting ? (
                share.deleteError ? (
                  <ConfirmDialog
                    name={share.name}
                    title="공유 폴더 삭제 재시도"
                    description="남은 데이터를 영구적으로 삭제합니다."
                    action={{ action: "share-delete", id: share.id }}
                    apply={apply}
                    disabled={disabled}
                    trigger="재시도"
                  />
                ) : (
                  <span role="status">삭제 중</span>
                )
              ) : share.archived ? (
                <SharingDialog
                  title={ko.shareRestore}
                  description={ko.shareRestoreHint}
                  trigger={ko.shareRestore}
                  disabled={disabled}
                  onSubmit={() =>
                    apply({ action: "share-restore", id: share.id })
                  }
                >
                  <strong>{share.name}</strong>
                </SharingDialog>
              ) : (
                <>
                  <ShareDialog
                    share={share}
                    data={data}
                    apply={apply}
                    disabled={disabled}
                  />
                  <ConfirmDialog
                    name={share.name}
                    title={ko.shareArchive}
                    description={ko.shareArchiveHint}
                    action={{ action: "share-archive", id: share.id }}
                    apply={apply}
                    disabled={disabled}
                    trigger={ko.shareArchive}
                  />
                </>
              )}
              {!share.deleting && (
                <ConfirmDialog
                  name={share.name}
                  title="공유 폴더 영구 삭제"
                  description="공유 폴더와 모든 파일 및 휴지통을 영구 삭제합니다. 복구할 수 없습니다."
                  action={{ action: "share-delete", id: share.id }}
                  apply={apply}
                  disabled={disabled}
                  trigger={ko.delete}
                />
              )}
            </div>,
          ],
        }))}
      />
    </InfoCard>
  );
}
type SftpStatus = {
  enabled: boolean;
  active: boolean;
  port: number;
  fingerprint?: string;
};

const FILE_EXTENSIONS_KEY = "satronix.fileExtensions";

function loadInstalledExtensions(): string[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(FILE_EXTENSIONS_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((item): item is string => typeof item === "string") : [];
  } catch {
    return [];
  }
}

function saveInstalledExtensions(items: string[]) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(FILE_EXTENSIONS_KEY, JSON.stringify(items));
  } catch {
    // Ignore storage errors in restricted contexts.
  }
}

function useSftpSettings() {
  const [data, setData] = useState<SftpStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/sftp", {
        cache: "no-store",
        signal: AbortSignal.timeout(5000),
      });
      if (!response.ok) throw new Error();
      setData(await response.json());
      setError("");
    } catch {
      setError("SFTP 서비스 정보를 조회할 수 없습니다.");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  async function change(enabled?: boolean, port?: number): Promise<boolean> {
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/sftp/settings", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ enabled, port }),
        signal: AbortSignal.timeout(12000),
      });
      if (!response.ok) {
        const body = (await response.json().catch(() => ({}))) as { code?: string };
        if (body.code === "sftp_invalid_port") {
          setError(ko.sftpPortInvalid);
        } else if (body.code === "sftp_port_unavailable") {
          setError(ko.sftpPortBusy);
        } else {
          setError("SFTP 설정을 적용할 수 없습니다.");
        }
        return false;
      }
      setData(await response.json());
      return true;
    } catch {
      setError("SFTP 설정을 적용할 수 없습니다.");
      return false;
    } finally {
      setBusy(false);
    }
  }
  return { data, busy, error, load, change };
}

function ServicePermissionsTab({
  serviceKey,
  data,
  apply,
  disabled,
}: {
  serviceKey: ServiceKey;
  data: Snapshot | null;
  apply: Apply;
  disabled: boolean;
}) {
  const [busyKey, setBusyKey] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function updateGroupAccess(group: Group, nextValue: ServiceAccess) {
    setBusyKey(`group:${group.name}`);
    setError("");
    setNotice("");
    try {
      const members = (data?.users ?? [])
        .filter((u) => u.groups.includes(group.name))
        .map((u) => u.name);
      await apply({
        action: "group-update",
        name: group.name,
        description: group.description ?? "",
        members,
        quotaMb: group.quotaMb ?? 0,
        speedLimitKbps: group.speedLimitKbps ?? 0,
        services: { ...(group.services ?? {}), [serviceKey]: nextValue },
      });
      setNotice(ko.profileSaved);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setBusyKey("");
    }
  }

  async function updateUserAccess(user: User, nextValue: ServiceAccess) {
    setBusyKey(`user:${user.name}`);
    setError("");
    setNotice("");
    try {
      await apply({
        action: "user-update",
        name: user.name,
        email: user.email ?? "",
        description: user.description ?? "",
        groups: user.groups,
        enabled: user.enabled,
        disallowPasswordChange: Boolean(user.disallowPasswordChange),
        quotaMb: user.quotaMb ?? 0,
        speedLimitKbps: user.speedLimitKbps ?? 0,
        services: { ...(user.services ?? {}), [serviceKey]: nextValue },
      });
      setNotice(ko.profileSaved);
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setBusyKey("");
    }
  }

  if (!data) {
    return <p className="empty-copy">{ko.shareUnavailable}</p>;
  }

  const groups = data.groups ?? [];
  const users = data.users ?? [];

  return (
    <div className="sharing-tabs-panel">
      <fieldset className="sharing-fieldset">
        <legend>{ko.groups}</legend>
        {groups.length === 0 ? (
          <small>{ko.shareNoGroups}</small>
        ) : (
          groups.map((group) => (
            <div className="sharing-permission" key={group.name}>
              <span>
                <strong>{group.name}</strong>
                {group.description && <small>{group.description}</small>}
              </span>
              <ChoiceSelect
                label={group.name}
                value={group.services?.[serviceKey] === "deny" ? "deny" : "allow"}
                disabled={disabled || busyKey !== ""}
                onChange={(val) =>
                  void updateGroupAccess(group, val === "deny" ? "deny" : "allow")
                }
                items={[
                  { value: "allow", label: ko.allow },
                  { value: "deny", label: ko.deny },
                ]}
              />
            </div>
          ))
        )}
      </fieldset>
      <fieldset className="sharing-fieldset">
        <legend>{ko.userAccounts}</legend>
        {users.length === 0 ? (
          <small>{ko.shareNoUsers}</small>
        ) : (
          users.map((user) => {
            const effective = effectiveServiceAccess(user, groups, serviceKey);
            return (
              <div className="sharing-permission" key={user.name}>
                <span>
                  <strong>{user.name}</strong>
                  <small>
                    {ko.effectivePermission}: {effective === "deny" ? ko.deny : ko.allow}
                  </small>
                </span>
                <ChoiceSelect
                  label={user.name}
                  value={user.services?.[serviceKey] ?? ""}
                  disabled={disabled || busyKey !== ""}
                  onChange={(val) => void updateUserAccess(user, val as ServiceAccess)}
                  items={[
                    { value: "", label: ko.inheritGroup },
                    { value: "allow", label: ko.allow },
                    { value: "deny", label: ko.deny },
                  ]}
                />
              </div>
            );
          })
        )}
      </fieldset>
      {error && (
        <p className="volume-error" role="alert">
          {error}
        </p>
      )}
      {notice && <p className="empty-copy">{notice}</p>}
      <div className="flex justify-end">
        <a className="tls-link-btn" href="#/files/users">
          {ko.fileServiceManageUsersLink}
        </a>
      </div>
    </div>
  );
}

function FileExtensionsDialog({
  sftpAdded,
  sftpBusy,
  sftpData,
  onInstallSftp,
  onRemoveSftp,
}: {
  sftpAdded: boolean;
  sftpBusy: boolean;
  sftpData: SftpStatus | null;
  onInstallSftp: () => Promise<void>;
  onRemoveSftp: () => Promise<void>;
}) {
  return (
    <Dialog>
      <DialogTrigger render={<Button variant="outline" />}>
        <Blocks size={15} aria-hidden="true" />
        {ko.fileServicesExtensions}
      </DialogTrigger>
      <DialogPopup className="max-w-xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>{ko.fileServicesExtensions}</DialogTitle>
            <DialogDescription>{ko.fileServicesExtensionsDesc}</DialogDescription>
          </div>
          <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
            <X size={18} />
          </DialogClose>
        </DialogHeader>
        <DialogPanel>
          <ul className="file-extension-list">
            <li className="file-extension-item">
              <span className="file-service-icon">
                <Lock size={19} strokeWidth={1.7} aria-hidden="true" />
              </span>
              <div className="file-extension-copy">
                <div className="file-extension-title">
                  <strong>SFTP</strong>
                  <Badge variant="outline">TCP {sftpData?.port ?? 2222}</Badge>
                  {sftpAdded && <Badge variant="success">{ko.installed}</Badge>}
                </div>
                <p>{ko.fileServicesSftpDesc}</p>
              </div>
              {sftpAdded ? (
                <Button
                  size="sm"
                  variant="outline"
                  loading={sftpBusy}
                  disabled={sftpBusy}
                  onClick={() => void onRemoveSftp()}
                >
                  {ko.fileServicesRemoveModule}
                </Button>
              ) : (
                <Button
                  size="sm"
                  loading={sftpBusy}
                  disabled={sftpBusy}
                  onClick={() => void onInstallSftp()}
                >
                  {ko.fileServicesInstallModule}
                </Button>
              )}
            </li>
            <li className="file-extension-item">
              <span className="file-service-icon">
                <Globe size={19} strokeWidth={1.7} aria-hidden="true" />
              </span>
              <div className="file-extension-copy">
                <div className="file-extension-title">
                  <strong>{ko.fileServicesWebDavTitle}</strong>
                  <Badge variant="outline">TCP 443 / 8080</Badge>
                  <Badge variant="outline">{ko.fileServicesModulePreparing}</Badge>
                </div>
                <p>{ko.fileServicesWebDavDesc}</p>
              </div>
              <Button size="sm" variant="outline" disabled>
                {ko.fileServicesInstallModule}
              </Button>
            </li>
          </ul>
        </DialogPanel>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>{ko.close}</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

function SftpManageDialog({
  sftp,
  sftpUri,
  data,
  apply,
  disabled,
}: {
  sftp: ReturnType<typeof useSftpSettings>;
  sftpUri: string;
  data: Snapshot | null;
  apply: Apply;
  disabled: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [portInput, setPortInput] = useState(String(sftp.data?.port ?? 2222));
  const [saved, setSaved] = useState(false);
  const parsedPort = Number(portInput.trim());
  const portValid =
    Number.isInteger(parsedPort) &&
    parsedPort >= 1 &&
    parsedPort <= 65535 &&
    ![22, 80, 443, 445, 5353, 8080].includes(parsedPort);

  async function savePort(event: FormEvent) {
    event.preventDefault();
    if (!portValid || sftp.busy || !sftp.data) return;
    setSaved(false);
    const ok = await sftp.change(sftp.data.enabled, parsedPort);
    if (ok) setSaved(true);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setPortInput(String(sftp.data?.port ?? 2222));
          setSaved(false);
        }
        setOpen(next);
      }}
    >
      <DialogTrigger
        render={<Button size="sm" variant="outline" disabled={!sftp.data} />}
      >
        <SlidersHorizontal size={14} aria-hidden="true" />
        {ko.shareManagement}
      </DialogTrigger>
      <DialogPopup className="max-w-2xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>SFTP</DialogTitle>
            <DialogDescription>{ko.fileServicesSftpDesc}</DialogDescription>
          </div>
          <DialogClose
            render={
              <Button variant="ghost" size="icon" aria-label={ko.close} />
            }
          >
            <X size={18} />
          </DialogClose>
        </DialogHeader>
        <DialogPanel className="grid gap-4">
          <Tabs defaultValue="settings">
            <TabsList variant="underline">
              <TabsTab value="settings">{ko.fileServiceTabSettings}</TabsTab>
              <TabsTab value="permissions">{ko.fileServiceTabPermissions}</TabsTab>
            </TabsList>
            <TabsPanel value="settings">
              <div className="sharing-tabs-panel">
                <form className="sharing-tabs-panel" onSubmit={savePort}>
                  <Field
                    label={ko.sftpPortLabel}
                    value={portInput}
                    onChange={setPortInput}
                    inputType="number"
                    maxLength={5}
                    hint={ko.sftpPortHint}
                  />
                  {!portValid && portInput.trim() !== "" && (
                    <p className="volume-error" role="alert">
                      {ko.sftpPortInvalid}
                    </p>
                  )}
                  {sftp.error && (
                    <p className="volume-error" role="alert">
                      {sftp.error}
                    </p>
                  )}
                  {saved && <p className="empty-copy">{ko.sftpPortSaved}</p>}
                  <DialogFooter className="justify-end">
                    <Button
                      type="submit"
                      disabled={!portValid || sftp.busy || !sftp.data}
                      loading={sftp.busy}
                    >
                      {ko.save}
                    </Button>
                  </DialogFooter>
                </form>
                {sftp.data && (
                  <InfoRows
                    rows={[
                      { label: ko.sharePort, value: `TCP ${sftp.data.port}` },
                      {
                        label: "접속 주소",
                        value: (
                          <span className="inline-copy-value">
                            <code>{sftpUri}</code>
                            <CopyButton value={sftpUri} />
                          </span>
                        ),
                      },
                      {
                        label: "호스트 키 지문",
                        value: sftp.data.fingerprint ? (
                          <span className="inline-copy-value">
                            <code>{sftp.data.fingerprint}</code>
                            <CopyButton value={sftp.data.fingerprint} />
                          </span>
                        ) : (
                          "—"
                        ),
                      },
                    ]}
                  />
                )}
              </div>
            </TabsPanel>
            <TabsPanel value="permissions">
              <ServicePermissionsTab
                serviceKey="sftp"
                data={data}
                apply={apply}
                disabled={disabled}
              />
            </TabsPanel>
          </Tabs>
        </DialogPanel>
      </DialogPopup>
    </Dialog>
  );
}

function FileServicesSection({
  data,
  apply,
  disabled,
  loading,
  onRefresh,
}: {
  data: Snapshot | null;
  apply: Apply;
  disabled: boolean;
  loading: boolean;
  onRefresh: () => Promise<void>;
}) {
  const fileSettings = useFileSettings();
  const sftp = useSftpSettings();
  const [extensions, setExtensions] = useState<string[]>(loadInstalledExtensions);
  const [smbBusy, setSmbBusy] = useState(false);
  const [smbError, setSmbError] = useState("");

  const sftpAdded = extensions.includes("sftp") || Boolean(sftp.data?.enabled);

  async function installSftp() {
    const ok = await sftp.change(true);
    if (!ok) return;
    setExtensions((prev) => {
      const next = prev.includes("sftp") ? prev : [...prev, "sftp"];
      saveInstalledExtensions(next);
      return next;
    });
  }

  async function removeSftp() {
    if (sftp.data?.enabled) {
      const ok = await sftp.change(false);
      if (!ok) return;
    }
    setExtensions((prev) => {
      const next = prev.filter((item) => item !== "sftp");
      saveInstalledExtensions(next);
      return next;
    });
  }

  async function setSmbService(enabled: boolean) {
    setSmbBusy(true);
    setSmbError("");
    try {
      await apply({ action: "service", enabled });
    } catch (err) {
      setSmbError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setSmbBusy(false);
    }
  }

  async function refreshAll() {
    await Promise.all([onRefresh(), fileSettings.refresh(), sftp.load()]);
  }

  const host = typeof window === "undefined" ? "satronix.local" : window.location.hostname;
  const macAddress = `smb://${host}/${ko.shareNamePlaceholder}`;
  const winAddress = `\\\\${host}\\${ko.shareNamePlaceholder}`;
  const sftpUri = sftp.data ? `sftp://${host}:${sftp.data.port}` : "";
  const publishedShares = data ? data.shares.filter((s) => !s.archived).length : 0;

  return (
    <>
      <div className="storage-toolbar file-services-toolbar">
        <FileExtensionsDialog
          sftpAdded={sftpAdded}
          sftpBusy={sftp.busy}
          sftpData={sftp.data}
          onInstallSftp={installSftp}
          onRemoveSftp={removeSftp}
        />
        <Button variant="outline" loading={loading} onClick={() => void refreshAll()}>
          <RefreshCw size={15} />
          {ko.refreshStorage}
        </Button>
      </div>

      {(fileSettings.error || smbError || sftp.error) && (
        <Alert variant="error">
          <AlertTitle>{fileSettings.error || smbError || sftp.error}</AlertTitle>
        </Alert>
      )}

      <Card className="info-card file-service-card">
        <ul className="file-service-list">
          <li className="file-service-row">
            <div className="file-service-identity">
              <span className="file-service-icon">
                <FolderOpen size={20} strokeWidth={1.7} aria-hidden="true" />
              </span>
              <div className="file-service-copy">
                <strong>{ko.fileManagerService}</strong>
                <p>{ko.fileManagerServiceHint}</p>
              </div>
            </div>
            <div className="file-service-meta">
              <Badge variant={fileSettings.data?.enabled ? "success" : "outline"}>
                {fileSettings.data ? (fileSettings.data.enabled ? ko.active : ko.inactive) : ko.pendingData}
              </Badge>
              <span>HTTP / HTTPS · 웹 브라우저</span>
            </div>
            <div className="file-service-controls">
              <Dialog>
                <DialogTrigger render={<Button size="sm" variant="outline" />}>
                  <SlidersHorizontal size={14} aria-hidden="true" />
                  {ko.shareManagement}
                </DialogTrigger>
                <DialogPopup className="max-w-2xl" showCloseButton={false}>
                  <DialogHeader className="flex-row items-start justify-between gap-3">
                    <div>
                      <DialogTitle>{ko.fileManagerService}</DialogTitle>
                      <DialogDescription>{ko.fileManagerServiceHint}</DialogDescription>
                    </div>
                    <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
                      <X size={18} />
                    </DialogClose>
                  </DialogHeader>
                  <DialogPanel className="grid gap-4">
                    <Tabs defaultValue="settings">
                      <TabsList variant="underline">
                        <TabsTab value="settings">{ko.fileServiceTabSettings}</TabsTab>
                        <TabsTab value="permissions">{ko.fileServiceTabPermissions}</TabsTab>
                      </TabsList>
                      <TabsPanel value="settings">
                        <div className="sharing-tabs-panel">
                          <InfoRows
                            rows={[
                              { label: ko.status, value: <Badge variant={fileSettings.data?.enabled ? "success" : "outline"}>{fileSettings.data ? (fileSettings.data.enabled ? ko.active : ko.inactive) : ko.pendingData}</Badge> },
                              { label: ko.sharePort, value: "HTTP / HTTPS · 웹 브라우저" },
                              { label: ko.configure, value: ko.fileServiceWebPortHint },
                            ]}
                          />
                          <div className="button-row justify-end">
                            <a className="tls-link-btn" href="#/connectivity/security">{ko.security}</a>
                            {fileSettings.data?.enabled && (
                              <a className="tls-link-btn" href="#/files/manager">{ko.fileServiceOpenManager}</a>
                            )}
                          </div>
                        </div>
                      </TabsPanel>
                      <TabsPanel value="permissions">
                        <ServicePermissionsTab
                          serviceKey="webFiles"
                          data={data}
                          apply={apply}
                          disabled={disabled}
                        />
                      </TabsPanel>
                    </Tabs>
                  </DialogPanel>
                </DialogPopup>
              </Dialog>
              <Switch
                aria-label={ko.fileManagerService}
                checked={fileSettings.data?.enabled ?? false}
                disabled={!fileSettings.data || fileSettings.busy}
                onCheckedChange={(enabled) => void fileSettings.change(enabled)}
              />
            </div>
          </li>

          <li className="file-service-row">
            <div className="file-service-identity">
              <span className="file-service-icon">
                <Server size={20} strokeWidth={1.7} aria-hidden="true" />
              </span>
              <div className="file-service-copy">
                <strong>{ko.smb} · SMB 3</strong>
                <p>{ko.shareServiceHint}</p>
              </div>
            </div>
            <div className="file-service-meta">
              <Badge variant={data?.active ? "success" : "outline"}>
                {data ? (data.active ? ko.active : ko.inactive) : ko.pendingData}
              </Badge>
              <span>TCP 445 · {ko.shareRequired} · {publishedShares}{ko.itemCount}</span>
            </div>
            <div className="file-service-controls">
              <Dialog>
                <DialogTrigger render={<Button size="sm" variant="outline" disabled={!data} />}>
                  <SlidersHorizontal size={14} aria-hidden="true" />
                  {ko.shareManagement}
                </DialogTrigger>
                <DialogPopup className="max-w-2xl" showCloseButton={false}>
                  <DialogHeader className="flex-row items-start justify-between gap-3">
                    <div>
                      <DialogTitle>{ko.smb} · SMB 3</DialogTitle>
                      <DialogDescription>{ko.shareConnectHint}</DialogDescription>
                    </div>
                    <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
                      <X size={18} />
                    </DialogClose>
                  </DialogHeader>
                  <DialogPanel className="grid gap-4">
                    <Tabs defaultValue="settings">
                      <TabsList variant="underline">
                        <TabsTab value="settings">{ko.fileServiceTabSettings}</TabsTab>
                        <TabsTab value="permissions">{ko.fileServiceTabPermissions}</TabsTab>
                      </TabsList>
                      <TabsPanel value="settings">
                        <div className="sharing-tabs-panel">
                          <InfoRows
                            rows={[
                              { label: ko.sharePort, value: `TCP 445 (${ko.fileServiceFixedPortHint})` },
                              { label: ko.sharePublished, value: `${publishedShares}${ko.itemCount}` },
                              {
                                label: "macOS",
                                value: (
                                  <span className="inline-copy-value">
                                    <code>{macAddress}</code>
                                    <CopyButton value={macAddress} />
                                  </span>
                                ),
                              },
                              {
                                label: "Windows",
                                value: (
                                  <span className="inline-copy-value">
                                    <code>{winAddress}</code>
                                    <CopyButton value={winAddress} />
                                  </span>
                                ),
                              },
                            ]}
                          />
                          <div className="button-row justify-end">
                            {data?.enabled && !data?.active && (
                              <Button
                                size="sm"
                                variant="outline"
                                onClick={() => void setSmbService(true)}
                                loading={smbBusy}
                                disabled={disabled || smbBusy}
                              >
                                {ko.shareRestartService}
                              </Button>
                            )}
                            <a className="tls-link-btn" href="#/files/shares">{ko.shares}</a>
                          </div>
                        </div>
                      </TabsPanel>
                      <TabsPanel value="permissions">
                        <ServicePermissionsTab
                          serviceKey="smb"
                          data={data}
                          apply={apply}
                          disabled={disabled}
                        />
                      </TabsPanel>
                    </Tabs>
                  </DialogPanel>
                </DialogPopup>
              </Dialog>
              <Switch
                aria-label={`${ko.smb} · SMB 3 활성화`}
                checked={data?.active ?? false}
                disabled={!data || disabled || smbBusy}
                onCheckedChange={(checked) => void setSmbService(checked)}
              />
            </div>
          </li>

          <li className="file-service-row">
            <div className="file-service-identity">
              <span className="file-service-icon">
                <Server size={20} strokeWidth={1.7} aria-hidden="true" />
              </span>
              <div className="file-service-copy">
                <strong>FTP (기본)</strong>
                <p>{ko.fileServicesFtpDefaultDesc}</p>
              </div>
            </div>
            <div className="file-service-meta">
              <Badge variant="outline">{ko.fileServicesFtpPendingBadge}</Badge>
              <span>TCP 21 · FTP</span>
            </div>
            <div className="file-service-controls">
              <Dialog>
                <DialogTrigger render={<Button size="sm" variant="outline" />}>
                  <SlidersHorizontal size={14} aria-hidden="true" />
                  {ko.shareManagement}
                </DialogTrigger>
                <DialogPopup className="max-w-2xl" showCloseButton={false}>
                  <DialogHeader className="flex-row items-start justify-between gap-3">
                    <div>
                      <DialogTitle>FTP (기본)</DialogTitle>
                      <DialogDescription>{ko.fileServicesFtpDefaultDesc}</DialogDescription>
                    </div>
                    <DialogClose render={<Button variant="ghost" size="icon" aria-label={ko.close} />}>
                      <X size={18} />
                    </DialogClose>
                  </DialogHeader>
                  <DialogPanel className="grid gap-4">
                    <Tabs defaultValue="settings">
                      <TabsList variant="underline">
                        <TabsTab value="settings">{ko.fileServiceTabSettings}</TabsTab>
                        <TabsTab value="permissions">{ko.fileServiceTabPermissions}</TabsTab>
                      </TabsList>
                      <TabsPanel value="settings">
                        <div className="sharing-tabs-panel">
                          <InfoRows
                            rows={[
                              { label: ko.sharePort, value: "TCP 21" },
                              { label: ko.status, value: <Badge variant="outline">{ko.fileServicesFtpPendingBadge}</Badge> },
                            ]}
                          />
                        </div>
                      </TabsPanel>
                      <TabsPanel value="permissions">
                        <ServicePermissionsTab
                          serviceKey="ftp"
                          data={data}
                          apply={apply}
                          disabled={disabled}
                        />
                      </TabsPanel>
                    </Tabs>
                  </DialogPanel>
                </DialogPopup>
              </Dialog>
              <Switch
                aria-label="FTP (기본) 활성화"
                checked={false}
                disabled
              />
            </div>
          </li>

          {sftpAdded && (
            <li className="file-service-row">
              <div className="file-service-identity">
                <span className="file-service-icon">
                  <Lock size={20} strokeWidth={1.7} aria-hidden="true" />
                </span>
                <div className="file-service-copy">
                  <strong>SFTP</strong>
                  <p>{ko.fileServicesSftpDesc}</p>
                </div>
              </div>
              <div className="file-service-meta">
                <Badge variant={sftp.data?.active ? "success" : "outline"}>
                  {sftp.data ? (sftp.data.active ? ko.active : ko.inactive) : ko.pendingData}
                </Badge>
                <span>TCP {sftp.data?.port ?? 2222} · SFTP</span>
              </div>
              <div className="file-service-controls">
                <SftpManageDialog
                  sftp={sftp}
                  sftpUri={sftpUri}
                  data={data}
                  apply={apply}
                  disabled={disabled}
                />
                <Switch
                  aria-label="SFTP 활성화"
                  checked={sftp.data?.enabled ?? false}
                  disabled={!sftp.data || sftp.busy}
                  onCheckedChange={(enabled) => void sftp.change(enabled)}
                />
              </div>
            </li>
          )}
        </ul>
      </Card>
    </>
  );
}

export function SharingPage({
  page,
  admin,
}: {
  page: "users" | "shares" | "file-services";
  admin?: AdminActions;
}) {
  const { data, loading, error, refresh, apply } = useSharing(
    page === "shares",
  );
  const disabled = loading || !!error || !!data?.configurationChanged;

  if (page === "file-services") {
    return (
      <>
        {error && (
          <Alert variant="error">
            <AlertTitle>{error}</AlertTitle>
          </Alert>
        )}
        {data?.configurationChanged && (
          <Alert variant="warning">
            <AlertTitle>{ko.shareConfigChanged}</AlertTitle>
            <AlertDescription>{data.configurationIssue}</AlertDescription>
          </Alert>
        )}
        <FileServicesSection
          data={data}
          apply={apply}
          disabled={disabled}
          loading={loading}
          onRefresh={refresh}
        />
      </>
    );
  }

  return (
    <>
      <div className="storage-toolbar">
        <Button variant="outline" loading={loading} onClick={refresh}>
          <RefreshCw size={15} />
          {ko.refreshStorage}
        </Button>
      </div>
      {page === "users" && admin && <AdminAccountSection admin={admin} />}
      {error && (
        <Alert variant="error">
          <AlertTitle>{error}</AlertTitle>
        </Alert>
      )}
      {data?.configurationChanged && (
        <Alert variant="warning">
          <AlertTitle>{ko.shareConfigChanged}</AlertTitle>
          <AlertDescription>{data.configurationIssue}</AlertDescription>
        </Alert>
      )}
      {!data ? (
        loading ? (
          <PageSkeleton cards={2} kpis={3} />
        ) : (
          <InfoCard title={page === "users" ? ko.userAccounts : ko.shares}>
            <p className="empty-copy">{ko.shareUnavailable}</p>
          </InfoCard>
        )
      ) : page === "users" ? (
        <UsersPage data={data} apply={apply} disabled={disabled} />
      ) : (
        <SharesPage data={data} apply={apply} disabled={disabled} />
      )}
    </>
  );
}
