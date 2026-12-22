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
  DialogFooter,
  DialogTitle,
  DialogDescription,
} from "./components/ui/dialog";
import { Folder, Plus, RefreshCw, Server, Users, X } from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { InfoCard, InfoRows } from "./system-information";
import { ko } from "./messages";
import { FileManagerSettings } from "./file-manager";

type User = { name: string; groups: string[]; enabled: boolean };
type Group = { name: string };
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
  groups?: string[];
  enabled?: boolean;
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
  hint,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  secret?: boolean;
  hint?: string;
}) {
  return (
    <label className="volume-field">
      {label}
      <Input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        type={secret ? "password" : "text"}
        autoComplete={secret ? "new-password" : "off"}
        maxLength={secret ? 128 : 48}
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
function AccountDialog({
  user,
  groups,
  apply,
  disabled,
}: {
  user?: User;
  groups: Group[];
  apply: Apply;
  disabled: boolean;
}) {
  const [name, setName] = useState(user?.name ?? "");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [enabled, setEnabled] = useState(user?.enabled ?? true);
  const [selected, setSelected] = useState<string[]>(user?.groups ?? []);
  return (
    <SharingDialog
      title={user ? ko.shareEditUser : ko.shareAddUser}
      description={ko.shareUserHint}
      trigger={
        user ? (
          ko.edit
        ) : (
          <>
            <Plus size={16} />
            {ko.shareAddUser}
          </>
        )
      }
      disabled={disabled}
      valid={
        user
          ? true
          : validAccount(name) &&
            validPassword(password) &&
            password === confirm
      }
      submitLabel={user ? ko.save : ko.add}
      onOpen={() => {
        setName(user?.name ?? "");
        setEnabled(user?.enabled ?? true);
        setSelected(user?.groups ?? []);
      }}
      onClose={() => {
        setPassword("");
        setConfirm("");
      }}
      onSubmit={async () => {
        await apply({
          action: user ? "user-update" : "user-create",
          name,
          groups: selected,
          enabled,
          password: user ? undefined : password,
        });
        setPassword("");
        setConfirm("");
        if (!user) {
          setName("");
          setSelected([]);
        }
      }}
    >
      {user ? (
        <div className="sharing-account-name">
          <Users size={18} />
          <strong>{user.name}</strong>
        </div>
      ) : (
        <>
          <Field
            label={ko.name}
            value={name}
            onChange={setName}
            hint={ko.shareAccountNameHint}
            placeholder="files-user"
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
        </>
      )}
      {user && (
        <label className="sharing-check">
          <Switch
            checked={enabled}
            onCheckedChange={setEnabled}
            aria-label={ko.shareAccountEnabled}
          />
          {ko.shareAccountEnabled}
        </label>
      )}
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
                      : selected.filter((name) => name !== group.name),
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
function PasswordDialog({
  user,
  apply,
  disabled,
}: {
  user: User;
  apply: Apply;
  disabled: boolean;
}) {
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  return (
    <SharingDialog
      title={ko.changePassword}
      description={user.name}
      trigger={ko.changePassword}
      disabled={disabled}
      valid={validPassword(password) && password === confirm}
      onClose={() => {
        setPassword("");
        setConfirm("");
      }}
      onSubmit={async () => {
        await apply({ action: "user-password", name: user.name, password });
        setPassword("");
        setConfirm("");
      }}
    >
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
    </SharingDialog>
  );
}
function GroupDialog({ apply, disabled }: { apply: Apply; disabled: boolean }) {
  const [name, setName] = useState("");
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
      valid={validAccount(name)}
      onSubmit={async () => {
        await apply({ action: "group-create", name });
        setName("");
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
    </SharingDialog>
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

function UsersPage({
  data,
  apply,
  disabled,
}: {
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
}) {
  return (
    <Tabs defaultValue="users" className="system-tabs">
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
            columns={[ko.name, ko.groups, ko.status, ko.shareManagement]}
            empty={ko.shareNoUsers}
            rows={data.users.map((user) => ({
              key: user.name,
              cells: [
                <span className="storage-device">
                  <Users size={18} />
                  <strong>{user.name}</strong>
                </span>,
                user.groups.join(", ") || "—",
                <Badge variant={user.enabled ? "success" : "outline"}>
                  {user.enabled ? ko.active : ko.inactive}
                </Badge>,
                <div className="sharing-actions">
                  <AccountDialog
                    user={user}
                    groups={data.groups}
                    apply={apply}
                    disabled={disabled}
                  />
                  <PasswordDialog
                    user={user}
                    apply={apply}
                    disabled={disabled}
                  />
                  <ConfirmDialog
                    name={user.name}
                    title={ko.shareDeleteUser}
                    description={ko.shareDeleteUserHint}
                    action={{ action: "user-delete", name: user.name }}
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
            <GroupDialog apply={apply} disabled={disabled} />
          </div>
          <GridTable
            columns={[ko.name, ko.shareMembers, ko.shareManagement]}
            empty={ko.shareNoGroups}
            rows={data.groups.map((group) => ({
              key: group.name,
              cells: [
                <strong>{group.name}</strong>,
                data.users
                  .filter((user) => user.groups.includes(group.name))
                  .map((user) => user.name)
                  .join(", ") || "—",
                <ConfirmDialog
                  name={group.name}
                  title={ko.shareDeleteGroup}
                  description={ko.shareDeleteGroupHint}
                  action={{ action: "group-delete", name: group.name }}
                  apply={apply}
                  disabled={disabled}
                />,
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
function ServicesPage({
  data,
  apply,
  disabled,
}: {
  data: Snapshot;
  apply: Apply;
  disabled: boolean;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function setService(enabled: boolean) {
    setBusy(true);
    setError("");
    try {
      await apply({ action: "service", enabled });
    } catch (err) {
      setError(err instanceof Error ? err.message : ko.shareOperationFailed);
    } finally {
      setBusy(false);
    }
  }
  const host =
    typeof window === "undefined" ? "satronix.local" : window.location.hostname;
  return (
    <>
      <InfoCard title={ko.smb}>
        <div className="sharing-service-heading">
          <div className="volume-job-icon">
            <Server size={20} />
          </div>
          <div>
            <strong>SMB 3</strong>
            <small>{ko.shareServiceHint}</small>
          </div>
          <Badge variant={data.active ? "success" : "outline"}>
            {data.active ? ko.active : ko.inactive}
          </Badge>
        </div>
        <InfoRows
          rows={[
            { label: ko.status, value: data.enabled ? ko.active : ko.inactive },
            { label: ko.sharePort, value: "TCP 445" },
            { label: ko.shareEncryption, value: ko.shareRequired },
            {
              label: ko.sharePublished,
              value: `${data.shares.filter((s) => !s.archived).length}${ko.itemCount}`,
            },
          ]}
        />
        <div className="action-row">
          <Button
            onClick={() => setService(!data.active)}
            loading={busy}
            disabled={disabled || busy}
          >
            {data.active
              ? ko.shareStopService
              : data.enabled
                ? ko.shareRestartService
                : ko.shareStartService}
          </Button>
          {data.enabled && !data.active && (
            <Button
              variant="outline"
              onClick={() => setService(false)}
              disabled={disabled || busy}
            >
              {ko.shareStopService}
            </Button>
          )}
          {error && (
            <p className="volume-error" role="alert">
              {error}
            </p>
          )}
        </div>
      </InfoCard>
      <InfoCard title={ko.shareConnect}>
        <InfoRows
          rows={[
            {
              label: "macOS",
              value: `smb://${host}/${ko.shareNamePlaceholder}`,
            },
            {
              label: "Windows",
              value: `\\\\${host}\\${ko.shareNamePlaceholder}`,
            },
          ]}
        />
        <p className="empty-copy">{ko.shareConnectHint}</p>
      </InfoCard>
    </>
  );
}
export function SharingPage({
  page,
}: {
  page: "users" | "shares" | "file-services";
}) {
  const { data, loading, error, refresh, apply } = useSharing(
    page === "shares",
  );
  const disabled = loading || !!error || !!data?.configurationChanged;
  return (
    <>
      <div className="storage-toolbar">
        <Button variant="outline" loading={loading} onClick={refresh}>
          <RefreshCw size={16} />
          {ko.refreshStorage}
        </Button>
      </div>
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
        <InfoCard
          title={
            page === "users"
              ? ko.userAccounts
              : page === "shares"
                ? ko.shares
                : ko.smb
          }
        >
          <p className="empty-copy">
            {loading ? ko.shareLoading : ko.shareUnavailable}
          </p>
        </InfoCard>
      ) : page === "users" ? (
        <UsersPage data={data} apply={apply} disabled={disabled} />
      ) : page === "shares" ? (
        <SharesPage data={data} apply={apply} disabled={disabled} />
      ) : (
        <>
          <ServicesPage data={data} apply={apply} disabled={disabled} />
          <SFTPSettings />
          <FileManagerSettings />
        </>
      )}
    </>
  );
}

function SFTPSettings() {
  const [data, setData] = useState<{
    enabled: boolean;
    active: boolean;
    port: number;
    fingerprint?: string;
  } | null>(null);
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
  async function change(enabled: boolean) {
    setBusy(true);
    setError("");
    try {
      const response = await fetch("/api/sftp/settings", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "X-Satronix-Request": "1",
        },
        body: JSON.stringify({ enabled }),
        signal: AbortSignal.timeout(12000),
      });
      if (!response.ok) throw new Error();
      setData(await response.json());
    } catch {
      setError("SFTP 설정을 적용할 수 없습니다.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <InfoCard title="SFTP">
      <div className="file-setting">
        <div className="volume-job-icon">
          <Server size={20} />
        </div>
        <div className="file-setting-copy">
          <strong>SFTP</strong>
          <p>파일 공유 전용 계정과 사용자·그룹 권한을 사용합니다.</p>
        </div>
        <Switch
          aria-label="SFTP 활성화"
          checked={data?.enabled ?? false}
          disabled={!data || busy}
          onCheckedChange={change}
        />
      </div>
      {data && (
        <InfoRows
          rows={[
            {
              label: ko.status,
              value: (
                <Badge variant={data.active ? "success" : "outline"}>
                  {data.active ? ko.active : ko.inactive}
                </Badge>
              ),
            },
            { label: "포트", value: `TCP ${data.port}` },
            {
              label: "접속 주소",
              value: `sftp://${typeof window === "undefined" ? "satronix.local" : window.location.hostname}:${data.port}`,
            },
            { label: "호스트 키 지문", value: data.fingerprint ?? "—" },
          ]}
        />
      )}
      <p className="empty-copy">
        기존 파일 공유 계정은 비밀번호를 한 번 다시 설정하면 웹 파일 관리자와
        SFTP 로그인을 사용할 수 있습니다.
      </p>
      {error && (
        <Alert variant="error">
          <AlertTitle>{error}</AlertTitle>
          <Button variant="outline" onClick={load}>
            {ko.retry}
          </Button>
        </Alert>
      )}
    </InfoCard>
  );
}
