import type { ReactNode } from "react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { FileManagerPage } from "./file-manager";
import { BackupPage } from "./backup";
import { DockerPage } from "./docker";
import { SharingPage } from "./sharing";
import { InfoCard, InfoRows } from "./system-information";
import { NetworkPage } from "./network";
import { SecurityPage } from "./security";
import { ExternalDevicesPage, SSHManagementPage, TimeRegionPage } from "./system-admin";
import { pages, type Page } from "./navigation";
import { ko } from "./messages";
import { PackagesPage } from "./packages";
import { StoragePage, type StorageView, type StoragePageName } from "./storage";
import type { SmartView } from "./smart";
import { LogoutButton, PasswordForm, type AdminActions } from "./auth";
import type { ServerStatus, ConnectionState } from "./server-status";

type SettingsPage = Exclude<Page, "dashboard" | "system-info">;
const descriptions: Record<Exclude<SettingsPage, "packages" | "docker" | "file-manager" | "data-backup" | StoragePageName>, string> = {
  shares: ko.shareDescription,
  "file-services": ko.fileServiceDescription,
  users: ko.usersDescription,
  network: ko.networkDescription,
  security: ko.securityDescription,
  terminal: ko.terminalDescription,
  "admin-settings": ko.adminDescription,
  region: ko.regionDescription,
  "external-devices": ko.externalDevicesDescription,
  updates: ko.updateDescription,
  "settings-backup": ko.settingsBackupDescription,
  "system-reset": ko.resetDescription,
};

function PendingSettings({ title, labels, actions = [] }: { title: string; labels: string[]; actions?: string[] }) {
  return <InfoCard title={title}><InfoRows rows={labels.map((label) => ({ label, value: ko.pendingData }))} />{actions.length > 0 && <div className="action-row">{actions.map((action) => <Button key={action} variant="outline" disabled>{action}</Button>)}</div>}<p className="empty-copy">{ko.featurePending}</p></InfoCard>;
}

function AdminSettings({ session, onPasswordChange, onLogout }: AdminActions) {
  return <div className="info-grid">
    <InfoCard title={ko.adminAccount}><InfoRows rows={[
      { label: ko.loginId, value: session.username ?? ko.unavailable },
      { label: ko.accountType, value: ko.administrator },
      { label: ko.accessScope, value: ko.webManagement },
      { label: ko.authenticationStatus, value: <Badge variant="success">{ko.authenticated}</Badge> },
    ]} /><div className="action-row"><LogoutButton onLogout={onLogout} /></div></InfoCard>
    <InfoCard title={ko.changePassword}><PasswordForm onPasswordChange={onPasswordChange} /></InfoCard>
    <InfoCard title={ko.loginSecurity}><InfoRows rows={[
      { label: ko.firstLoginPasswordChange, value: <Badge variant="success">{ko.completed}</Badge> },
      { label: ko.failedLoginProtection, value: ko.loginProtectionPolicy },
      { label: ko.sessionPolicy, value: ko.sessionPolicyValue },
    ]} /></InfoCard>
  </div>;
}

export function SettingsPage({ page, status, connection: _connection, admin, storage, smart, onSessionExpired }: { page: SettingsPage; status: ServerStatus | null; connection: ConnectionState; admin: AdminActions; storage: StorageView; smart?: SmartView; onSessionExpired?: () => void }) {
  if (page === "packages") return <PackagesPage />;
  if (page === "docker") return <DockerPage />;
  if (page === "file-manager") return <FileManagerPage />;
  if (page === "data-backup") return <BackupPage />;
  if (page === "disks" || page === "volumes" || page === "raid") return <StoragePage page={page} storage={storage} smart={smart} />;
  let content: ReactNode;
  switch (page) {
    case "shares": case "file-services": case "users": content = <SharingPage page={page} />; break;
    case "network": content = <NetworkPage status={status} onSessionExpired={onSessionExpired} />; break;
    case "security": content = <SecurityPage onSessionExpired={onSessionExpired} />; break;
    case "terminal": content = <SSHManagementPage onSessionExpired={onSessionExpired} />; break;
    case "admin-settings": content = <AdminSettings {...admin} />; break;
    case "region": content = <TimeRegionPage onSessionExpired={onSessionExpired} />; break;
    case "external-devices": content = <ExternalDevicesPage onSessionExpired={onSessionExpired} />; break;
    case "updates": content = <PendingSettings title={ko.systemUpdate} labels={[ko.osVersion, ko.autoUpdate, ko.availableUpdate]} actions={[ko.checkUpdates]} />; break;
    case "settings-backup": content = <PendingSettings title={ko.settingsBackup} labels={[ko.status]} actions={[ko.exportSettings, ko.restoreSettings]} />; break;
    case "system-reset": content = <PendingSettings title={ko.systemReset} labels={[ko.status]} actions={[ko.reset]} />; break;
  }
  return <><div className="page-heading"><div><h1>{pages[page].label}</h1><p>{descriptions[page]}</p></div></div><div className="info-stack">{content}</div></>;
}
