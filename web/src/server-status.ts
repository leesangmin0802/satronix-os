import { useEffect, useState } from "react";

export type ConnectionState = "pending" | "connected" | "unavailable";

export type LANInterface = {
  name: string;
  up: boolean;
  macAddress: string;
  addresses: { address: string; subnetMask: string }[];
  state: string;
  speedMbps: number | null;
};

export type SystemDetails = {
  productVersion: string;
  hardware: {
    cpuModel: string;
    cpuClockMHz: number | null;
    physicalCores: number | null;
    logicalThreads: number;
    cpuTemperatureC: number | null;
    pcieSlots: string[] | null;
  };
  time: { systemTime: string; timezone: string; ntpServers: string[] | null };
  network: { dnsServers: string[]; defaultGateway: string; interfaces: LANInterface[] };
};

export type ServerStatus = {
  hostname: string;
  operatingSystem: string;
  architecture: string;
  uptimeSeconds: number | null;
  ipAddresses: string[];
  cpu: { cores: number; usagePercent: number | null };
  loadAverage?: { one: number; five: number; fifteen: number };
  memory: {
    totalBytes: number;
    usedBytes: number;
    availableBytes?: number;
    cachedBytes?: number;
    freeBytes?: number;
    swapTotalBytes?: number;
    swapUsedBytes?: number;
  } | null;
  network: { receiveBytesPerSecond: number | null; transmitBytesPerSecond: number | null } | null;
  diskIO?: { readBytesPerSecond: number | null; writeBytesPerSecond: number | null };
  details?: SystemDetails;
};

export type StatusSample = {
  timestamp: number;
  cpuPercent: number | null;
  memoryMB: number | null;
  receiveKB: number | null;
  transmitKB: number | null;
};

type StatusState = { connection: ConnectionState; status: ServerStatus | null; samples: StatusSample[] };

const pollInterval = 5000;
const requestTimeout = 4000;
const sampleLimit = 24;

function appendSample(samples: StatusSample[], status: ServerStatus | null): StatusSample[] {
  const network = status?.network;
  return [...samples, {
    timestamp: Date.now(),
    cpuPercent: status?.cpu.usagePercent ?? null,
    memoryMB: status?.memory ? status.memory.usedBytes / 1_000_000 : null,
    receiveKB: network?.receiveBytesPerSecond == null ? null : network.receiveBytesPerSecond / 1000,
    transmitKB: network?.transmitBytesPerSecond == null ? null : network.transmitBytesPerSecond / 1000,
  }].slice(-sampleLimit);
}

export function useServerStatus(onSessionExpired: () => void): StatusState {
  const [state, setState] = useState<StatusState>({ connection: "pending", status: null, samples: [] });

  useEffect(() => {
    let stopped = false;
    let activeRequest: AbortController | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;

    async function poll() {
      const request = new AbortController();
      activeRequest = request;
      const timeout = setTimeout(() => request.abort(), requestTimeout);
      try {
        const response = await fetch("/api/status", { cache: "no-store", signal: request.signal });
        if (response.status === 401 || response.status === 403) {
          if (!stopped) onSessionExpired();
          return;
        }
        if (!response.ok || !response.headers.get("content-type")?.includes("application/json")) {
          throw new Error("Status API unavailable");
        }
        const status: ServerStatus = await response.json();
        if (!status || typeof status.hostname !== "string" || !status.cpu || !Array.isArray(status.ipAddresses)) {
          throw new Error("Invalid status response");
        }
        if (!stopped) setState((previous) => ({ connection: "connected", status, samples: appendSample(previous.samples, status) }));
      } catch {
        if (!stopped) setState((previous) => ({ connection: "unavailable", status: null, samples: appendSample(previous.samples, null) }));
      } finally {
        clearTimeout(timeout);
        if (!stopped) timer = setTimeout(poll, pollInterval);
      }
    }

    void poll();
    return () => {
      stopped = true;
      activeRequest?.abort();
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [onSessionExpired]);

  return state;
}
