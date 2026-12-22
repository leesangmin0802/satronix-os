import type { ReactNode } from "react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { FileManagerPage } from "./file-manager";
import { BackupPage } from "./backup";
import { DockerPage } from "./docker";
import { SharingPage } from "./sharing";
import { InfoCard, InfoRows, EmptyTable } from "./system-information";
import { NetworkPage } from "./network";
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
  "external-access": ko.externalDescription,
  network: ko.networkDescription,
  security: ko.securityDescription,
  terminal: ko.terminalDescription,
  "admin-settings": ko.adminDescription,
  region: ko.regionDescription,
  notifications: ko.notificationDescription,
  "drive-standby": ko.driveStandbyDescription,
  "external-devices": ko.externalDevicesDescription,
  updates: ko.updateDescription,
  "settings-backup": ko.settingsBackupDescription,
  "system-reset": ko.resetDescription,
  "system-recovery": ko.recoveryDescription,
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

export function SettingsPage({ page, status, connection, admin, storage, smart, onSessionExpired }: { page: SettingsPage; status: ServerStatus | null; connection: ConnectionState; admin: AdminActions; storage: StorageView; smart?: SmartView; onSessionExpired?: () => void }) {
  if (page === "packages") return <PackagesPage />;
  if (page === "docker") return <DockerPage />;
  if (page === "file-manager") return <FileManagerPage />;
  if (page === "data-backup") return <BackupPage />;
  if (page === "disks" || page === "volumes" || page === "raid") return <StoragePage page={page} storage={storage} smart={smart} />;
  let content: ReactNode;
  switch (page) {
    case "shares": case "file-services": case "users": content = <SharingPage page={page} />; break;
    case "external-access": content = <PendingSettings title={ko.externalConnection} labels={[ko.connection, ko.externalAccess]} actions={[ko.configure]} />; break;
    case "network": content = <NetworkPage status={status} onSessionExpired={onSessionExpired} />; break;
    case "security": content = <PendingSettings title={ko.security} labels={[ko.firewall, ko.https]} actions={[ko.configure]} />; break;
    case "terminal": content = <PendingSettings title={ko.terminal} labels={[ko.sshService, ko.sshPort, ko.terminalSession]} actions={[ko.configure]} />; break;
    case "admin-settings": content = <AdminSettings {...admin} />; break;
    case "region": content = <InfoCard title={ko.region}><InfoRows rows={[{label: ko.language, value: ko.korean}, {label: ko.timezone, value: status?.details?.time.timezone ?? ko.pendingData}]} /><div className="action-row"><Button disabled>{ko.edit}</Button></div><p className="empty-copy">{ko.unavailableControl}</p></InfoCard>; break;
    case "notifications": content = <><InfoCard title={ko.notifications}><p className="empty-copy">{connection === "unavailable" ? ko.connectionAlert : ko.notificationsPending}</p></InfoCard><PendingSettings title={ko.notificationSettings} labels={[ko.status]} actions={[ko.configure]} /></>; break;
    case "drive-standby": content = <PendingSettings title={ko.driveStandby} labels={[ko.standbyTimeout, ko.status]} actions={[ko.configure]} />; break;
    case "external-devices": content = <InfoCard title={ko.externalDeviceList}><EmptyTable columns={[ko.name, ko.model, ko.capacityGB, ko.status]} message={ko.noDevices} /></InfoCard>; break;
    case "updates": content = <PendingSettings title={ko.systemUpdate} labels={[ko.osVersion, ko.autoUpdate, ko.availableUpdate]} actions={[ko.checkUpdates]} />; break;
    case "settings-backup": content = <PendingSettings title={ko.settingsBackup} labels={[ko.status]} actions={[ko.exportSettings, ko.restoreSettings]} />; break;
    case "system-reset": content = <PendingSettings title={ko.systemReset} labels={[ko.status]} actions={[ko.reset]} />; break;
    case "system-recovery": content = <PendingSettings title={ko.systemRecovery} labels={[ko.status]} actions={[ko.recovery]} />; break;
  }
  return <><div className="page-heading"><div><h1>{pages[page].label}</h1><p>{descriptions[page]}</p></div></div><div className="info-stack">{content}</div></>;
}
