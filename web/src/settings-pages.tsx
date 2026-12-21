import type { ReactNode } from "react";
import { Button } from "./components/ui/button";
import { Badge } from "./components/ui/badge";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { InfoCard, InfoRows, EmptyTable, NetworkInformation } from "./system-information";
import { pages, type Page } from "./navigation";
import { ko } from "./messages";
import { PackagesPage } from "./packages";
import type { ServerStatus, ConnectionState } from "./server-status";

type SettingsPage = Exclude<Page, "dashboard" | "system-info">;
const descriptions: Record<Exclude<SettingsPage, "packages">, string> = {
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

function UserGroups() {
  return <Tabs defaultValue="users" className="system-tabs"><TabsList variant="underline" aria-label={ko.users}><TabsTab value="users">{ko.userAccounts}</TabsTab><TabsTab value="groups">{ko.groups}</TabsTab></TabsList>
    <TabsPanel value="users"><InfoCard title={ko.userAccounts}><EmptyTable columns={[ko.name, ko.groups, ko.status]} /><div className="action-row"><Button disabled>{ko.add}</Button></div></InfoCard></TabsPanel>
    <TabsPanel value="groups"><InfoCard title={ko.groups}><EmptyTable columns={[ko.name, ko.description, ko.permissions]} /><div className="action-row"><Button disabled>{ko.add}</Button></div></InfoCard></TabsPanel>
  </Tabs>;
}

function AdminSettings() {
  return <div className="info-grid">
    <InfoCard title={ko.adminAccount}><InfoRows rows={[
      { label: ko.defaultAdminId, value: "admin" },
      { label: ko.accountType, value: ko.administrator },
      { label: ko.accessScope, value: ko.webManagement },
      { label: ko.authenticationStatus, value: <Badge variant="outline">{ko.pending}</Badge> },
    ]} /></InfoCard>
    <InfoCard title={ko.changePassword}><InfoRows rows={[
      { label: ko.currentPassword, value: <input type="password" className="field-input" aria-label={ko.currentPassword} autoComplete="current-password" disabled /> },
      { label: ko.newPassword, value: <input type="password" className="field-input" aria-label={ko.newPassword} autoComplete="new-password" disabled /> },
      { label: ko.confirmPassword, value: <input type="password" className="field-input" aria-label={ko.confirmPassword} autoComplete="new-password" disabled /> },
    ]} /><div className="action-row"><Button disabled>{ko.changePassword}</Button></div><p className="empty-copy">{ko.adminAuthPending}</p></InfoCard>
    <InfoCard title={ko.loginSecurity}><InfoRows rows={[
      { label: ko.firstLoginPasswordChange, value: <><Badge variant="outline">{ko.policyRequired}</Badge> <span className="empty-copy">{ko.policyPlanned}</span></> },
      { label: ko.failedLoginProtection, value: <Badge variant="outline">{ko.policyPlanned}</Badge> },
    ]} /></InfoCard>
  </div>;
}

export function SettingsPage({ page, status, connection }: { page: SettingsPage; status: ServerStatus | null; connection: ConnectionState }) {
  if (page === "packages") return <PackagesPage />;
  let content: ReactNode;
  switch (page) {
    case "shares": content = <InfoCard title={ko.shares}><EmptyTable columns={[ko.name, ko.path, ko.permissions, ko.status]} /><div className="action-row"><Button disabled>{ko.add}</Button></div></InfoCard>; break;
    case "file-services": content = <PendingSettings title={ko.fileServices} labels={[ko.smb]} actions={[ko.configure]} />; break;
    case "users": content = <UserGroups />; break;
    case "external-access": content = <PendingSettings title={ko.externalConnection} labels={[ko.connection, ko.externalAccess]} actions={[ko.configure]} />; break;
    case "network": content = <NetworkInformation status={status} />; break;
    case "security": content = <PendingSettings title={ko.security} labels={[ko.firewall, ko.https]} actions={[ko.configure]} />; break;
    case "terminal": content = <PendingSettings title={ko.terminal} labels={[ko.sshService, ko.sshPort, ko.terminalSession]} actions={[ko.configure]} />; break;
    case "admin-settings": content = <AdminSettings />; break;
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
