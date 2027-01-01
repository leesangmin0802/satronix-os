import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { CommandPalette } from "./command-palette";
import { Dashboard } from "./dashboard";
import { Sidebar, packageContainersFromHash, packageWebServerFromHash, pageFromHash, type Page } from "./navigation";
import { SystemInformation } from "./system-information";
import { SettingsPage } from "./settings-pages";
import { useStorageInventory } from "./storage";
import { useSmart } from "./smart";
import { useServerStatus } from "./server-status";
import { ToastProvider } from "./toast";
import {
  ConsoleAlertsDrawer,
  ConsoleBreadcrumb,
  ConsoleTopbar,
  useGlobalOverview,
} from "./console-shell";
import { ko } from "./messages";
import type { AdminActions } from "./auth";

const narrowQuery = "(max-width: 960px)";
const sidenavStorageKey = "satronix-sidenav-collapsed";

function subscribeToRoute(callback: () => void) {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}
function currentHash(): string {
  return typeof window === "undefined" ? "#/dashboard" : (window.location.hash || "#/dashboard");
}
function subscribeToViewport(callback: () => void) {
  const media = window.matchMedia(narrowQuery);
  media.addEventListener("change", callback);
  return () => media.removeEventListener("change", callback);
}
function isNarrowViewport(): boolean {
  return window.matchMedia(narrowQuery).matches;
}

function readInitialSidenavExpanded(): boolean {
  if (typeof window === "undefined") return true;
  if (window.matchMedia(narrowQuery).matches) return false;
  try {
    return window.localStorage.getItem(sidenavStorageKey) !== "1";
  } catch {
    return true;
  }
}

export function App({ admin, onSessionExpired }: { admin: AdminActions; onSessionExpired: () => void }) {
  const hash = useSyncExternalStore(subscribeToRoute, currentHash, () => "#/dashboard");
  const page: Page = pageFromHash(hash);
  const showContainers = packageContainersFromHash(hash);
  const showWebServer = packageWebServerFromHash(hash);
  const narrow = useSyncExternalStore(subscribeToViewport, isNarrowViewport, () => false);
  const [sidebarExpanded, setSidebarExpanded] = useState<boolean>(readInitialSidenavExpanded);
  const [commandOpen, setCommandOpen] = useState(false);
  const [alertsOpen, setAlertsOpen] = useState(false);

  const { connection, status, samples } = useServerStatus(onSessionExpired);
  const { overview, reload: reloadOverview } = useGlobalOverview(true);
  const storagePage =
    page === "dashboard" || page === "system-info" || page === "disks" || page === "volumes" || page === "raid"
      ? page
      : null;
  const storage = useStorageInventory(storagePage, onSessionExpired);
  const smart = useSmart(true, onSessionExpired);
  const brandButton = useRef<HTMLButtonElement>(null);
  const insecure = typeof window === "undefined" || window.location.protocol === "http:";

  function updateExpanded(next: boolean) {
    setSidebarExpanded(next);
    if (!narrow && typeof window !== "undefined") {
      try {
        window.localStorage.setItem(sidenavStorageKey, next ? "0" : "1");
      } catch {
        // Ignore storage errors.
      }
    }
  }

  function closeSidebarOnMobile() {
    if (narrow && sidebarExpanded) {
      setSidebarExpanded(false);
      window.requestAnimationFrame(() => brandButton.current?.focus({ preventScroll: true }));
    }
  }

  useEffect(() => {
    function onShortcut(event: KeyboardEvent) {
      if (event.key === "Escape" && commandOpen) {
        setCommandOpen(false);
        return;
      }
      const isCmdK = (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k";
      const isCtrlSlash = event.ctrlKey && event.key === "/";
      if (isCmdK || isCtrlSlash) {
        event.preventDefault();
        setCommandOpen((open) => !open);
      }
    }
    window.addEventListener("keydown", onShortcut);
    return () => window.removeEventListener("keydown", onShortcut);
  }, [commandOpen]);

  useEffect(() => {
    if (!narrow || !sidebarExpanded) return;
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key === "Escape") setSidebarExpanded(false);
    }
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [narrow, sidebarExpanded]);

  return (
    <ToastProvider>
      <div className={`layout sx-app-shell${sidebarExpanded ? " sidebar-expanded" : ""}`}>
        {narrow && (
          <button
            className="sidebar-backdrop"
            tabIndex={-1}
            aria-label={ko.collapseSidebar}
            aria-hidden={!sidebarExpanded}
            onClick={() => setSidebarExpanded(false)}
          />
        )}
        <Sidebar
          page={page}
          expanded={sidebarExpanded}
          brandButton={brandButton}
          onToggle={() => updateExpanded(!sidebarExpanded)}
          onExpand={() => updateExpanded(true)}
          onNavigate={closeSidebarOnMobile}
        />
        <div className="sx-main-column">
          <ConsoleTopbar
            page={page}
            sidebarExpanded={sidebarExpanded}
            onToggleSidebar={() => updateExpanded(!sidebarExpanded)}
            onOpenSearch={() => setCommandOpen(true)}
            hostname={status?.hostname}
            connection={connection}
            overview={overview}
            smart={smart}
            alertsOpen={alertsOpen}
            onToggleAlerts={() => setAlertsOpen((v) => !v)}
            admin={admin}
            onSessionExpired={onSessionExpired}
          />
          <main className="workspace sx-rightside-content" inert={narrow && sidebarExpanded}>
            <div className="content" key={page}>
              <ConsoleBreadcrumb page={page} />
              {page === "dashboard" ? (
                <Dashboard
                  insecure={insecure}
                  connection={connection}
                  status={status}
                  samples={samples}
                  storage={storage}
                  smart={smart}
                  overview={overview}
                  onReloadOverview={reloadOverview}
                  onOpenAlertsDrawer={() => setAlertsOpen(true)}
                  onSessionExpired={onSessionExpired}
                />
              ) : page === "system-info" ? (
                <SystemInformation status={status} connection={connection} storage={storage} smart={smart} />
              ) : (
                <SettingsPage
                  page={page}
                  showContainers={showContainers}
                  showWebServer={showWebServer}
                  status={status}
                  connection={connection}
                  admin={admin}
                  storage={storage}
                  smart={smart}
                  onSessionExpired={onSessionExpired}
                />
              )}
            </div>
          </main>
        </div>
        <ConsoleAlertsDrawer
          open={alertsOpen}
          onClose={() => setAlertsOpen(false)}
          connection={connection}
          overview={overview}
          smart={smart}
        />
        <CommandPalette open={commandOpen} onClose={() => setCommandOpen(false)} />
      </div>
    </ToastProvider>
  );
}
