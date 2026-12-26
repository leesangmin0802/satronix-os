import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { CommandPalette } from "./command-palette";
import { Dashboard } from "./dashboard";
import { ToastProvider } from "./toast";
import { Sidebar, packageContainersFromHash, pageFromHash, type Page } from "./navigation";
import { SystemInformation } from "./system-information";
import { SettingsPage } from "./settings-pages";
import { useStorageInventory } from "./storage";
import { useSmart } from "./smart";
import { useServerStatus } from "./server-status";
import { ko } from "./messages";
import type { AdminActions } from "./auth";

const narrowQuery = "(max-width: 760px)";

function subscribeToRoute(callback: () => void) {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}
function currentHash(): string { return typeof window === "undefined" ? "#/dashboard" : (window.location.hash || "#/dashboard"); }
function subscribeToViewport(callback: () => void) {
  const media = window.matchMedia(narrowQuery);
  media.addEventListener("change", callback);
  return () => media.removeEventListener("change", callback);
}
function isNarrowViewport(): boolean { return window.matchMedia(narrowQuery).matches; }

export function App({ admin, onSessionExpired }: { admin: AdminActions; onSessionExpired: () => void }) {
  const hash = useSyncExternalStore(subscribeToRoute, currentHash, () => "#/dashboard");
  const page: Page = pageFromHash(hash);
  const showContainers = packageContainersFromHash(hash);
  const narrow = useSyncExternalStore(subscribeToViewport, isNarrowViewport, () => false);
  const [pointerInside, setPointerInside] = useState(false);
  const [manualExpanded, setManualExpanded] = useState(false);
  const [commandOpen, setCommandOpen] = useState(false);
  const { connection, status, samples } = useServerStatus(onSessionExpired);
  const storagePage = page === "dashboard" || page === "system-info" || page === "disks" || page === "volumes" || page === "raid" ? page : null;
  const storage = useStorageInventory(storagePage, onSessionExpired);
  const smart = useSmart(page === "dashboard" || page === "disks" || page === "system-info", onSessionExpired);
  const brandButton = useRef<HTMLButtonElement>(null);
  const sidebarExpanded = pointerInside || manualExpanded;
  const insecure = typeof window === "undefined" || window.location.protocol === "http:";

  function closeSidebar() {
    setPointerInside(false);
    setManualExpanded(false);
    window.requestAnimationFrame(() => brandButton.current?.focus({ preventScroll: true }));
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
    if (!sidebarExpanded) return;
    function closeOnEscape(event: KeyboardEvent) { if (event.key === "Escape") closeSidebar(); }
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [sidebarExpanded]);

  function changeHover(inside: boolean) {
    setPointerInside(inside);
    if (!inside) setManualExpanded(false);
  }
  function toggleSidebar() { if (!pointerInside) setManualExpanded((expanded) => !expanded); }

  return (
    <ToastProvider>
    <div className={`layout${sidebarExpanded ? " sidebar-expanded" : ""}`}>
      {narrow && <button className="sidebar-backdrop" tabIndex={-1} aria-label={ko.collapseSidebar} aria-hidden={!sidebarExpanded} onClick={closeSidebar} />}
      <Sidebar page={page} expanded={sidebarExpanded} brandButton={brandButton} onToggle={toggleSidebar} onExpand={() => setManualExpanded(true)} onHoverChange={changeHover}
        onNavigate={() => { if (narrow && manualExpanded && !pointerInside) closeSidebar(); }} />
      <main className="workspace" inert={narrow && sidebarExpanded}>
        <div className="content" key={page}>
          {page === "dashboard" ? <Dashboard insecure={insecure} connection={connection} status={status} samples={samples} storage={storage} smart={smart} onLogout={admin.onLogout} onOpenCommandPalette={() => setCommandOpen(true)} onSessionExpired={onSessionExpired} /> :
            page === "system-info" ? <SystemInformation status={status} connection={connection} storage={storage} smart={smart} /> :
              <SettingsPage page={page} showContainers={showContainers} status={status} connection={connection} admin={admin} storage={storage} smart={smart} onSessionExpired={onSessionExpired} />}
        </div>
      </main>
      <CommandPalette open={commandOpen} onClose={() => setCommandOpen(false)} />
    </div>
    </ToastProvider>
  );
}
