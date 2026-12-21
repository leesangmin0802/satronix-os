import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { brandLogoUrl } from "./brand";
import { ko } from "./messages";

type Page = "dashboard" | "system-info";

type MenuItem = {
  label: string;
  icon: string;
  page?: Page;
};

const routes: Record<Page, string> = {
  dashboard: "#/dashboard",
  "system-info": "#/settings/system-info",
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
  return window.location.hash === routes["system-info"] ? "system-info" : "dashboard";
}

function subscribeToViewport(callback: () => void) {
  const media = window.matchMedia(narrowQuery);
  media.addEventListener("change", callback);
  return () => media.removeEventListener("change", callback);
}

function isNarrowViewport(): boolean {
  return window.matchMedia(narrowQuery).matches;
}

function Brand() {
  return (
    <div className="brand">
      {brandLogoUrl ? (
        <img className="brand-image" src={brandLogoUrl} alt={ko.product} />
      ) : (
        <>
          <span className="brand-mark" aria-hidden="true">M</span>
          <span className="brand-wordmark" aria-label={ko.product}>
            <strong>moa.</strong>
            <small>SERVER OS</small>
          </span>
        </>
      )}
    </div>
  );
}

function Sidebar({ page, open, narrow, onNavigate, onClose }: {
  page: Page;
  open: boolean;
  narrow: boolean;
  onNavigate: () => void;
  onClose: () => void;
}) {
  const closeButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (narrow && open) closeButton.current?.focus();
  }, [narrow, open]);

  return (
    <aside id="sidebar" className="sidebar" hidden={!open} aria-label={ko.navigation}>
      <div className="sidebar-header">
        <Brand />
        {narrow && (
          <button className="sidebar-close" ref={closeButton} onClick={onClose} aria-label={ko.closeSidebar}>×</button>
        )}
      </div>
      <nav aria-label={ko.navigation}>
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
                      aria-current={page === item.page ? "page" : undefined}
                      onClick={onNavigate}
                    >
                      <span className="nav-icon" aria-hidden="true">{item.icon}</span>
                      {item.label}
                    </a>
                  ) : (
                    <span className="nav-item unavailable" aria-disabled="true" title={ko.pendingFeature}>
                      <span className="nav-icon" aria-hidden="true">{item.icon}</span>
                      {item.label}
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

function Metric({ label, unit }: { label: string; unit: string }) {
  return (
    <article className="metric">
      <h3>{label}</h3>
      <div className="metric-value">— <span>{unit}</span></div>
      <div className="metric-track" aria-hidden="true" />
      <p className="metric-detail">{ko.pending}</p>
    </article>
  );
}

export function Dashboard({ insecure }: { insecure: boolean }) {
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
        <Metric label={ko.memory} unit="GB" />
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
              <div className="storage-value">— <span>GB</span></div>
              <p className="storage-detail">{ko.pending}</p>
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
    </>
  );
}

export function SystemSettings() {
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
    <>
      <div className="page-heading">
        <div><h1>{ko.settings}</h1><p>{ko.settingsDescription}</p></div>
      </div>
      <nav className="settings-tabs" aria-label={ko.settings}>
        <a href={routes["system-info"]} aria-current="page">{ko.systemInfo}</a>
      </nav>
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
    </>
  );
}

export function App() {
  const page = useSyncExternalStore<Page>(subscribeToRoute, currentPage, () => "dashboard");
  const narrow = useSyncExternalStore(subscribeToViewport, isNarrowViewport, () => false);
  const [desktopOpen, setDesktopOpen] = useState(true);
  const [mobileOpen, setMobileOpen] = useState(false);
  const menuButton = useRef<HTMLButtonElement>(null);
  const sidebarOpen = narrow ? mobileOpen : desktopOpen;
  const pageTitle = page === "dashboard" ? ko.dashboard : ko.settings;
  const insecure = typeof window === "undefined" || window.location.protocol === "http:";

  function closeMobileSidebar() {
    setMobileOpen(false);
    window.requestAnimationFrame(() => menuButton.current?.focus());
  }

  useEffect(() => {
    if (!narrow || !mobileOpen) return;
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key === "Escape") closeMobileSidebar();
    }
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [narrow, mobileOpen]);

  function toggleSidebar() {
    if (narrow) setMobileOpen((open) => !open);
    else setDesktopOpen((open) => !open);
  }

  return (
    <div className={`layout${sidebarOpen ? " sidebar-open" : ""}`}>
      {narrow && sidebarOpen && (
        <button className="sidebar-backdrop" tabIndex={-1} aria-label={ko.closeSidebar} onClick={closeMobileSidebar} />
      )}
      <Sidebar
        page={page}
        open={sidebarOpen}
        narrow={narrow}
        onNavigate={() => narrow && closeMobileSidebar()}
        onClose={closeMobileSidebar}
      />
      <main className="workspace" inert={narrow && sidebarOpen}>
        <header className="topbar">
          <button
            type="button"
            className="menu-toggle"
            ref={menuButton}
            onClick={toggleSidebar}
            aria-controls="sidebar"
            aria-expanded={sidebarOpen}
            aria-label={sidebarOpen ? ko.closeSidebar : ko.openSidebar}
          >
            <span className="menu-toggle-icon" aria-hidden="true"><span /><span /><span /></span>
          </button>
          <div className="breadcrumbs"><span>{ko.product}</span><span aria-hidden="true">/</span><strong>{pageTitle}</strong></div>
        </header>
        <div className="content">
          {page === "dashboard" ? <Dashboard insecure={insecure} /> : <SystemSettings />}
        </div>
      </main>
    </div>
  );
}
