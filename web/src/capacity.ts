export type CapacityUnit = "MB" | "GB";

const bytesPerUnit: Record<CapacityUnit, number> = {
  MB: 1_000_000,
  GB: 1_000_000_000,
};
const formatter = new Intl.NumberFormat("ko-KR", { maximumSignificantDigits: 4 });

export function formatCapacity(bytes: number | null | undefined, unit: CapacityUnit): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes < 0) return "—";
  return formatter.format(bytes / bytesPerUnit[unit]);
}
