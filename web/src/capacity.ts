export type CapacityUnit = "MB" | "GB";

const bytesPerUnit: Record<CapacityUnit, number> = {
  MB: 1_000_000,
  GB: 1_000_000_000,
};
const formatter = new Intl.NumberFormat("ko-KR", { maximumFractionDigits: 2 });

export function formatCapacity(bytes: number | null | undefined, unit: CapacityUnit): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes < 0) return "—";
  return formatter.format(bytes / bytesPerUnit[unit]);
}

export function formatStorageCapacity(bytes: number | null | undefined): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < bytesPerUnit.GB) {
    return `${formatter.format(bytes / bytesPerUnit.MB)} MB`;
  }
  return `${formatter.format(bytes / bytesPerUnit.GB)} GB`;
}
