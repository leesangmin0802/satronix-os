import { ko } from "./messages";
import type { ConnectionState } from "./server-status";
export const connectionLabels: Record<ConnectionState, string> = {
  pending: ko.connectionPending,
  connected: ko.connectionReady,
  unavailable: ko.connectionUnavailable,
};
const numberFormatter = new Intl.NumberFormat("ko-KR", { maximumFractionDigits: 1 });
export function formatNumber(value: number | null | undefined): string {
  return value == null || !Number.isFinite(value) ? "—" : numberFormatter.format(value);
}
export function formatUptime(seconds: number | null | undefined): string {
  if (seconds == null) return ko.pendingData;
  const minutes = Math.floor(seconds / 60);
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  const parts = [];
  if (days > 0) parts.push(`${days}${ko.uptimeDays}`);
  if (hours > 0) parts.push(`${hours}${ko.uptimeHours}`);
  parts.push(`${minutes % 60}${ko.uptimeMinutes}`);
  return parts.join(" ");
}
export function formatNetworkRate(bytes: number | null | undefined): string {
  return bytes == null ? "—" : formatNumber(bytes / 1000);
}
