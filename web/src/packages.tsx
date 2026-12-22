import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
} from "./components/ui/empty";
import { Input } from "./components/ui/input";
import { useState, type ChangeEvent } from "react";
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
  FileArchive,
  Globe,
  Package,
  Play,
  Plus,
  Search,
  X,
} from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { ko } from "./messages";
import {
  PackageActions,
  RepositorySearch,
  ExternalInstall,
  PackageControlDialog,
  PackageJobs,
  PackageRefresh,
  isPackageLatest,
  usePackageControl,
  type PackageControl,
  type ManagedPackage,
} from "./package-controls";

const catalog = [
  {
    id: "docker",
    name: ko.docker,
    description: ko.defaultDockerDescription,
    icon: Package,
    keywords: "docker-ce docker.io 컨테이너",
    included: true,
  },
  {
    id: "plex",
    name: ko.plex,
    description: ko.plexDescription,
    icon: Play,
    keywords: "plexmediaserver 미디어",
    included: false,
  },
  {
    id: "java",
    name: ko.java,
    description: ko.javaDescription,
    icon: Coffee,
    keywords: "jdk jre openjdk 자바",
    included: false,
  },
  {
    id: "php",
    name: ko.php,
    description: ko.phpDescription,
    icon: Code,
    keywords: "php-cli php-fpm",
    included: false,
  },
  {
    id: "web-server",
    name: ko.webServer,
    description: ko.webServerDescription,
    icon: Globe,
    keywords: "nginx apache caddy lighttpd 웹 서버",
    included: false,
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
}: {
  installed: InstalledPackage[];
}) {
  const [query, setQuery] = useState("");
  const results = catalog.filter((item) =>
    matches(query, item.name, item.description, item.keywords),
  );
  return (
    <div className="package-catalog">
      <SearchField label={ko.searchCatalog} value={query} onChange={setQuery} />
      {results.length ? (
        <ul className="catalog-list">
          {results.map(({ id, name, description, icon: Icon, included }) => {
            const isInstalled = installed.some(
              (item) => item.application === id,
            );
            return (
              <li key={id} className="catalog-item">
                <span className="package-icon">
                  <Icon size={22} strokeWidth={1.7} aria-hidden="true" />
                </span>
                <div className="catalog-description">
                  <div className="catalog-name">
                    <strong>{name}</strong>
                    {included && (
                      <Badge variant="outline">{ko.includedPackage}</Badge>
                    )}
                  </div>
                  <p>{description}</p>
                </div>
                {isInstalled ? (
                  <Badge variant="success">{ko.installed}</Badge>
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
}: {
  installed: InstalledPackage[];
  control?: PackageControl;
}) {
  return (
    <Dialog>
      <DialogTrigger render={<Button size="lg" />}>
        <Plus size={17} />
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
        <Tabs defaultValue="catalog" className="package-dialog-tabs">
          <TabsList variant="underline" aria-label={ko.addPackage}>
            <TabsTab value="catalog">{ko.packageCatalog}</TabsTab>
            <TabsTab value="external">{ko.installExternalPackage}</TabsTab>
          </TabsList>
          <TabsPanel value="catalog" className="package-dialog-panel">
            {control ? (
              <RepositorySearch control={control} />
            ) : (
              <PackageCatalog installed={installed} />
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
}: {
  inventory: Inventory;
  onRetry: () => void;
  control?: PackageControl;
}) {
  const [query, setQuery] = useState("");
  const installedApps: {
    id: string;
    name: string;
    description: string;
    icon: typeof Package;
    keywords: string;
    included: boolean;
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
      included: false,
      packages: otherPackages,
    });
  const filtered = installedApps.filter((item) =>
    matches(
      query,
      item.name,
      item.description,
      item.keywords,
      ...item.packages.flatMap(({ name, version }) => [name, version]),
    ),
  );
  return (
    <>
      <div className="page-heading package-page-heading">
        <div>
          <h1>{ko.packages}</h1>
          <p>{ko.packageDescription}</p>
        </div>
        <div className="package-toolbar">
          <SearchField
            label={ko.searchInstalledPackages}
            value={query}
            onChange={setQuery}
          />
          {control && <PackageRefresh control={control} />}
          <AddPackageDialog installed={inventory.packages} control={control} />
        </div>
      </div>
      <section aria-label={ko.installedPackages}>
        <div className="package-list-heading">
          <h2>{ko.installedPackages}</h2>
          {inventory.state === "ready" && (
            <span>
              {inventory.packages.length}
              {ko.packageCount}
            </span>
          )}
        </div>
        {inventory.state === "pending" ? (
          <Card>
            <PackageEmpty title={ko.loadingPackages} />
          </Card>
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
                    {packages.map((item) => (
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
                          <PackageActions pkg={item} control={control} />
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

export function PackagesPage() {
  const manager = usePackageControl();
  return (
    <>
      <PackageManager
        inventory={{ state: manager.ready, packages: manager.installed }}
        onRetry={manager.refresh}
        control={manager.control}
      />
      <PackageJobs jobs={manager.jobs} />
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
