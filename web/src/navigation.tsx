import {
  LayoutDashboard, Package, FolderOpen, Network, Settings, RefreshCw,
  Folder, FolderTree, Files, Users, Globe, Shield, Terminal, Info, Clock, Bell, Container,
  HardDrive, Database, Layers, Server, Usb, Download, Save, Archive, RotateCcw, LifeBuoy, ChevronDown, UserCog,
  type LucideIcon,
} from "lucide-react";
import { useState, useEffect, type RefObject } from "react";
import { brandLogoUrl } from "./brand";
import { ko } from "./messages";

export const pages = {
  dashboard: { label: ko.dashboard, path: "#/dashboard", icon: LayoutDashboard },
  packages: { label: ko.packages, path: "#/packages", icon: Package },
  docker: { label: ko.docker, path: "#/docker", icon: Container },
  "file-manager": { label: ko.fileManager, path: "#/files/manager", icon: FolderTree },
  disks: { label: ko.diskManagement, path: "#/storage/disks", icon: HardDrive },
  volumes: { label: ko.volumeManagement, path: "#/storage/volumes", icon: Database },
  raid: { label: ko.raidManagement, path: "#/storage/raid", icon: Layers },
  shares: { label: ko.shares, path: "#/files/shares", icon: Folder },
  "file-services": { label: ko.fileServices, path: "#/files/services", icon: Files },
  users: { label: ko.users, path: "#/files/users", icon: Users },
  "external-access": { label: ko.externalAccess, path: "#/connectivity/external", icon: Globe },
  network: { label: ko.network, path: "#/connectivity/network", icon: Network },
  security: { label: ko.security, path: "#/connectivity/security", icon: Shield },
  terminal: { label: ko.terminal, path: "#/connectivity/terminal", icon: Terminal },
  "system-info": { label: ko.systemInfo, path: "#/system/info", icon: Info },
  "admin-settings": { label: ko.adminSettings, path: "#/system/admin", icon: UserCog },
  region: { label: ko.region, path: "#/system/region", icon: Clock },
  notifications: { label: ko.notifications, path: "#/system/notifications", icon: Bell },
  "drive-standby": { label: ko.driveStandby, path: "#/system/drive-standby", icon: HardDrive },
  "external-devices": { label: ko.externalDevices, path: "#/system/external-devices", icon: Usb },
  updates: { label: ko.systemUpdate, path: "#/maintenance/updates", icon: Download },
  "settings-backup": { label: ko.settingsBackup, path: "#/maintenance/settings-backup", icon: Save },
  "data-backup": { label: ko.dataBackup, path: "#/maintenance/data-backup", icon: Archive },
  "system-reset": { label: ko.systemReset, path: "#/maintenance/reset", icon: RotateCcw },
  "system-recovery": { label: ko.systemRecovery, path: "#/maintenance/recovery", icon: LifeBuoy },
} as const;
export type Page = keyof typeof pages;

type MenuGroup = { id: string; label: string; icon: LucideIcon; children: Page[] };
const menuGroups: MenuGroup[] = [
  { id: "storage", label: ko.storage, icon: Server, children: ["disks", "volumes", "raid"] },
  { id: "files", label: ko.fileSharing, icon: FolderOpen, children: ["shares", "file-services", "users"] },
  { id: "connectivity", label: ko.connectivity, icon: Network, children: ["external-access", "network", "security", "terminal"] },
  { id: "system", label: ko.system, icon: Settings, children: ["system-info", "admin-settings", "region", "notifications", "drive-standby", "external-devices"] },
  { id: "maintenance", label: ko.updateBackup, icon: RefreshCw, children: ["updates", "data-backup", "settings-backup", "system-reset", "system-recovery"] },
];

export function pageFromHash(hash: string): Page {
  if (hash === "#/settings/system-info" || hash === "#/settings/display") return "system-info";
  return (Object.keys(pages) as Page[]).find((page) => pages[page].path === hash) ?? "dashboard";
}

function groupForPage(page: Page) {
  return menuGroups.find((group) => group.children.includes(page))?.id ?? null;
}

function MenuLink({ page, current, onNavigate, subitem = false }: {
  page: Page; current: Page; onNavigate: () => void; subitem?: boolean;
}) {
  const { icon: Icon, label, path } = pages[page];
  return (
    <a className={`nav-item${subitem ? " nav-subitem" : ""}`} href={path} aria-current={page === current ? "page" : undefined} onClick={onNavigate}>
      <span className="nav-icon"><Icon size={subitem ? 17 : 20} strokeWidth={1.8} aria-hidden="true" /></span>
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
  onHoverChange: (inside: boolean) => void;
  onNavigate: () => void;
}) {
  const [openGroup, setOpenGroup] = useState<string | null>(() => groupForPage(page));
  const activeGroup = groupForPage(page);
  useEffect(() => { setOpenGroup(groupForPage(page)); }, [page]);

  return (
    <aside id="sidebar" className={`sidebar${expanded ? "" : " compact"}`} aria-label={ko.navigation}
      onPointerEnter={(event) => { if (event.pointerType === "mouse") onHoverChange(true); }}
      onPointerLeave={(event) => { if (event.pointerType === "mouse") onHoverChange(false); }}>
      <div className="sidebar-brand">
        <button className="brand" type="button" ref={brandButton} onClick={onToggle} aria-controls="sidebar" aria-expanded={expanded} aria-label={expanded ? ko.collapseSidebar : ko.expandSidebar}>
          <img className="brand-image" src={brandLogoUrl} alt={ko.product} />
        </button>
      </div>
      <nav className="sidebar-navigation" aria-label={ko.navigation}>
        <ul className="menu-list">
          <li><MenuLink page="dashboard" current={page} onNavigate={onNavigate} /></li>
          <li><MenuLink page="packages" current={page} onNavigate={onNavigate} /></li>
          <li><MenuLink page="docker" current={page} onNavigate={onNavigate} /></li>
          <li><MenuLink page="file-manager" current={page} onNavigate={onNavigate} /></li>
          {menuGroups.map((group) => {
            const showChildren = expanded && openGroup === group.id;
            return (
              <li className="menu-group" key={group.id}>
                <button type="button" className="nav-item nav-group" data-active={activeGroup === group.id || undefined}
                  aria-expanded={showChildren} aria-controls={`nav-${group.id}`}
                  onClick={() => {
                    if (!expanded) { onExpand(); setOpenGroup(group.id); }
                    else setOpenGroup(showChildren ? null : group.id);
                  }}>
                  <span className="nav-icon"><group.icon size={20} strokeWidth={1.8} aria-hidden="true" /></span>
                  <span className="nav-label">{group.label}</span>
                  <ChevronDown className="group-chevron" size={15} aria-hidden="true" />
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
    </aside>
  );
}
