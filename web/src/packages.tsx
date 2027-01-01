import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
} from "./components/ui/empty";
import { Input } from "./components/ui/input";
import { useEffect, useState, type ChangeEvent } from "react";
import { PackageSectionNav } from "./section-nav";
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
import {
  Code,
  Coffee,
  Container,
  Database,
  FileArchive,
  Globe,
  Layers,
  Package,
  Play,
  Plus,
  Search,
  X,
} from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Alert, AlertTitle } from "./components/ui/alert";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";
import { ContainersDialog } from "./docker";
import { WebServerDialog, WebServerSetupDialog } from "./web-server";
import { PageSkeleton, StatusKpiStrip } from "./ui-helpers";
import { useToast } from "./toast";
import { packageContainersFromHash, packageWebServerFromHash } from "./navigation";
import {
  AvailableUpdatesDialog,
  PackageActions,
  RepositorySearch,
  ExternalInstall,
  PackageControlDialog,
  PackageJobsDialog,
  PackageRefresh,
  isPackageLatest,
  usePackageControl,
  type PackageControl,
  type PackageJob,
  type ManagedPackage,
} from "./package-controls";

const catalog = [
  {
    id: "docker",
    name: ko.docker,
    packageName: "docker.io",
    description: ko.defaultDockerDescription,
    icon: Container,
    keywords: "docker-ce docker.io 컨테이너",
  },
  {
    id: "web-server",
    name: ko.webServer,
    packageName: "nginx · apache2 · php",
    description: "Nginx, Apache, Caddy, PHP-FPM 엔진 선택 및 웹 파일 경로·가상 호스트 통합 관리",
    icon: Globe,
    keywords: "nginx apache apache2 caddy lighttpd php 웹 서버 가상 호스트",
  },
  {
    id: "plex",
    name: ko.plex,
    packageName: "plexmediaserver",
    description: ko.plexDescription,
    icon: Play,
    keywords: "plexmediaserver 미디어",
  },
  {
    id: "java",
    name: ko.java,
    packageName: "default-jre-headless",
    description: ko.javaDescription,
    icon: Coffee,
    keywords: "jdk jre openjdk 자바",
  },
  {
    id: "php",
    name: ko.php,
    packageName: "php-fpm",
    description: ko.phpDescription,
    icon: Code,
    keywords: "php-cli php-fpm",
  },
  {
    id: "postgresql",
    name: "PostgreSQL",
    packageName: "postgresql",
    description: "안정적인 오픈소스 관계형 데이터베이스 서버입니다.",
    icon: Database,
    keywords: "postgres sql db 데이터베이스",
  },
  {
    id: "redis",
    name: "Redis",
    packageName: "redis-server",
    description: "인메모리 캐시 및 메시지 브로커 저장소입니다.",
    icon: Layers,
    keywords: "redis cache 캐시",
  },
];

type InstalledPackage = ManagedPackage & { application?: string };
type Inventory = {
  state: "pending" | "ready" | "unavailable";
  packages: InstalledPackage[];
};

function matches(query: string, ...values: string[]) {
  const terms = query.trim().toLocaleLowerCase().split(/\s+/);
  const content = values.join(" ").toLocaleLowerCase();
  return terms.every((term) => content.includes(term));
}

function SearchField({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <label className="package-search">
      <Search size={17} aria-hidden="true" />
      <Input
        unstyled
        type="search"
        aria-label={label}
        placeholder={label}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </label>
  );
}

function PackageEmpty({ title, detail }: { title: string; detail?: string }) {
  return (
    <Empty role="status">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Package size={24} />
        </EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        {detail && <EmptyDescription>{detail}</EmptyDescription>}
      </EmptyHeader>
    </Empty>
  );
}

export function PackageCatalog({
  installed,
  control,
  onOpenWebSetup,
}: {
  installed: InstalledPackage[];
  control?: PackageControl;
  onOpenWebSetup?: () => void;
}) {
  const [query, setQuery] = useState("");
  const results = catalog.filter((item) =>
    matches(query, item.name, item.packageName, item.description, item.keywords),
  );
  return (
    <div className="package-catalog">
      <SearchField label={ko.searchCatalog} value={query} onChange={setQuery} />
      {results.length ? (
        <ul className="catalog-list">
          {results.map(({ id, name, packageName, description, icon: Icon }) => {
            const isInstalled = installed.some(
              (item) => item.application === id || item.name === packageName,
            );
            return (
              <li key={id} className="catalog-item">
                <span className="package-icon">
                  <Icon size={22} strokeWidth={1.7} aria-hidden="true" />
                </span>
                <div className="catalog-description">
                  <div className="catalog-name">
                    <strong>{name}</strong>
                    <Badge variant="outline">{packageName}</Badge>
                  </div>
                  <p>{description}</p>
                </div>
                {id === "web-server" ? (
                  <div className="flex items-center gap-2 flex-shrink-0">
                    {isInstalled && <Badge variant="success">{ko.installed}</Badge>}
                    {control || onOpenWebSetup ? (
                      <Button
                        variant="outline"
                        disabled={Boolean(control?.busy)}
                        onClick={() => {
                          if (onOpenWebSetup) onOpenWebSetup();
                          else control?.manage("install", { name: "nginx", version: "" });
                        }}
                      >
                        {isInstalled ? "엔진 구성" : ko.install}
                      </Button>
                    ) : (
                      <Button variant="outline" disabled>
                        {ko.install}
                      </Button>
                    )}
                  </div>
                ) : isInstalled ? (
                  <Badge variant="success">{ko.installed}</Badge>
                ) : control ? (
                  <Button
                    variant="outline"
                    disabled={control.busy}
                    onClick={() => control.manage("install", { name: packageName, version: "" })}
                  >
                    {ko.install}
                  </Button>
                ) : (
                  <Button variant="outline" disabled>
                    {ko.install}
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      ) : (
        <PackageEmpty title={ko.noPackageResults} />
      )}
    </div>
  );
}

function ExternalPackage() {
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState(false);
  function selectFile(event: ChangeEvent<HTMLInputElement>) {
    const selected = event.target.files?.[0] ?? null;
    const valid =
      selected != null && /\.deb$/i.test(selected.name) && selected.size > 0;
    setFile(valid ? selected : null);
    setError(selected != null && !valid);
  }
  return (
    <div className="external-package">
      <div className="external-package-file">
        <span className="package-icon">
          <FileArchive size={24} strokeWidth={1.7} aria-hidden="true" />
        </span>
        <div>
          <strong>{ko.debFile}</strong>
          <p>{ko.externalPackageDescription}</p>
        </div>
        <label className="package-file-label" htmlFor="external-deb-file">
          {ko.selectPackageFile}
        </label>
        <input
          type="file"
          id="external-deb-file"
          accept=".deb,application/vnd.debian.binary-package"
          onChange={selectFile}
          aria-describedby="external-package-selection"
        />
        <p
          className={`file-selection${error ? " file-error" : ""}`}
          id="external-package-selection"
          role="status"
        >
          {error ? ko.invalidDebFile : file ? ko.selectedPackageFile : ""}
        </p>
      </div>
      <div className="external-package-actions">
        <Button disabled>
          <Plus size={16} />
          {ko.install}
        </Button>
      </div>
    </div>
  );
}

function AddPackageDialog({
  installed,
  control,
  onOpenWebSetup,
}: {
  installed: InstalledPackage[];
  control?: PackageControl;
  onOpenWebSetup?: () => void;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button />}>
        <Plus size={16} />
        {ko.add}
      </DialogTrigger>
      <DialogPopup className="max-w-2xl" showCloseButton={false}>
        <DialogHeader className="flex-row items-start justify-between gap-3">
          <div>
            <DialogTitle>{ko.addPackage}</DialogTitle>
            <DialogDescription>{ko.addPackageDescription}</DialogDescription>
          </div>
          <DialogClose
            render={
              <Button variant="ghost" size="icon" aria-label={ko.close} />
            }
          >
            <X size={19} />
          </DialogClose>
        </DialogHeader>
        <Tabs defaultValue="recommended" className="package-dialog-tabs">
          <TabsList variant="underline" aria-label={ko.addPackage}>
            <TabsTab value="recommended">{ko.recommendedPackages}</TabsTab>
            <TabsTab value="search">{ko.repositorySearch}</TabsTab>
            <TabsTab value="external">{ko.installExternalPackage}</TabsTab>
          </TabsList>
          <TabsPanel value="recommended" className="package-dialog-panel">
            <PackageCatalog
              installed={installed}
              control={control}
              onOpenWebSetup={
                onOpenWebSetup
                  ? () => {
                      setOpen(false);
                      onOpenWebSetup();
                    }
                  : undefined
              }
            />
          </TabsPanel>
          <TabsPanel value="search" className="package-dialog-panel">
            {control ? (
              <RepositorySearch control={control} />
            ) : (
              <PackageEmpty title={ko.packageInstallPending} />
            )}
          </TabsPanel>
          <TabsPanel value="external" className="package-dialog-panel">
            {control ? (
              <ExternalInstall control={control} />
            ) : (
              <ExternalPackage />
            )}
          </TabsPanel>
        </Tabs>
        <DialogFooter className="items-center justify-between">
          {!control && <p>{ko.packageInstallPending}</p>}
          <DialogClose render={<Button variant="outline" />}>
            {ko.close}
          </DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  );
}

export function PackageManager({
  inventory,
  onRetry,
  control,
  jobs = [],
  onDeleteJob,
  onClearJobs,
  onOpenContainers,
  onOpenWebServer,
  onOpenWebSetup,
  refreshFeedback,
  onDismissRefreshFeedback,
}: {
  inventory: Inventory;
  onRetry: () => void;
  control?: PackageControl;
  jobs?: PackageJob[];
  onDeleteJob?: (id: string) => Promise<void>;
  onClearJobs?: () => Promise<void>;
  onOpenContainers?: () => void;
  onOpenWebServer?: () => void;
  onOpenWebSetup?: () => void;
  refreshFeedback?: { variant: "success" | "warning"; message: string } | null;
  onDismissRefreshFeedback?: () => void;
}) {
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<"all" | "updatable" | "latest">("all");
  const installedApps: {
    id: string;
    name: string;
    description: string;
    icon: typeof Package;
    keywords: string;
    packages: InstalledPackage[];
  }[] = catalog.flatMap((item) => {
    const packages = inventory.packages.filter(
      (installed) => installed.application === item.id,
    );
    return packages.length ? [{ ...item, packages }] : [];
  });
  const otherPackages = inventory.packages.filter(
    (item) => !catalog.some((app) => app.id === item.application),
  );
  if (otherPackages.length)
    installedApps.push({
      id: "other",
      name: "기타 패키지",
      description: "",
      icon: Package,
      keywords: "",
      packages: otherPackages,
    });
  const filtered = installedApps
    .map((item) => ({
      ...item,
      packages: item.packages.filter((pkg) => {
        if (statusFilter === "latest") return isPackageLatest(pkg);
        if (statusFilter === "updatable") return !isPackageLatest(pkg);
        return true;
      }),
    }))
    .filter((item) => item.packages.length > 0)
    .filter((item) =>
      matches(
        query,
        item.name,
        item.description,
        item.keywords,
        ...item.packages.flatMap(({ name, version }) => [name, version]),
      ),
    );
  const latestCount = inventory.packages.filter((item) => isPackageLatest(item)).length;
  const updatableCount = Math.max(0, inventory.packages.length - latestCount);
  const toolbar = (
    <div className="package-toolbar">
      <SearchField
        label={ko.searchInstalledPackages}
        value={query}
        onChange={setQuery}
      />
      {control && <PackageRefresh control={control} />}
      <PackageJobsDialog jobs={jobs} onDeleteJob={onDeleteJob} onClearJobs={onClearJobs} />
      <AddPackageDialog installed={inventory.packages} control={control} onOpenWebSetup={onOpenWebSetup} />
    </div>
  );
  return (
    <>
      <div className="page-heading package-page-heading">
        <div>
          <h1>{ko.packages}</h1>
          <p>{ko.packageDescription}</p>
        </div>
        {toolbar}
      </div>
      <PackageSectionNav active="packages" />
      {refreshFeedback && (
        <Alert variant={refreshFeedback.variant} className="mb-4 flex items-center justify-between gap-3">
          <AlertTitle>{refreshFeedback.message}</AlertTitle>
          {onDismissRefreshFeedback && (
            <Button variant="ghost" size="icon-sm" aria-label={ko.close} onClick={onDismissRefreshFeedback}>
              <X size={15} />
            </Button>
          )}
        </Alert>
      )}
      {inventory.state === "ready" && (
        <StatusKpiStrip
          items={[
            { label: ko.installedPackages, value: inventory.packages.length },
            { label: ko.packageLatestBadge, value: latestCount },
            { label: "업데이트 가능", value: updatableCount },
          ]}
        />
      )}
      <section aria-label={ko.installedPackages}>
        <div className="package-list-heading-row">
          <div className="package-list-heading">
            <h2>{ko.installedPackages}</h2>
            {inventory.state === "ready" && (
              <span>
                {inventory.packages.length}
                {ko.packageCount}
              </span>
            )}
          </div>
          {inventory.state === "ready" && (
            <div className="package-filter-pills" role="group" aria-label={ko.installedPackages}>
              {(
                [
                  { id: "all", label: ko.packageFilterAll, count: inventory.packages.length },
                  { id: "updatable", label: ko.packageFilterUpdatable, count: updatableCount },
                  { id: "latest", label: ko.packageFilterLatest, count: latestCount },
                ] as const
              ).map((chip) => (
                <button
                  key={chip.id}
                  type="button"
                  className={`package-filter-pill${statusFilter === chip.id ? " active" : ""}`}
                  aria-pressed={statusFilter === chip.id}
                  onClick={() => setStatusFilter(chip.id)}
                >
                  <span>{chip.label}</span>
                  <strong>{chip.count}</strong>
                </button>
              ))}
            </div>
          )}
        </div>
        {inventory.state === "pending" ? (
          <PageSkeleton cards={2} kpis={3} />
        ) : inventory.state === "unavailable" ? (
          <Card>
            <PackageEmpty title={ko.packageInventoryUnavailable} />
            <div className="package-retry">
              <Button variant="outline" onClick={onRetry}>
                {ko.retry}
              </Button>
            </div>
          </Card>
        ) : filtered.length ? (
          <div className="package-grid">
            {filtered.map(({ id, name, description, icon: Icon, packages }) => (
              <Card key={id} className="package-card">
                <CardHeader>
                  <span className="package-icon">
                    <Icon size={24} strokeWidth={1.7} aria-hidden="true" />
                  </span>
                  <CardTitle render={<h3 />}>{name}</CardTitle>
                  <p className="empty-copy">{description}</p>
                </CardHeader>
                <CardPanel>
                  <ul className="installed-package-versions">
                    {packages.map((item, pkgIdx) => (
                      <li key={`${item.name}-${item.version}`}>
                        <div>
                          <span>{item.name}</span>
                          <strong>{item.version}</strong>
                          {isPackageLatest(item) ? (
                            <Badge variant="outline">{ko.packageLatestBadge}</Badge>
                          ) : (
                            <Badge variant="info">
                              {ko.packageNewVersionBadge} {item.candidate}
                            </Badge>
                          )}
                        </div>
                        {control && (
                          <PackageActions
                            pkg={item}
                            control={control}
                            extra={
                              id === "docker" ? (
                                <Button
                                  size="sm"
                                  onClick={() => {
                                    if (onOpenContainers) onOpenContainers();
                                    else if (typeof window !== "undefined") window.location.hash = "#/packages/containers";
                                  }}
                                >
                                  <Container size={14} aria-hidden="true" />
                                  {ko.containersTitle}
                                </Button>
                              ) : id === "web-server" && pkgIdx === 0 ? (
                                <Button
                                  size="sm"
                                  onClick={() => {
                                    if (onOpenWebServer) onOpenWebServer();
                                    else if (typeof window !== "undefined") window.location.hash = "#/packages/webserver";
                                  }}
                                >
                                  <Globe size={14} aria-hidden="true" />
                                  웹 서버 설정
                                </Button>
                              ) : undefined
                            }
                          />
                        )}
                      </li>
                    ))}
                  </ul>
                  <Badge variant="success">{ko.installed}</Badge>
                </CardPanel>
              </Card>
            ))}
          </div>
        ) : (
          <Card>
            <PackageEmpty
              title={
                query.trim() ? ko.noPackageResults : ko.noInstalledPackages
              }
              detail={query.trim() ? undefined : ko.noInstalledPackagesDetail}
            />
          </Card>
        )}
      </section>
    </>
  );
}

export function PackagesPage({
  showContainers = false,
  showWebServer = false,
}: {
  showContainers?: boolean;
  showWebServer?: boolean;
}) {
  const manager = usePackageControl();
  const toast = useToast();
  const [containersOpen, setContainersOpen] = useState(showContainers);
  const [webServerOpen, setWebServerOpen] = useState(showWebServer);
  const [webSetupOpen, setWebSetupOpen] = useState(false);

  useEffect(() => {
    setContainersOpen(showContainers);
  }, [showContainers]);
  useEffect(() => {
    setWebServerOpen(showWebServer);
  }, [showWebServer]);
  useEffect(() => {
    if (!manager.refreshFeedback) return;
    if (manager.refreshFeedback.variant === "success") {
      toast.success(manager.refreshFeedback.message);
    } else {
      toast.info(manager.refreshFeedback.message);
    }
  }, [manager.refreshFeedback, toast]);

  function handleContainersOpenChange(open: boolean) {
    setContainersOpen(open);
    if (!open && typeof window !== "undefined" && packageContainersFromHash(window.location.hash)) {
      window.location.hash = "#/packages";
    }
  }
  function handleWebServerOpenChange(open: boolean) {
    setWebServerOpen(open);
    if (!open && typeof window !== "undefined" && packageWebServerFromHash(window.location.hash)) {
      window.location.hash = "#/packages";
    }
  }

  return (
    <>
      <PackageManager
        inventory={{ state: manager.ready, packages: manager.installed }}
        onRetry={manager.refresh}
        control={manager.control}
        jobs={manager.jobs}
        onDeleteJob={manager.removeJob}
        onClearJobs={manager.clearJobs}
        onOpenContainers={() => setContainersOpen(true)}
        onOpenWebServer={() => setWebServerOpen(true)}
        onOpenWebSetup={() => setWebSetupOpen(true)}
        refreshFeedback={manager.refreshFeedback}
        onDismissRefreshFeedback={() => manager.setRefreshFeedback(null)}
      />
      <ContainersDialog
        open={containersOpen}
        onOpenChange={handleContainersOpenChange}
      />
      <WebServerDialog
        open={webServerOpen}
        onOpenChange={handleWebServerOpenChange}
        control={manager.control}
        jobs={manager.jobs}
        onOpenSetupWizard={() => setWebSetupOpen(true)}
      />
      <WebServerSetupDialog
        open={webSetupOpen}
        onOpenChange={setWebSetupOpen}
        installed={manager.installed}
        control={manager.control}
        onOpenSettings={() => setWebServerOpen(true)}
      />
      <AvailableUpdatesDialog
        open={manager.updatesOpen}
        onOpenChange={manager.setUpdatesOpen}
        packages={manager.installed}
        control={manager.control}
      />
      {manager.dialog && (
        <PackageControlDialog
          action={manager.dialog.action}
          pkg={manager.dialog.pkg}
          close={() => manager.setDialog(null)}
          submit={manager.submit}
        />
      )}
    </>
  );
}
