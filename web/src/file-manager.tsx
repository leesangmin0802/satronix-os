import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import { SectionNav } from "./section-nav";
import {
  ArrowLeft,
  ChevronLeft,
  ChevronRight,
  Download,
  Eye,
  File,
  Folder,
  FolderInput,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Home,
  Lock,
  MoreHorizontal,
  RefreshCw,
  Trash2,
  Upload,
} from "lucide-react";
import { Alert, AlertTitle } from "./components/ui/alert";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import {
  Dialog,
  DialogPopup,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogPanel,
  DialogFooter,
  DialogClose,
} from "./components/ui/dialog";
import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
} from "./components/ui/empty";
import { Field, FieldLabel } from "./components/ui/field";
import { Input } from "./components/ui/input";
import { Progress } from "./components/ui/progress";
import { Spinner } from "./components/ui/spinner";
import { Switch } from "./components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "./components/ui/table";
import { ko } from "./messages";

type Share = {
  id: string;
  name: string;
  volume: string;
  recycle: boolean;
  writable?: boolean;
};
type Snapshot = { enabled: boolean; shares: Share[] };
type Entry = {
  name: string;
  kind: "directory" | "file" | "blocked";
  size: number;
  modified: string;
};
type Listing = { entries: Entry[]; offset: number; more: boolean };
type Action = {
  shareId: string;
  action: "mkdir" | "move" | "delete";
  path: string;
  destination?: string;
  destinationShareId?: string;
  confirmation?: string;
};
type Operation =
  | { type: "mkdir" }
  | { type: "move" | "delete" | "preview"; entry: Entry };
type UploadState = {
  name: string;
  position: number;
  count: number;
  percent: number;
};
const pageSize = 100;
const messages: Record<string, string> = {
  file_disabled: ko.fileManagerOff,
  file_share_unavailable: ko.fileManagerUnavailableShare,
  file_invalid_path: ko.fileManagerInvalidPath,
  file_unsafe: ko.fileManagerUnsafe,
  file_not_found: ko.fileManagerMissing,
  file_exists: ko.fileManagerExists,
  file_not_empty: ko.fileManagerNotEmpty,
  file_changed: ko.fileManagerChanged,
  file_storage_full: ko.fileManagerFull,
  file_busy: ko.fileManagerBusy,
  file_read_only: "읽기 전용 공유 폴더입니다.",
  file_cross_volume: "다른 볼륨으로 이동하려면 다운로드 후 업로드하세요.",
  file_preview_unsupported: ko.fileManagerPreviewUnsupported,
  file_preview_too_large: ko.fileManagerPreviewLarge,
  file_quota_exceeded: ko.fileManagerQuotaExceeded,
  file_unavailable: ko.fileManagerUnavailable,
  agent_unavailable: ko.fileManagerUnavailable,
  confirmation_required: ko.fileManagerConfirm,
};
function failure(code?: string) {
  return messages[code ?? ""] ?? ko.fileManagerFailed;
}
function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : ko.fileManagerFailed;
}
function route(action: string, share: string, path: string, offset?: number) {
  const query = new URLSearchParams({ share, path });
  if (offset !== undefined) query.set("offset", String(offset));
  return `/api/files/${action}?${query}`;
}
function join(parent: string, name: string) {
  return parent ? `${parent}/${name}` : name;
}
function parent(path: string) {
  return path.split("/").slice(0, -1).join("/");
}
function fileSize(size: number) {
  // File sizes remain legible while storage capacity elsewhere stays in GB.
  if (size < 1000) return `${size} B`;
  if (size < 1_000_000)
    return `${(size / 1000).toLocaleString("ko-KR", { maximumFractionDigits: 2 })} KB`;
  if (size < 1_000_000_000)
    return `${(size / 1_000_000).toLocaleString("ko-KR", { maximumFractionDigits: 2 })} MB`;
  return `${(size / 1_000_000_000).toLocaleString("ko-KR", { maximumFractionDigits: 2 })} GB`;
}
async function json<T>(
  url: string,
  signal?: AbortSignal,
  method = "GET",
  body?: unknown,
): Promise<T> {
  const result = await fetch(url, {
    method,
    cache: "no-store",
    signal,
    ...(body !== undefined
      ? {
          headers: {
            "Content-Type": "application/json",
            "X-Satronix-Request": "1",
          },
          body: JSON.stringify(body),
        }
      : {}),
  });
  if (!result.ok)
    throw new Error(failure((await result.json().catch(() => ({}))).code));
  return (await result.json()) as T;
}
export function useFileSettings(poll = false) {
  const [data, setData] = useState<Snapshot | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    try {
      const result = await json<Snapshot>(
        "/api/files",
        AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]),
      );
      if (!controller.signal.aborted) {
        setData(result);
        setError("");
      }
    } catch (err) {
      if (!controller.signal.aborted) setError(errorMessage(err));
    }
  }, []);
  useEffect(() => {
    void refresh();
    const timer = poll
      ? window.setInterval(() => void refresh(), 8000)
      : undefined;
    return () => {
      request.current?.abort();
      window.clearInterval(timer);
    };
  }, [poll, refresh]);
  async function change(enabled: boolean) {
    request.current?.abort();
    setBusy(true);
    setError("");
    try {
      setData(
        await json<Snapshot>(
          "/api/files/settings",
          AbortSignal.timeout(10000),
          "PUT",
          { enabled },
        ),
      );
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return { data, error, busy, refresh, change };
}
export function FileManagerSettings() {
  const settings = useFileSettings();
  return (
    <Card className="package-card">
      <CardHeader>
        <span className="package-icon">
          <FolderOpen size={24} strokeWidth={1.7} aria-hidden="true" />
        </span>
        <CardTitle render={<h3 />}>{ko.fileManagerService}</CardTitle>
        <p className="empty-copy">{ko.fileManagerServiceHint}</p>
      </CardHeader>
      <CardPanel className="grid gap-3">
        <div className="file-setting">
          <div className="file-setting-copy">
            <strong>{ko.status}</strong>
            <p>
              {settings.data
                ? settings.data.enabled
                  ? ko.active
                  : ko.inactive
                : ko.pendingData}
            </p>
          </div>
          <Switch
            aria-label={ko.fileManagerService}
            checked={settings.data?.enabled ?? false}
            disabled={!settings.data || settings.busy}
            onCheckedChange={(enabled) => void settings.change(enabled)}
          />
        </div>
        {settings.data && (
          <div className="action-row">
            <Badge variant={settings.data.enabled ? "success" : "outline"}>
              {settings.data.enabled ? ko.active : ko.inactive}
            </Badge>
            {settings.data.enabled && (
              <Button size="sm" variant="outline" render={<a href="#/files/manager" />}>
                {ko.fileManager}
              </Button>
            )}
          </div>
        )}
        {settings.error && (
          <Alert variant="error">
            <AlertTitle>{settings.error}</AlertTitle>
            <Button variant="outline" size="sm" onClick={settings.refresh}>
              {ko.retry}
            </Button>
          </Alert>
        )}
      </CardPanel>
    </Card>
  );
}
function Message({
  icon,
  title,
  description,
  children,
}: {
  icon: ReactNode;
  title: string;
  description?: string;
  children?: ReactNode;
}) {
  return (
    <Empty className="file-empty">
      <EmptyHeader>
        <EmptyMedia variant="icon">{icon}</EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        {description && <EmptyDescription>{description}</EmptyDescription>}
      </EmptyHeader>
      {children}
    </Empty>
  );
}
function useListing(
  share: string,
  path: string,
  offset: number,
  revision: number,
) {
  const [listing, setListing] = useState<Listing | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const key = JSON.stringify([share, path, offset, revision]);
  const [loadedKey, setLoadedKey] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    setListing(null);
    setError("");
    setLoading(true);
    if (!share) {
      setLoading(false);
      return;
    }
    json<Listing>(
      route("list", share, path, offset),
      AbortSignal.any([controller.signal, AbortSignal.timeout(10000)]),
    )
      .then((data) => {
        if (!controller.signal.aborted) setListing(data);
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(errorMessage(err));
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoading(false);
          setLoadedKey(key);
        }
      });
    return () => controller.abort();
  }, [share, path, offset, revision, key]);
  return loadedKey === key
    ? { listing, error, loading }
    : { listing: null, error: "", loading: true };
}

function FileIcon({ entry }: { entry: Entry }) {
  const Icon =
    entry.kind === "blocked"
      ? Lock
      : entry.name === ".recycle"
        ? Trash2
        : entry.kind === "directory"
          ? Folder
          : File;
  return (
    <Icon
      size={19}
      strokeWidth={1.7}
      className="file-row-icon"
      aria-hidden="true"
    />
  );
}
function Breadcrumb({
  share,
  path,
  navigate,
}: {
  share: Share;
  path: string;
  navigate: (path: string) => void;
}) {
  const parts = path ? path.split("/") : [];
  return (
    <nav aria-label={ko.fileManagerRoot} className="file-breadcrumb">
      <Button variant="ghost" size="sm" onClick={() => navigate("")}>
        <Home size={16} />
        {share.name}
      </Button>
      {parts.map((part, index) => (
        <span key={index}>
          <ChevronRight size={14} aria-hidden="true" />
          <Button
            variant="ghost"
            size="sm"
            onClick={() => navigate(parts.slice(0, index + 1).join("/"))}
          >
            {part === ".recycle" ? ko.fileManagerTrash : part}
          </Button>
        </span>
      ))}
    </nav>
  );
}
function Preview({
  share,
  path,
  entry,
}: {
  share: Share;
  path: string;
  entry: Entry;
}) {
  const [preview, setPreview] = useState<{
    image?: string;
    text?: string;
  } | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    let objectURL = "";
    async function load() {
      try {
        const response = await fetch(
          route("preview", share.id, join(path, entry.name)),
          {
            signal: AbortSignal.any([
              controller.signal,
              AbortSignal.timeout(30000),
            ]),
            cache: "no-store",
          },
        );
        if (!response.ok)
          throw new Error(
            failure((await response.json().catch(() => ({}))).code),
          );
        if (response.headers.get("Content-Type")?.startsWith("image/")) {
          const blob = await response.blob();
          if (controller.signal.aborted) return;
          objectURL = URL.createObjectURL(blob);
          setPreview({ image: objectURL });
        } else {
          const text = await response.text();
          if (!controller.signal.aborted) setPreview({ text });
        }
      } catch (err) {
        if (!controller.signal.aborted) setError(errorMessage(err));
      }
    }
    void load();
    return () => {
      controller.abort();
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [share.id, path, entry.name]);
  if (error)
    return (
      <Alert variant="warning">
        <AlertTitle>{error}</AlertTitle>
      </Alert>
    );
  if (!preview)
    return (
      <div className="file-preview-loading">
        <Spinner />
        {ko.fileManagerPreviewLoading}
      </div>
    );
  return preview.image ? (
    <img className="file-preview-image" src={preview.image} alt={entry.name} />
  ) : (
    <pre className="file-preview-text">{preview.text}</pre>
  );
}
function DestinationPicker({
  shares,
  shareId,
  path,
  sourceShare,
  sourcePath,
  onChange,
}: {
  shares: Share[];
  shareId: string;
  path: string;
  sourceShare: Share;
  sourcePath: string;
  onChange: (id: string, path: string) => void;
}) {
  const target = shares.find((s) => s.id === shareId) ?? sourceShare;
  const [offset, setOffset] = useState(0);
  const { listing, loading, error } = useListing(target.id, path, offset, 0);
  function navigate(id: string, next: string) {
    setOffset(0);
    onChange(id, next);
  }
  return (
    <div className="destination-picker">
      <div className="destination-shares">
        {shares
          .filter((s) => s.writable !== false)
          .map((s) => (
            <Button
              key={s.id}
              size="sm"
              variant={s.id === target.id ? "secondary" : "outline"}
              disabled={s.volume !== sourceShare.volume}
              onClick={() => navigate(s.id, "")}
            >
              <HardDrive size={16} />
              {s.name}
            </Button>
          ))}
      </div>
      <div className="destination-location">
        <Button
          size="icon-sm"
          variant="outline"
          disabled={!path}
          aria-label={ko.fileManagerUp}
          onClick={() => navigate(target.id, parent(path))}
        >
          <ArrowLeft />
        </Button>
        <Breadcrumb
          share={target}
          path={path}
          navigate={(next) => navigate(target.id, next)}
        />
      </div>
      <div className="destination-folders">
        {loading ? (
          <div className="file-preview-loading">
            <Spinner />
          </div>
        ) : error ? (
          <Alert variant="error">
            <AlertTitle>{error}</AlertTitle>
          </Alert>
        ) : listing?.entries.filter(
            (e) =>
              e.kind === "directory" &&
              !(
                target.id === sourceShare.id &&
                (join(path, e.name) === sourcePath ||
                  join(path, e.name).startsWith(sourcePath + "/"))
              ),
          ).length ? (
          listing.entries
            .filter(
              (e) =>
                e.kind === "directory" &&
                !(
                  target.id === sourceShare.id &&
                  (join(path, e.name) === sourcePath ||
                    join(path, e.name).startsWith(sourcePath + "/"))
                ),
            )
            .map((e) => (
              <Button
                className="destination-folder"
                key={e.name}
                variant="ghost"
                onClick={() => navigate(target.id, join(path, e.name))}
              >
                <Folder size={18} />
                <span>
                  {e.name === ".recycle" ? ko.fileManagerTrash : e.name}
                </span>
                <ChevronRight size={15} />
              </Button>
            ))
        ) : (
          <p className="file-hint">하위 폴더가 없습니다.</p>
        )}
      </div>
      {listing && (offset > 0 || listing.more) && (
        <div className="file-footer">
          <Button
            size="sm"
            variant="outline"
            disabled={!offset}
            onClick={() => setOffset(Math.max(0, offset - pageSize))}
          >
            {ko.fileManagerPrevious}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={!listing.more}
            onClick={() => setOffset(offset + pageSize)}
          >
            {ko.fileManagerNext}
          </Button>
        </div>
      )}
      <p className="file-hint">
        선택한 위치 · {target.name}
        {path ? ` / ${path.replaceAll("/", " / ")}` : ""}
      </p>
    </div>
  );
}

function ActionDialog({
  operation,
  share,
  shares,
  path,
  close,
  complete,
}: {
  operation: Operation;
  share: Share;
  shares: Share[];
  path: string;
  close: () => void;
  complete: () => void;
}) {
  const entry = operation.type === "mkdir" ? null : operation.entry;
  const [name, setName] = useState(entry?.name ?? "");
  const [target, setTarget] = useState(path);
  const [targetShare, setTargetShare] = useState(share.id);

  const [confirmation, setConfirmation] = useState("");
  const confirmed =
    entry != null &&
    confirmation.normalize("NFC") === entry.name.normalize("NFC");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const deleteToTrash =
    share.recycle && path !== ".recycle" && !path.startsWith(".recycle/");
  const title =
    operation.type === "mkdir"
      ? ko.fileManagerNewFolder
      : operation.type === "move"
        ? ko.fileManagerMove
        : operation.type === "delete"
          ? ko.fileManagerDelete
          : ko.fileManagerPreview;
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError("");
    const action: Action = {
      shareId: share.id,
      action:
        operation.type === "mkdir"
          ? "mkdir"
          : operation.type === "move"
            ? "move"
            : "delete",
      path: join(path, entry?.name ?? name),
    };
    if (operation.type === "move") {
      action.destination = join(target, name);
      action.destinationShareId = targetShare;
    }
    if (operation.type === "delete")
      action.confirmation = confirmed ? join(path, entry!.name) : "";
    try {
      await json(
        "/api/files/actions",
        AbortSignal.timeout(15000),
        "POST",
        action,
      );
      complete();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <DialogPopup
        className={
          operation.type === "preview" || operation.type === "move"
            ? "sm:max-w-3xl"
            : ""
        }
        showCloseButton={!busy}
      >
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {entry?.name ?? ko.fileManagerDescription}
          </DialogDescription>
        </DialogHeader>
        {operation.type === "preview" ? (
          <>
            <DialogPanel>
              <Preview share={share} path={path} entry={operation.entry} />
            </DialogPanel>
            <DialogFooter>
              <DialogClose render={<Button variant="outline" />}>
                {ko.fileManagerClose}
              </DialogClose>
              <Button
                render={
                  <a
                    href={route(
                      "download",
                      share.id,
                      join(path, operation.entry.name),
                    )}
                    download
                  />
                }
              >
                <Download size={16} />
                {ko.fileManagerDownload}
              </Button>
            </DialogFooter>
          </>
        ) : (
          <form className="flex min-h-0 flex-col" onSubmit={submit}>
            <DialogPanel className="grid gap-4">
              {operation.type === "delete" ? (
                <>
                  <Alert variant="warning">
                    <AlertTitle>
                      {deleteToTrash
                        ? ko.fileManagerTrashHint
                        : ko.fileManagerDeleteHint}
                    </AlertTitle>
                  </Alert>
                  <Field>
                    <FieldLabel>{ko.fileManagerConfirm}</FieldLabel>
                    <Input
                      value={confirmation}
                      onChange={(event) => setConfirmation(event.target.value)}
                      placeholder={entry?.name}
                      required
                    />
                  </Field>
                </>
              ) : (
                <>
                  <Field>
                    <FieldLabel>
                      {operation.type === "mkdir"
                        ? ko.fileManagerFolderName
                        : ko.fileManagerNewName}
                    </FieldLabel>
                    <Input
                      value={name}
                      onChange={(event) => setName(event.target.value)}
                      placeholder={
                        operation.type === "mkdir"
                          ? ko.fileManagerFolderName
                          : undefined
                      }
                      required
                    />
                  </Field>
                  {operation.type === "move" && (
                    <DestinationPicker
                      shares={shares}
                      shareId={targetShare}
                      path={target}
                      sourceShare={share}
                      sourcePath={join(path, entry!.name)}
                      onChange={(id, next) => {
                        setTargetShare(id);
                        setTarget(next);
                      }}
                    />
                  )}
                </>
              )}
              {error && (
                <Alert variant="error">
                  <AlertTitle>{error}</AlertTitle>
                </Alert>
              )}
            </DialogPanel>
            <DialogFooter className="shrink-0">
              <Button variant="outline" disabled={busy} onClick={close}>
                {ko.fileManagerCancel}
              </Button>
              <Button
                type="submit"
                variant={
                  operation.type === "delete" ? "destructive" : "default"
                }
                loading={busy}
                disabled={
                  operation.type === "delete"
                    ? !confirmed
                    : (operation.type === "move" &&
                        targetShare === share.id &&
                        target === path &&
                        name === entry?.name) ||
                      !name ||
                      name.includes("/") ||
                      name.includes("\\") ||
                      name === "." ||
                      name === ".."
                }
              >
                {operation.type === "delete"
                  ? ko.delete
                  : operation.type === "move"
                    ? "여기로 이동"
                    : ko.save}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogPopup>
    </Dialog>
  );
}

function ShareBrowser({
  share,
  shares,
  selectShare,
  refreshSettings,
}: {
  share: Share;
  shares: Share[];
  selectShare: (id: string) => void;
  refreshSettings: () => void;
}) {
  const [path, setPath] = useState("");
  const [offset, setOffset] = useState(0);
  const [revision, setRevision] = useState(0);
  const [operation, setOperation] = useState<Operation | null>(null);
  const [mobileEntry, setMobileEntry] = useState<Entry | null>(null);
  const [upload, setUpload] = useState<UploadState | null>(null);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const chooser = useRef<HTMLInputElement>(null);
  const transfer = useRef<XMLHttpRequest | null>(null);
  const cancelled = useRef(false);
  const mounted = useRef(true);
  const {
    listing,
    loading,
    error: listingError,
  } = useListing(share.id, path, offset, revision);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      cancelled.current = true;
      transfer.current?.abort();
    };
  }, []);
  function reload() {
    setRevision((value) => value + 1);
    refreshSettings();
  }
  function navigate(next: string) {
    if (upload) return;
    setPath(next);
    setOffset(0);
    setError("");
    setNotice("");
  }
  function send(file: globalThis.File, index: number, count: number) {
    return new Promise<void>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      transfer.current = xhr;
      xhr.open("PUT", route("upload", share.id, join(path, file.name)));
      xhr.setRequestHeader("X-Satronix-Request", "1");
      xhr.setRequestHeader("Content-Type", "application/octet-stream");
      xhr.upload.onprogress = (event) => {
        if (mounted.current)
          setUpload({
            name: file.name,
            position: index + 1,
            count,
            percent:
              event.lengthComputable && event.total
                ? Math.floor((event.loaded / event.total) * 100)
                : 0,
          });
      };
      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) resolve();
        else {
          let code: string | undefined;
          try {
            code = JSON.parse(xhr.responseText).code;
          } catch {
            /* connection failure */
          }
          reject(new Error(failure(code)));
        }
      };
      xhr.onerror = () => reject(new Error(ko.fileManagerFailed));
      xhr.onabort = () => reject(new Error(ko.fileManagerCancelled));
      setUpload({ name: file.name, position: index + 1, count, percent: 0 });
      xhr.send(file);
    });
  }
  async function uploadFiles(files: globalThis.File[]) {
    if (!files.length || upload) return;
    setNotice("");
    setError("");
    cancelled.current = false;
    try {
      for (let i = 0; i < files.length; i++) {
        if (cancelled.current) break;
        await send(files[i], i, files.length);
      }
      if (mounted.current && !cancelled.current)
        setNotice(ko.fileManagerUploadDone);
    } catch (err) {
      if (mounted.current) setError(errorMessage(err));
    } finally {
      transfer.current = null;
      if (mounted.current) {
        setUpload(null);
        setOffset(0);
        reload();
      }
    }
  }
  const entries = [...(listing?.entries ?? [])].sort(
    (a, b) =>
      (a.kind === "directory" ? 0 : 1) - (b.kind === "directory" ? 0 : 1) ||
      a.name.localeCompare(b.name, "ko"),
  );
  return (
    <div className="file-browser">
      <Card className="file-share-card">
        <CardHeader>
          <CardTitle>{ko.shares}</CardTitle>
        </CardHeader>
        <CardPanel className="file-shares">
          {shares.map((item) => (
            <Button
              key={item.id}
              variant={item.id === share.id ? "secondary" : "ghost"}
              className="file-share-button"
              disabled={!!upload}
              onClick={() => selectShare(item.id)}
              aria-current={item.id === share.id ? "true" : undefined}
            >
              <HardDrive size={19} />
              <span>
                <strong>{item.name}</strong>
                <small>
                  {item.volume}
                  {item.writable === false ? " · 읽기 전용" : ""}
                </small>
              </span>
              {item.id === share.id && (
                <ChevronRight className="file-share-chevron" size={16} />
              )}
            </Button>
          ))}
        </CardPanel>
      </Card>
      <Card className="file-content-card">
        <div className="file-toolbar">
          <div className="file-toolbar-group">
            <Button
              variant="outline"
              size="icon"
              aria-label={ko.fileManagerUp}
              title={ko.fileManagerUp}
              disabled={!path || !!upload}
              onClick={() => navigate(parent(path))}
            >
              <ArrowLeft />
            </Button>
            <Button
              variant="outline"
              size="icon"
              aria-label={ko.refreshStorage}
              title={ko.refreshStorage}
              onClick={reload}
              disabled={!!upload}
              loading={loading}
            >
              <RefreshCw />
            </Button>
          </div>
          <div className="file-toolbar-group">
            <Button
              variant="outline"
              disabled={
                share.writable === false ||
                loading ||
                !!listingError ||
                !!upload
              }
              onClick={() => setOperation({ type: "mkdir" })}
            >
              <FolderPlus />
              {ko.fileManagerNewFolder}
            </Button>
            <Button
              disabled={
                share.writable === false ||
                loading ||
                !!listingError ||
                !!upload
              }
              onClick={() => chooser.current?.click()}
            >
              <Upload />
              {ko.fileManagerUpload}
            </Button>
            <input
              ref={chooser}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                void uploadFiles(Array.from(event.target.files ?? []));
                event.target.value = "";
              }}
            />
          </div>
        </div>
        <div className="file-location">
          <Breadcrumb share={share} path={path} navigate={navigate} />
          <Badge variant="outline">
            {share.volume}
            {share.writable === false ? " · 읽기 전용" : ""}
          </Badge>
        </div>
        {upload && (
          <div className="file-transfer">
            <div>
              <strong>{upload.name}</strong>
              <span>
                {upload.percent === 100
                  ? ko.fileManagerFinishing
                  : ko.fileManagerUploading}{" "}
                · {upload.position}/{upload.count} · {upload.percent}%
              </span>
            </div>
            <Progress
              value={upload.percent}
              aria-label={ko.fileManagerUploading}
            />
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                cancelled.current = true;
                transfer.current?.abort();
              }}
            >
              {ko.fileManagerCancel}
            </Button>
          </div>
        )}
        {(error || listingError) && (
          <div className="file-inline-alert">
            <Alert variant="error">
              <AlertTitle>{error || listingError}</AlertTitle>
            </Alert>
          </div>
        )}
        {notice && (
          <div className="file-inline-alert" role="status">
            <Alert variant="success">
              <AlertTitle>{notice}</AlertTitle>
            </Alert>
          </div>
        )}
        {loading ? (
          <div className="file-preview-loading">
            <Spinner />
            {ko.fileManagerLoading}
          </div>
        ) : listing && entries.length > 0 ? (
          <div className="table-scroll">
            <Table className="file-table">
              <TableHeader>
                <TableRow>
                  <TableHead>{ko.name}</TableHead>
                  <TableHead>{ko.fileManagerType}</TableHead>
                  <TableHead>{ko.fileManagerSize}</TableHead>
                  <TableHead>{ko.fileManagerModified}</TableHead>
                  <TableHead className="text-right">
                    {ko.fileManagerActions}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {entries.map((entry) => {
                  const protectedFolder =
                    path === "" && entry.name === ".recycle";
                  const label = protectedFolder
                    ? ko.fileManagerTrash
                    : entry.name;
                  const canChange =
                    entry.kind !== "blocked" &&
                    !protectedFolder &&
                    !upload &&
                    share.writable !== false;
                  return (
                    <TableRow key={entry.name}>
                      <TableCell>
                        <button
                          className="file-name"
                          disabled={entry.kind === "blocked" || !!upload}
                          onClick={() =>
                            entry.kind === "directory"
                              ? navigate(join(path, entry.name))
                              : setOperation({ type: "preview", entry })
                          }
                        >
                          <FileIcon entry={entry} />
                          <span className="file-name-copy">
                            <span>{label}</span>
                            {entry.kind === "file" && (
                              <small>{fileSize(entry.size)}</small>
                            )}
                          </span>
                        </button>
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {entry.kind === "directory"
                          ? ko.fileManagerFolder
                          : entry.kind === "file"
                            ? ko.fileManagerFile
                            : ko.fileManagerBlocked}
                      </TableCell>
                      <TableCell className="tabular-nums text-muted-foreground">
                        {entry.kind === "file" ? fileSize(entry.size) : "—"}
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {new Date(entry.modified).toLocaleString("ko-KR", {
                          dateStyle: "medium",
                          timeStyle: "short",
                        })}
                      </TableCell>
                      <TableCell>
                        <div className="file-row-actions">
                          {entry.kind === "file" && (
                            <>
                              <Button
                                size="icon-sm"
                                variant="ghost"
                                title={ko.fileManagerPreview}
                                aria-label={`${label} ${ko.fileManagerPreview}`}
                                onClick={() =>
                                  setOperation({ type: "preview", entry })
                                }
                              >
                                <Eye />
                              </Button>
                              <Button
                                size="icon-sm"
                                variant="ghost"
                                title={ko.fileManagerDownload}
                                aria-label={`${label} ${ko.fileManagerDownload}`}
                                render={
                                  <a
                                    href={route(
                                      "download",
                                      share.id,
                                      join(path, entry.name),
                                    )}
                                    download
                                  />
                                }
                              >
                                <Download />
                              </Button>
                            </>
                          )}
                          {canChange && (
                            <>
                              <Button
                                size="icon-sm"
                                variant="ghost"
                                title={ko.fileManagerMove}
                                aria-label={`${label} ${ko.fileManagerMove}`}
                                onClick={() =>
                                  setOperation({ type: "move", entry })
                                }
                              >
                                <FolderInput />
                              </Button>
                              <Button
                                size="icon-sm"
                                variant="ghost"
                                title={ko.delete}
                                aria-label={`${label} ${ko.delete}`}
                                onClick={() =>
                                  setOperation({ type: "delete", entry })
                                }
                              >
                                <Trash2 />
                              </Button>
                            </>
                          )}
                        </div>
                        {(entry.kind === "file" || canChange) && (
                          <Button
                            className="file-mobile-actions"
                            variant="ghost"
                            size="icon-lg"
                            aria-label={`${label} ${ko.fileManagerActions}`}
                            onClick={() => setMobileEntry(entry)}
                          >
                            <MoreHorizontal />
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        ) : (
          !listingError && (
            <Message icon={<FolderOpen />} title={ko.fileManagerEmpty} />
          )
        )}
        {listing && (
          <div className="file-footer">
            <span>
              {offset + (entries.length ? 1 : 0)}–{offset + entries.length}
            </span>
            <div>
              <Button
                size="sm"
                variant="outline"
                disabled={offset === 0 || !!upload}
                onClick={() => setOffset(Math.max(0, offset - pageSize))}
              >
                <ChevronLeft />
                {ko.fileManagerPrevious}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={!listing.more || !!upload}
                onClick={() => setOffset(offset + pageSize)}
              >
                {ko.fileManagerNext}
                <ChevronRight />
              </Button>
            </div>
          </div>
        )}
        {mobileEntry && (
          <Dialog
            open
            onOpenChange={(open) => {
              if (!open) setMobileEntry(null);
            }}
          >
            <DialogPopup>
              <DialogHeader>
                <DialogTitle>{mobileEntry.name}</DialogTitle>
                <DialogDescription>{ko.fileManagerActions}</DialogDescription>
              </DialogHeader>
              <DialogPanel className="grid gap-2">
                {mobileEntry.kind === "file" && (
                  <>
                    <Button
                      variant="outline"
                      onClick={() => {
                        setOperation({ type: "preview", entry: mobileEntry });
                        setMobileEntry(null);
                      }}
                    >
                      <Eye />
                      {ko.fileManagerPreview}
                    </Button>
                    <Button
                      variant="outline"
                      render={
                        <a
                          href={route(
                            "download",
                            share.id,
                            join(path, mobileEntry.name),
                          )}
                          download
                        />
                      }
                      onClick={() => setMobileEntry(null)}
                    >
                      <Download />
                      {ko.fileManagerDownload}
                    </Button>
                  </>
                )}
                {!upload && share.writable !== false && (
                  <>
                    <Button
                      variant="outline"
                      onClick={() => {
                        setOperation({ type: "move", entry: mobileEntry });
                        setMobileEntry(null);
                      }}
                    >
                      <FolderInput />
                      {ko.fileManagerMove}
                    </Button>
                    <Button
                      variant="outline"
                      onClick={() => {
                        setOperation({ type: "delete", entry: mobileEntry });
                        setMobileEntry(null);
                      }}
                    >
                      <Trash2 />
                      {ko.delete}
                    </Button>
                  </>
                )}
              </DialogPanel>
              <DialogFooter>
                <DialogClose render={<Button variant="outline" />}>
                  {ko.fileManagerClose}
                </DialogClose>
              </DialogFooter>
            </DialogPopup>
          </Dialog>
        )}
        {operation && (
          <ActionDialog
            key={`${operation.type}-${"entry" in operation ? operation.entry.name : ""}`}
            operation={operation}
            share={share}
            shares={shares}
            path={path}
            close={() => setOperation(null)}
            complete={() => {
              setOperation(null);
              setNotice(ko.fileManagerDone);
              setError("");
              setOffset(0);
              reload();
            }}
          />
        )}
      </Card>
    </div>
  );
}
export function FileManagerPage({
  fileUser = false,
}: { fileUser?: boolean } = {}) {
  const { data, error, refresh } = useFileSettings(true);
  const [selected, setSelected] = useState("");
  const share =
    data?.shares.find((item) => item.id === selected) ?? data?.shares[0];
  return (
    <>
      <div className="page-heading">
        <div>
          <h1>{ko.fileManager}</h1>
          <p>{ko.fileManagerDescription}</p>
        </div>
        {data && (
          <Badge variant={data.enabled ? "success" : "outline"}>
            {data.enabled ? ko.active : ko.inactive}
          </Badge>
        )}
      </div>
      {!fileUser && <SectionNav page="file-manager" />}
      {error && (
        <Alert variant="error" className="mb-4">
          <AlertTitle>{error}</AlertTitle>
          <Button variant="outline" size="sm" onClick={refresh}>
            {ko.retry}
          </Button>
        </Alert>
      )}
      {!data ? (
        <Card>
          <Message icon={<Spinner />} title={ko.fileManagerLoading} />
        </Card>
      ) : !data.enabled ? (
        <Card>
          <Message
            icon={<Lock />}
            title={ko.fileManagerOff}
            description={ko.fileManagerEnableHint}
          >
            {!fileUser && (
              <Button render={<a href="#/files/services" />}>
                {ko.fileManagerSettings}
              </Button>
            )}
          </Message>
        </Card>
      ) : !share ? (
        <Card>
          <Message icon={<FolderOpen />} title={ko.fileManagerNoShares}>
            {!fileUser && (
              <Button render={<a href="#/files/shares" />}>
                {ko.fileManagerCreateShare}
              </Button>
            )}
          </Message>
        </Card>
      ) : (
        <ShareBrowser
          key={share.id}
          share={share}
          shares={data.shares}
          selectShare={setSelected}
          refreshSettings={refresh}
        />
      )}
    </>
  );
}
