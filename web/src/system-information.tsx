import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./components/ui/table";
import { Checkbox } from "./components/ui/checkbox";
import { Input } from "./components/ui/input";
import { useState, type ReactNode } from "react";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { Button } from "./components/ui/button";
import { Tabs, TabsList, TabsPanel, TabsTab } from "./components/ui/tabs";
import { Badge } from "./components/ui/badge";
import { formatCapacity } from "./capacity";
import { ko } from "./messages";
import type { ConnectionState, ServerStatus } from "./server-status";
import { connectionLabels, formatNumber, formatUptime } from "./status-format";
import { StorageOverview, type StorageView } from "./storage";
import type { SmartView } from "./smart";

export function InfoCard({ title, children, className = "" }: { title: string; children: ReactNode; className?: string }) {
  return <Card className={`info-card ${className}`}><CardHeader><CardTitle render={<h2 />}>{title}</CardTitle></CardHeader><CardPanel>{children}</CardPanel></Card>;
}

export function InfoRows({ rows }: { rows: { label: string; value: ReactNode }[] }) {
  return <dl className="info-rows">{rows.map(({ label, value }) => <div className="info-row" key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>;
}

function unknown(value: string | null | undefined): string { return value || ko.pendingData; }
function listValue(values: string[] | null | undefined): string { return values?.length ? values.join(", ") : ko.unavailable; }

function systemTime(time: string | undefined, timezone: string | undefined) {
  if (!time) return ko.pendingData;
  const date = new Date(time);
  if (!Number.isFinite(date.getTime())) return ko.pendingData;
  try {
    return new Intl.DateTimeFormat("ko-KR", { dateStyle: "medium", timeStyle: "medium", timeZone: timezone || "UTC" }).format(date);
  } catch {
    return new Intl.DateTimeFormat("ko-KR", { dateStyle: "medium", timeStyle: "medium" }).format(date);
  }
}

function PingTest({ connection }: { connection: ConnectionState }) {
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  async function run() {
    setRunning(true);
    setResult(null);
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 4000);
    const start = performance.now();
    try {
      const response = await fetch("/api/health", { signal: controller.signal, cache: "no-store" });
      if (!response.ok || !response.headers.get("content-type")?.includes("application/json")) throw new Error("unavailable");
      const data = await response.json();
      if (data.status !== "ok") throw new Error("unavailable");
      setResult(`${formatNumber(performance.now() - start)} ms`);
    } catch {
      setResult(ko.testFailed);
    } finally {
      clearTimeout(timeout);
      setRunning(false);
    }
  }
  return <InfoCard title={ko.ping}><p className="empty-copy">{ko.pingDescription}</p><div className="action-row"><Button variant="outline" loading={running} disabled={connection !== "connected"} onClick={() => void run()}>{ko.test}</Button><span role="status" className="action-result">{result}</span></div></InfoCard>;
}

function GeneralInformation({ status, connection }: { status: ServerStatus | null; connection: ConnectionState }) {
  const details = status?.details;
  const hardware = details?.hardware;
  const time = details?.time;
  const temp = hardware?.cpuTemperatureC;
  const cores = hardware?.physicalCores;
  const threads = hardware?.logicalThreads ?? status?.cpu.cores;
  const coreText = `${cores == null ? "—" : cores}${ko.cpuCores} / ${threads == null ? "—" : threads}${ko.threads}`;
  return <div className="info-grid">
    <InfoCard title={ko.baseInfo}><InfoRows rows={[
      { label: ko.serverName, value: unknown(status?.hostname) },
      { label: ko.osVersion, value: unknown(details?.productVersion) },
      { label: ko.hostOS, value: unknown(status?.operatingSystem) },
      { label: ko.architecture, value: unknown(status?.architecture) },
      { label: ko.connection, value: <Badge variant={connection === "connected" ? "success" : "secondary"}>{connectionLabels[connection]}</Badge> },
    ]} /></InfoCard>
    <InfoCard title={ko.hardware}><InfoRows rows={[
      { label: ko.cpuModel, value: unknown(hardware?.cpuModel) },
      { label: ko.cpuClock, value: hardware?.cpuClockMHz == null ? ko.unavailable : `${formatNumber(hardware.cpuClockMHz)} MHz` },
      { label: ko.cpuCoresThreads, value: coreText },
      { label: ko.cpuTemperature, value: temp == null ? ko.unavailable : `${formatNumber(temp)} °C` },
      { label: ko.totalMemory, value: `${formatCapacity(status?.memory?.totalBytes, "MB")} MB` },
      { label: ko.thermalStatus, value: temp == null ? ko.thermalUnknown : ko.sensorAvailable },
      { label: ko.pcieSlots, value: hardware?.pcieSlots == null ? ko.unavailable : hardware.pcieSlots.length ? hardware.pcieSlots.join(", ") : ko.noSlots },
    ]} /></InfoCard>
    <InfoCard title={ko.time}><InfoRows rows={[
      { label: ko.ntpServer, value: <Input className="field-input" aria-label={ko.ntpServer} value={time?.ntpServers?.join(", ") ?? ""} placeholder={ko.notConfigured} disabled /> },
      { label: ko.timezone, value: <Input className="field-input" aria-label={ko.timezone} value={time?.timezone ?? ""} placeholder={ko.pendingData} disabled /> },
      { label: ko.systemTime, value: systemTime(time?.systemTime, time?.timezone) },
      { label: ko.uptime, value: formatUptime(status?.uptimeSeconds) },
    ]} /><div className="action-row"><Button variant="outline" disabled>{ko.edit}</Button><span className="empty-copy">{ko.unavailableControl}</span></div></InfoCard>
    <PingTest connection={connection} />
  </div>;
}

export function NetworkInformation({ status }: { status: ServerStatus | null }) {
  const network = status?.details?.network;
  const interfaces = network?.interfaces ?? [];
  return <div className="info-grid">
    <InfoCard title={ko.baseInfo}><InfoRows rows={[
      { label: ko.serverName, value: unknown(status?.hostname) },
      { label: ko.dns, value: listValue(network?.dnsServers) },
      { label: ko.gateway, value: unknown(network?.defaultGateway) },
      { label: ko.workgroup, value: ko.pendingData },
      { label: ko.winsServer, value: ko.pendingData },
    ]} /></InfoCard>
    {interfaces.length ? interfaces.map((port, index) => <InfoCard key={port.name} title={`${ko.lanPort} ${index + 1} · ${port.name}`}><InfoRows rows={[
      { label: ko.connection, value: port.up ? ko.connected : ko.disconnected },
      { label: ko.macAddress, value: unknown(port.macAddress) },
      { label: ko.ipAddress, value: listValue(port.addresses.map((address) => address.address)) },
      { label: ko.subnetMask, value: listValue(port.addresses.map((address) => address.subnetMask)) },
      { label: ko.networkState, value: [port.state === "up" ? ko.active : port.state === "down" ? ko.inactive : ko.unavailable, port.speedMbps != null ? `${port.speedMbps} Mbps` : ""].filter(Boolean).join(" · ") },
    ]} /></InfoCard>) : <InfoCard title={`${ko.lanPort} 1`}><p className="empty-copy">{ko.pendingData}</p></InfoCard>}
  </div>;
}

export function EmptyTable({ columns, message = ko.featurePending }: { columns: string[]; message?: string }) {
  return <div className="table-scroll"><Table variant="card" className="data-table"><TableHeader><TableRow>{columns.map((column) => <TableHead key={column} scope="col">{column}</TableHead>)}</TableRow></TableHeader><TableBody><TableRow><TableCell className="table-empty" colSpan={columns.length}>{message}</TableCell></TableRow></TableBody></Table></div>;
}

function ServiceInformation() {
  return <div className="info-grid">
    <InfoCard title={ko.activeServices}><InfoRows rows={[{ label: ko.internalServices, value: ko.pendingData }, { label: ko.smb, value: ko.pendingData }]} /></InfoCard>
    <InfoCard title={ko.packages}><InfoRows rows={[{ label: ko.externalPackages, value: ko.pendingData }, { label: ko.docker, value: ko.pendingData }, { label: ko.php, value: ko.pendingData }]} /></InfoCard>
  </div>;
}

function BeepInformation() {
  return <InfoCard title={ko.beepControl}>
    <div className="condition-list">{[ko.powerOn, ko.powerOff, ko.abnormalTemperature].map((label) => <label key={label}><Checkbox disabled />{label}</label>)}</div>
    <div className="action-row"><Button variant="outline" disabled>{ko.beepTest}</Button><Button variant="outline" disabled>{ko.beepEdit}</Button></div><p className="empty-copy">{ko.unavailableControl}</p>
  </InfoCard>;
}

export function SystemInformation({ status, connection, storage, smart }: { status: ServerStatus | null; connection: ConnectionState; storage: StorageView; smart?: SmartView }) {
  return <>
    <div className="page-heading"><div><h1>{ko.systemInfo}</h1><p>{ko.serverInfoDescription}</p></div></div>
    <Tabs defaultValue="general" className="system-tabs">
      <div className="tabs-scroll"><TabsList variant="underline" size="lg" aria-label={ko.systemInfo}>
        <TabsTab value="general">{ko.general}</TabsTab><TabsTab value="network">{ko.network}</TabsTab><TabsTab value="storage">{ko.storage}</TabsTab><TabsTab value="services">{ko.services}</TabsTab><TabsTab value="beep">{ko.beepControl}</TabsTab>
      </TabsList></div>
      <TabsPanel value="general"><GeneralInformation status={status} connection={connection} /></TabsPanel>
      <TabsPanel value="network"><NetworkInformation status={status} /></TabsPanel>
      <TabsPanel value="storage"><StorageOverview storage={storage} smart={smart} /></TabsPanel>
      <TabsPanel value="services"><ServiceInformation /></TabsPanel>
      <TabsPanel value="beep"><BeepInformation /></TabsPanel>
    </Tabs>
  </>;
}
