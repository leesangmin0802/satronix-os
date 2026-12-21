export const capacityUnits = ["MB", "GB", "TB"] as const;
export type CapacityUnit = (typeof capacityUnits)[number];

const defaultUnit: CapacityUnit = "GB";
const preferenceKey = "moa.dashboard.capacity-unit";
const bytesPerUnit: Record<CapacityUnit, number> = {
  MB: 1_000_000,
  GB: 1_000_000_000,
  TB: 1_000_000_000_000,
};
const formatter = new Intl.NumberFormat("ko-KR", { maximumSignificantDigits: 4 });

export function formatCapacity(bytes: number | null, unit: CapacityUnit): string {
  if (bytes === null || !Number.isFinite(bytes) || bytes < 0) return "—";
  return formatter.format(bytes / bytesPerUnit[unit]);
}

export function loadCapacityUnit(): CapacityUnit {
  if (typeof window === "undefined") return defaultUnit;
  try {
    const saved = window.localStorage.getItem(preferenceKey);
    return capacityUnits.find((unit) => unit === saved) ?? defaultUnit;
  } catch {
    return defaultUnit;
  }
}

export function saveCapacityUnit(unit: CapacityUnit): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(preferenceKey, unit);
  } catch {
    // The current selection still works when browser storage is unavailable.
  }
}
