import type { ReactNode } from "react";
import { SectionNav } from "./section-nav";
import { FileManagerPage } from "./file-manager";
import { BackupPage } from "./backup";
import { SharingPage } from "./sharing";
import { NetworkPage } from "./network";
import { SecurityPage } from "./security";
import { ExternalDevicesPage, SSHManagementPage, TimeRegionPage } from "./system-admin";
import { SystemUpdatesPage } from "./updates";
import { SettingsBackupPage, SystemResetPage } from "./config-backup";
import { LogCenterPage } from "./logs";
import { pages, type Page } from "./navigation";
import { ko } from "./messages";
import { PackagesPage } from "./packages";
import { StoragePage, type StorageView, type StoragePageName } from "./storage";
import type { SmartView } from "./smart";
import type { AdminActions } from "./auth";
import type { ServerStatus, ConnectionState } from "./server-status";

type SettingsPageName = Exclude<Page, "dashboard" | "system-info">;
const descriptions: Record<Exclude<SettingsPageName, "packages" | "file-manager" | "data-backup" | StoragePageName>, string> = {
  shares: ko.shareDescription,
  "file-services": ko.fileServiceDescription,
  users: ko.usersDescription,
  network: ko.networkDescription,
  security: ko.securityDescription,
  terminal: ko.terminalDescription,
  logs: ko.logCenterDescription,
  region: ko.regionDescription,
  "external-devices": ko.externalDevicesDescription,
  updates: ko.updateDescription,
  "settings-backup": ko.settingsBackupDescription,
  "system-reset": ko.resetDescription,
};

const narrowPages = new Set<SettingsPageName>();

export function SettingsPage({
  page,
  showContainers = false,
  showWebServer = false,
  status,
  connection: _connection,
  admin,
  storage,
  smart,
  onSessionExpired,
}: {
  page: SettingsPageName;
  showContainers?: boolean;
  showWebServer?: boolean;
  status: ServerStatus | null;
  connection: ConnectionState;
  admin: AdminActions;
  storage: StorageView;
  smart?: SmartView;
  onSessionExpired?: () => void;
}) {
  if (page === "packages") return <PackagesPage showContainers={showContainers} showWebServer={showWebServer} />;
  if (page === "file-manager") return <FileManagerPage />;
  if (page === "data-backup") return <BackupPage />;
  if (page === "disks" || page === "volumes" || page === "raid") return <StoragePage page={page} storage={storage} smart={smart} />;
  let content: ReactNode;
  switch (page) {
    case "shares": case "file-services": case "users": content = <SharingPage page={page} admin={admin} />; break;
    case "network": content = <NetworkPage status={status} onSessionExpired={onSessionExpired} />; break;
    case "security": content = <SecurityPage onSessionExpired={onSessionExpired} />; break;
    case "terminal": content = <SSHManagementPage serverIp={status?.ipAddresses?.[0]} onSessionExpired={onSessionExpired} />; break;
    case "logs": content = <LogCenterPage onSessionExpired={onSessionExpired} />; break;
    case "region": content = <TimeRegionPage onSessionExpired={onSessionExpired} />; break;
    case "external-devices": content = <ExternalDevicesPage onSessionExpired={onSessionExpired} />; break;
    case "updates": content = <SystemUpdatesPage onSessionExpired={onSessionExpired} />; break;
    case "settings-backup": content = <SettingsBackupPage onSessionExpired={onSessionExpired} />; break;
    case "system-reset": content = <SystemResetPage status={status} onSessionExpired={onSessionExpired} />; break;
  }
  const narrowClass = narrowPages.has(page) ? " settings-narrow" : "";
  return (
    <>
      <div className="page-heading">
        <div>
          <h1>{pages[page].label}</h1>
          <p>{descriptions[page]}</p>
        </div>
      </div>
      <SectionNav page={page} />
      <div className={`info-stack${narrowClass}`}>{content}</div>
    </>
  );
}
