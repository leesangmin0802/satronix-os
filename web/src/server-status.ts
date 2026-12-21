import { useEffect, useState } from "react";

export type ConnectionState = "pending" | "connected" | "unavailable";

export type ServerStatus = {
  hostname: string;
  operatingSystem: string;
  architecture: string;
  uptimeSeconds: number | null;
  ipAddresses: string[];
  cpu: { cores: number; usagePercent: number | null };
  memory: { totalBytes: number; usedBytes: number } | null;
  network: { receiveBytesPerSecond: number | null; transmitBytesPerSecond: number | null } | null;
};

type StatusState = { connection: ConnectionState; status: ServerStatus | null };

const pollInterval = 5000;
const requestTimeout = 4000;

export function useServerStatus(): StatusState {
  const [state, setState] = useState<StatusState>({ connection: "pending", status: null });

  useEffect(() => {
    let stopped = false;
    let activeRequest: AbortController | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;

    async function poll() {
      activeRequest = new AbortController();
      const request = activeRequest;
      const timeout = setTimeout(() => request.abort(), requestTimeout);
      try {
        const response = await fetch("/api/status", { cache: "no-store", signal: request.signal });
        if (!response.ok || !response.headers.get("content-type")?.includes("application/json")) {
          throw new Error("Status API unavailable");
        }
        const status: ServerStatus = await response.json();
        if (!status || typeof status.hostname !== "string" || !status.cpu || !Array.isArray(status.ipAddresses)) {
          throw new Error("Invalid status response");
        }
        if (!stopped) setState({ connection: "connected", status });
      } catch {
        if (!stopped) setState({ connection: "unavailable", status: null });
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
  }, []);

  return state;
}
