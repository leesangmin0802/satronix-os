import {
  LayoutDashboard, Package, FolderOpen, Network, Settings, Archive,
  Folder, FolderTree, Files, Users, Shield, Terminal, Info, Clock,
  HardDrive, Database, Layers, Server, Usb, Download, Save, RotateCcw, ChevronRight, ScrollText,
  type LucideIcon,
} from "lucide-react";
import { useState, useEffect, type RefObject } from "react";
import { brandLogoUrl } from "./brand";
import { ko } from "./messages";

export const pages = {
  dashboard: { label: ko.dashboard, path: "#/dashboard", icon: LayoutDashboard },
  packages: { label: ko.packages, path: "#/packages", icon: Package },
  "file-manager": { label: ko.fileManager, path: "#/files/manager", icon: FolderTree },
  disks: { label: ko.diskManagement, path: "#/storage/disks", icon: HardDrive },
  volumes: { label: ko.volumeManagement, path: "#/storage/volumes", icon: Database },
  raid: { label: ko.raidManagement, path: "#/storage/raid", icon: Layers },
  "external-devices": { label: ko.externalDevices, path: "#/system/external-devices", icon: Usb },
  shares: { label: ko.shares, path: "#/files/shares", icon: Folder },
  "file-services": { label: ko.fileServices, path: "#/files/services", icon: Files },
  users: { label: ko.users, path: "#/files/users", icon: Users },
  network: { label: ko.network, path: "#/connectivity/network", icon: Network },
  security: { label: ko.security, path: "#/connectivity/security", icon: Shield },
  terminal: { label: ko.terminal, path: "#/connectivity/terminal", icon: Terminal },
  "data-backup": { label: ko.dataBackup, path: "#/maintenance/data-backup", icon: Archive },
  "settings-backup": { label: ko.settingsBackup, path: "#/maintenance/settings-backup", icon: Save },
  "system-info": { label: ko.systemInfo, path: "#/system/info", icon: Info },
  logs: { label: ko.logCenter, path: "#/system/logs", icon: ScrollText },
  region: { label: ko.region, path: "#/system/region", icon: Clock },
  updates: { label: ko.systemUpdate, path: "#/maintenance/updates", icon: Download },
  "system-reset": { label: ko.systemReset, path: "#/maintenance/reset", icon: RotateCcw },
} as const;
export type Page = keyof typeof pages;

export type MenuGroup = { id: string; label: string; icon: LucideIcon; children: Page[] };
export const menuGroups: MenuGroup[] = [
  { id: "storage", label: ko.storage, icon: Server, children: ["disks", "volumes", "raid", "external-devices"] },
  { id: "files", label: ko.fileSharing, icon: FolderOpen, children: ["shares", "file-services", "users"] },
  { id: "connectivity", label: ko.connectivity, icon: Network, children: ["network", "security", "terminal"] },
  { id: "backup", label: ko.updateBackup, icon: Archive, children: ["data-backup", "settings-backup"] },
  { id: "system", label: ko.system, icon: Settings, children: ["system-info", "logs", "region", "updates", "system-reset"] },
];

export function pageFromHash(hash: string): Page {
  if (hash === "#/docker" || hash === "#/packages/docker" || hash === "#/packages/containers" || hash === "#/packages/webserver") return "packages";
  if (hash === "#/system/admin") return "users";
  if (hash === "#/settings/system-info" || hash === "#/settings/display") return "system-info";
  if (hash === "#/connectivity/external") return "security";
  if (hash === "#/system/notifications") return "dashboard";
  if (hash === "#/system/drive-standby") return "disks";
  if (hash === "#/maintenance/recovery") return "settings-backup";
  return (Object.keys(pages) as Page[]).find((page) => pages[page].path === hash) ?? "dashboard";
}

export function packageContainersFromHash(hash: string): boolean {
  return hash === "#/docker" || hash === "#/packages/docker" || hash === "#/packages/containers";
}

export function packageWebServerFromHash(hash: string): boolean {
  return hash === "#/packages/webserver";
}

export function groupForPage(page: Page) {
  return menuGroups.find((group) => group.children.includes(page))?.id ?? null;
}

export function groupLabelForPage(page: Page): string | null {
  return menuGroups.find((group) => group.children.includes(page))?.label ?? null;
}

function MenuLink({ page, current, onNavigate, subitem = false }: {
  page: Page; current: Page; onNavigate: () => void; subitem?: boolean;
}) {
  const { icon: Icon, label, path } = pages[page];
  const isActive = page === current;
  return (
    <a
      className={`nav-item${subitem ? " nav-subitem" : ""}${isActive ? " highlighted" : ""}`}
      href={path}
      aria-current={isActive ? "page" : undefined}
      onClick={onNavigate}
    >
      {!subitem && <span className="nav-icon"><Icon size={18} strokeWidth={1.85} aria-hidden="true" /></span>}
      <span className="nav-label">{label}</span>
    </a>
  );
}

export function Sidebar({ page, expanded, brandButton, onToggle, onExpand, onHoverChange, onNavigate }: {
  page: Page;
  expanded: boolean;
  brandButton: RefObject<HTMLButtonElement | null>;
  onToggle: () => void;
  onExpand: () => void;
  onHoverChange?: (inside: boolean) => void;
  onNavigate: () => void;
}) {
  const [openGroup, setOpenGroup] = useState<string | null>(() => groupForPage(page));
  const activeGroup = groupForPage(page);
  useEffect(() => {
    const next = groupForPage(page);
    if (next) setOpenGroup(next);
  }, [page]);

  return (
    <aside
      id="sidebar"
      className={`sidebar${expanded ? "" : " compact"}`}
      aria-label={ko.navigation}
      onPointerEnter={onHoverChange ? (event) => { if (event.pointerType === "mouse") onHoverChange(true); } : undefined}
      onPointerLeave={onHoverChange ? (event) => { if (event.pointerType === "mouse") onHoverChange(false); } : undefined}
    >
      <div className="sidebar-brand">
        <button
          className="brand"
          type="button"
          ref={brandButton}
          onClick={onToggle}
          aria-controls="sidebar"
          aria-expanded={expanded}
          aria-label={expanded ? ko.collapseSidebar : ko.expandSidebar}
        >
          <img className="brand-image" src={brandLogoUrl} alt={ko.product} />
          <span className="sx-brand-title" aria-hidden="true">
            <strong>SatronixOS</strong>
          </span>
        </button>
      </div>
      <div className="sx-sidenav-scroller">
        <nav className="sidebar-navigation" aria-label={ko.navigation}>
          <ul className="menu-list">
            <li className="sx-nav-section-label" aria-hidden="true">기본 메뉴</li>
            <li className="sidebar-list-item"><MenuLink page="dashboard" current={page} onNavigate={onNavigate} /></li>
            <li className="sidebar-list-item"><MenuLink page="file-manager" current={page} onNavigate={onNavigate} /></li>
            <li className="sidebar-list-item"><MenuLink page="packages" current={page} onNavigate={onNavigate} /></li>
            <li className="sx-nav-divider" aria-hidden="true" />
            <li className="sx-nav-section-label" aria-hidden="true">서버 관리</li>
            {menuGroups.map((group) => {
              const showChildren = expanded && openGroup === group.id;
              const isGroupActive = activeGroup === group.id;
              return (
                <li className="menu-group sidebar-list-item" key={group.id}>
                  <button
                    type="button"
                    className={`nav-item nav-group${isGroupActive ? " highlighted" : ""}`}
                    data-active={isGroupActive || undefined}
                    aria-expanded={showChildren}
                    aria-controls={`nav-${group.id}`}
                    onClick={() => {
                      if (!expanded) { onExpand(); setOpenGroup(group.id); }
                      else setOpenGroup(showChildren ? null : group.id);
                    }}
                  >
                    <span className="nav-icon"><group.icon size={18} strokeWidth={1.85} aria-hidden="true" /></span>
                    <span className="nav-label">{group.label}</span>
                    <ChevronRight className={`group-chevron${showChildren ? " rotated" : ""}`} size={14} aria-hidden="true" />
                  </button>
                  <div className={`nav-children${showChildren ? " open" : ""}`} id={`nav-${group.id}`} inert={!showChildren} aria-hidden={!showChildren}>
                    <ul className="nav-children-list">
                      {group.children.map((child) => <li key={child}><MenuLink page={child} current={page} onNavigate={onNavigate} subitem /></li>)}
                    </ul>
                  </div>
                </li>
              );
            })}
          </ul>
        </nav>
        <div className="sx-sidenav-meta" aria-hidden={!expanded}>
          <small>SatronixOS 0.2.0-dev · GPL-3.0</small>
        </div>
      </div>
    </aside>
  );
}
