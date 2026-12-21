import { useEffect, useRef, useState, useSyncExternalStore, type RefObject } from "react";
import { brandLogoUrl } from "./brand";
import { capacityUnits, formatCapacity, loadCapacityUnit, saveCapacityUnit, type CapacityUnit } from "./capacity";
import { ko } from "./messages";

type Page = "dashboard" | "system-info" | "display-settings";
type SettingsPage = Exclude<Page, "dashboard">;

type MenuItem = {
  label: string;
  icon: string;
  page?: Page;
};

const routes: Record<Page, string> = {
  dashboard: "#/dashboard",
  "system-info": "#/settings/system-info",
  "display-settings": "#/settings/display",
};

const menuGroups: { label: string; items: MenuItem[] }[] = [
  {
    label: ko.management,
    items: [
      { label: ko.dashboard, icon: "▦", page: "dashboard" },
      { label: ko.storage, icon: "▤" },
      { label: ko.shares, icon: "▱" },
      { label: ko.users, icon: "♙" },
      { label: ko.files, icon: "▣" },
      { label: ko.docker, icon: "▧" },
    ],
  },
  {
    label: ko.system,
    items: [
      { label: ko.networkSecurity, icon: "⌘" },
      { label: ko.backup, icon: "↻" },
      { label: ko.settings, icon: "⚙", page: "system-info" },
    ],
  },
];

const narrowQuery = "(max-width: 760px)";

function subscribeToRoute(callback: () => void) {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}

function currentPage(): Page {
  const hash = window.location.hash;
  if (hash === routes["display-settings"]) return "display-settings";
  if (hash === routes["system-info"]) return "system-info";
  return "dashboard";
}

function subscribeToViewport(callback: () => void) {
  const media = window.matchMedia(narrowQuery);
  media.addEventListener("change", callback);
  return () => media.removeEventListener("change", callback);
}

function isNarrowViewport(): boolean {
  return window.matchMedia(narrowQuery).matches;
}

function Sidebar({ page, expanded, brandButton, onToggle, onHoverChange, onNavigate }: {
  page: Page;
  expanded: boolean;
  brandButton: RefObject<HTMLButtonElement | null>;
  onToggle: () => void;
  onHoverChange: (inside: boolean) => void;
  onNavigate: () => void;
}) {
  const activePage = page === "display-settings" ? "system-info" : page;

  return (
    <aside
      id="sidebar"
      className={`sidebar${expanded ? "" : " compact"}`}
      aria-label={ko.navigation}
      onPointerEnter={(event) => { if (event.pointerType === "mouse") onHoverChange(true); }}
      onPointerLeave={(event) => { if (event.pointerType === "mouse") onHoverChange(false); }}
    >
      <div className="sidebar-brand">
        <button
          type="button"
          className="brand"
          ref={brandButton}
          onClick={onToggle}
          aria-controls="sidebar"
          aria-expanded={expanded}
          aria-label={expanded ? ko.closeSidebar : ko.openSidebar}
        >
          <img className="brand-image" src={brandLogoUrl} alt={ko.product} />
        </button>
      </div>
      <nav className="sidebar-navigation" aria-label={ko.navigation}>
        {menuGroups.map((group) => (
          <div className="menu-group" key={group.label}>
            <p className="menu-group-label">{group.label}</p>
            <ul className="menu-list">
              {group.items.map((item) => (
                <li key={item.label}>
                  {item.page ? (
                    <a
                      className="nav-item"
                      href={routes[item.page]}
                      aria-current={activePage === item.page ? "page" : undefined}
                      onClick={onNavigate}
                    >
                      <span className="nav-icon" aria-hidden="true">{item.icon}</span>
                      <span className="nav-label">{item.label}</span>
                    </a>
                  ) : (
                    <span className="nav-item unavailable" aria-disabled="true">
                      <span className="nav-icon" aria-hidden="true">{item.icon}</span>
                      <span className="nav-label">{item.label}</span>
                    </span>
                  )}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </nav>
    </aside>
  );
}

function Metric({ label, unit, value = "—" }: { label: string; unit: string; value?: string }) {
  return (
    <article className="metric">
      <h3>{label}</h3>
      <div className="metric-value">{value} <span>{unit}</span></div>
      <div className="metric-track" aria-hidden="true" />
      {value === "—" && <p className="metric-detail">{ko.pending}</p>}
    </article>
  );
}

export function Dashboard({ insecure, capacityUnit, memoryBytes = null, storageBytes = null }: {
  insecure: boolean;
  capacityUnit: CapacityUnit;
  memoryBytes?: number | null;
  storageBytes?: number | null;
}) {
  const storageValue = formatCapacity(storageBytes, capacityUnit);
  const services = [
    { name: ko.smb, icon: "▤" },
    { name: ko.docker, icon: "▧" },
    { name: ko.webFiles, icon: "▱" },
    { name: ko.dataBackup, icon: "↻" },
  ];

  return (
    <>
      <div className="page-heading">
        <div>
          <h1>{ko.dashboard}</h1>
          <p>{ko.dashboardDescription}</p>
        </div>
        <span className="status-pill"><span className="status-dot" />{ko.connectionPending}</span>
      </div>
      {insecure && (
        <div className="notice">
          <strong>{ko.httpTitle}</strong>
          <span>{ko.httpWarning}</span>
        </div>
      )}
      <section className="metrics" aria-label={ko.resources}>
        <Metric label={ko.cpu} unit="%" />
        <Metric label={ko.memory} unit={capacityUnit} value={formatCapacity(memoryBytes, capacityUnit)} />
        <Metric label={ko.networkRx} unit="KB/s" />
        <Metric label={ko.networkTx} unit="KB/s" />
      </section>
      <div className="overview">
        <section className="panel" aria-labelledby="storage-heading">
          <div className="panel-heading"><h2 id="storage-heading">{ko.storage}</h2></div>
          <div className="storage-summary">
            <div className="storage-ring" aria-hidden="true"><span>—</span></div>
            <div>
              <p className="storage-label">{ko.storageSpace}</p>
              <div className="storage-value">{storageValue} <span>{capacityUnit}</span></div>
              {storageValue === "—" && <p className="storage-detail">{ko.pending}</p>}
            </div>
          </div>
          <p className="empty-message">{ko.diskPending}</p>
        </section>
        <section className="panel" aria-labelledby="services-heading">
          <div className="panel-heading"><h2 id="services-heading">{ko.services}</h2></div>
          <ul className="service-list">
            {services.map((service) => (
              <li className="service" key={service.name}>
                <span className="service-name"><span className="service-icon" aria-hidden="true">{service.icon}</span>{service.name}</span>
                <span className="service-status"><span className="status-dot" />{ko.pending}</span>
              </li>
            ))}
          </ul>
        </section>
      </div>
      <section className="panel notifications" aria-labelledby="notifications-heading">
        <div className="panel-heading"><h2 id="notifications-heading">{ko.notifications}</h2></div>
        <p className="notifications-empty">{ko.notificationsPending}</p>
      </section>
    </>
  );
}

function SystemInformation() {
  const information = [
    { label: ko.connection, value: ko.pending },
    { label: ko.hostname, value: ko.pending },
    { label: ko.os, value: ko.pending },
    { label: ko.architecture, value: ko.pending },
    { label: ko.ipAddress, value: ko.pending },
    { label: ko.uptime, value: ko.pending },
    { label: ko.targetPlatform, value: "Debian 13 · amd64 / arm64" },
  ];

  return (
    <section className="panel system-panel" aria-labelledby="system-info-heading">
      <div className="panel-heading"><h2 id="system-info-heading">{ko.systemInfo}</h2></div>
      <p className="system-note">{ko.systemInfoDescription}</p>
      <dl className="system-information">
        {information.map(({ label, value }) => (
          <div className="info-row" key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

export function SystemSettings({ page, capacityUnit, onCapacityUnitChange }: {
  page: SettingsPage;
  capacityUnit: CapacityUnit;
  onCapacityUnitChange: (unit: CapacityUnit) => void;
}) {
  return (
    <>
      <div className="page-heading">
        <div><h1>{ko.settings}</h1><p>{ko.settingsDescription}</p></div>
      </div>
      <nav className="settings-tabs" aria-label={ko.settings}>
        <a href={routes["system-info"]} aria-current={page === "system-info" ? "page" : undefined}>{ko.systemInfo}</a>
        <a href={routes["display-settings"]} aria-current={page === "display-settings" ? "page" : undefined}>{ko.displaySettings}</a>
      </nav>
      {page === "system-info" ? (
        <SystemInformation />
      ) : (
        <section className="panel system-panel" aria-labelledby="display-settings-heading">
          <div className="panel-heading"><h2 id="display-settings-heading">{ko.displaySettings}</h2></div>
          <fieldset className="unit-setting" aria-describedby="capacity-unit-description">
            <legend>{ko.capacityUnit}</legend>
            <p className="system-note" id="capacity-unit-description">{ko.capacityUnitDescription}</p>
            <div className="unit-options">
              {capacityUnits.map((unit) => (
                <label className="unit-option" key={unit}>
                  <input type="radio" name="capacity-unit" value={unit} checked={capacityUnit === unit} onChange={() => onCapacityUnitChange(unit)} />
                  <span>{unit}</span>
                </label>
              ))}
            </div>
          </fieldset>
        </section>
      )}
    </>
  );
}

export function App() {
  const page = useSyncExternalStore<Page>(subscribeToRoute, currentPage, () => "dashboard");
  const narrow = useSyncExternalStore(subscribeToViewport, isNarrowViewport, () => false);
  const [pointerInside, setPointerInside] = useState(false);
  const [manualExpanded, setManualExpanded] = useState(false);
  const [capacityUnit, setCapacityUnit] = useState(loadCapacityUnit);
  const brandButton = useRef<HTMLButtonElement>(null);
  const sidebarExpanded = pointerInside || manualExpanded;
  const insecure = typeof window === "undefined" || window.location.protocol === "http:";

  function closeSidebar() {
    setPointerInside(false);
    setManualExpanded(false);
    window.requestAnimationFrame(() => brandButton.current?.focus({ preventScroll: true }));
  }

  useEffect(() => {
    if (!sidebarExpanded) return;
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key === "Escape") closeSidebar();
    }
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [sidebarExpanded]);

  function changeHover(inside: boolean) {
    setPointerInside(inside);
    if (!inside) setManualExpanded(false);
  }

  function toggleSidebar() {
    if (!pointerInside) setManualExpanded((expanded) => !expanded);
  }

  function changeCapacityUnit(unit: CapacityUnit) {
    setCapacityUnit(unit);
    saveCapacityUnit(unit);
  }

  return (
    <div className={`layout${sidebarExpanded ? " sidebar-expanded" : ""}`}>
      {narrow && (
        <button className="sidebar-backdrop" tabIndex={-1} aria-label={ko.closeSidebar} aria-hidden={!sidebarExpanded} onClick={closeSidebar} />
      )}
      <Sidebar
        page={page}
        expanded={sidebarExpanded}
        brandButton={brandButton}
        onToggle={toggleSidebar}
        onHoverChange={changeHover}
        onNavigate={() => { if (narrow && manualExpanded && !pointerInside) closeSidebar(); }}
      />
      <main className="workspace" inert={narrow && sidebarExpanded}>
        <div className="content" key={page}>
          {page === "dashboard" ? (
            <Dashboard insecure={insecure} capacityUnit={capacityUnit} />
          ) : (
            <SystemSettings page={page} capacityUnit={capacityUnit} onCapacityUnitChange={changeCapacityUnit} />
          )}
        </div>
      </main>
    </div>
  );
}
