import { useEffect, useRef, useState } from "react";
import { Check, Monitor, Moon, Palette, Sun } from "lucide-react";
import { Button } from "./components/ui/button";
import { ko } from "./messages";

export type ThemeMode = "light" | "dark" | "system";

export type SatronixThemeId =
  | "dark"
  | "light"
  | "midnight"
  | "nord"
  | "amethyst"
  | "paper";

export type SatronixThemeMeta = {
  id: SatronixThemeId;
  label: string;
  description: string;
  isDark: boolean;
  swatchBg: string;
  swatchAccent: string;
};

export const SATRONIX_THEMES: SatronixThemeMeta[] = [
  { id: "dark", label: "다크 (기본)", description: "Satronix 기본 다크 테마", isDark: true, swatchBg: "#1E1E1E", swatchAccent: "#0095D5" },
  { id: "light", label: "라이트", description: "밝은 고대비 기본 테마", isDark: false, swatchBg: "#F2F2F2", swatchAccent: "#0095D5" },
  { id: "midnight", label: "미드나잇", description: "딥 네이비 다크 테마", isDark: true, swatchBg: "#212a35", swatchAccent: "#1274b5" },
  { id: "nord", label: "노드", description: "차분한 슬레이트 다크 테마", isDark: true, swatchBg: "#2e3440", swatchAccent: "#88c0d0" },
  { id: "amethyst", label: "아메시스트", description: "퍼플 액센트 다크 테마", isDark: true, swatchBg: "#181a26", swatchAccent: "#bd93f9" },
  { id: "paper", label: "페이퍼", description: "따뜻한 밝은 페이퍼 테마", isDark: false, swatchBg: "#FAFAFA", swatchAccent: "#0D5687" },
];

const storageKey = "satronix-theme";
const presetStorageKey = "satronix-color-theme";
const listeners = new Set<() => void>();

function isPresetId(val: string | null): val is SatronixThemeId {
  return SATRONIX_THEMES.some((t) => t.id === val);
}

function readStoredTheme(): ThemeMode {
  if (typeof window === "undefined") return "dark";
  try {
    const raw = window.localStorage.getItem(storageKey);
    if (raw === "light" || raw === "dark" || raw === "system") return raw;
  } catch {
    // Ignore storage read errors in restricted contexts.
  }
  return "dark";
}

export function readStoredPreset(): SatronixThemeId {
  if (typeof window === "undefined") return "dark";
  try {
    const raw = window.localStorage.getItem(presetStorageKey);
    if (isPresetId(raw)) return raw;
  } catch {
    // Ignore storage errors.
  }
  const mode = readStoredTheme();
  return resolveDark(mode) ? "dark" : "light";
}

function systemPrefersDark(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return true;
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

export function resolveDark(mode: ThemeMode): boolean {
  return mode === "dark" || (mode === "system" && systemPrefersDark());
}

export function resolvePresetForMode(mode: ThemeMode, currentPreset?: SatronixThemeId): SatronixThemeId {
  const wantDark = resolveDark(mode);
  const preset = currentPreset ?? readStoredPreset();
  const meta = SATRONIX_THEMES.find((t) => t.id === preset);
  if (meta && meta.isDark === wantDark) return meta.id;
  return wantDark ? "dark" : "light";
}

export function applyTheme(mode: ThemeMode, explicitPreset?: SatronixThemeId) {
  if (typeof document === "undefined") return;
  const preset = explicitPreset ?? resolvePresetForMode(mode);
  const meta = SATRONIX_THEMES.find((t) => t.id === preset) ?? SATRONIX_THEMES[0];
  document.documentElement.classList.toggle("dark", meta.isDark);
  document.documentElement.dataset.themeMode = mode;
  document.documentElement.dataset.colorTheme = meta.id;
}

export function initTheme() {
  const mode = readStoredTheme();
  const preset = resolvePresetForMode(mode, readStoredPreset());
  applyTheme(mode, preset);
  if (typeof window !== "undefined" && typeof window.matchMedia === "function") {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    media.addEventListener("change", () => {
      if (readStoredTheme() === "system") applyTheme("system");
    });
  }
}

export function setThemeMode(mode: ThemeMode) {
  const preset = resolvePresetForMode(mode);
  try {
    window.localStorage.setItem(storageKey, mode);
    window.localStorage.setItem(presetStorageKey, preset);
  } catch {
    // Ignore storage write errors.
  }
  applyTheme(mode, preset);
  for (const listener of listeners) listener();
}

export function setSatronixPreset(preset: SatronixThemeId) {
  const meta = SATRONIX_THEMES.find((t) => t.id === preset) ?? SATRONIX_THEMES[0];
  const mode: ThemeMode = meta.isDark ? "dark" : "light";
  try {
    window.localStorage.setItem(presetStorageKey, meta.id);
    window.localStorage.setItem(storageKey, mode);
  } catch {
    // Ignore storage write errors.
  }
  applyTheme(mode, meta.id);
  for (const listener of listeners) listener();
}

export function useThemeMode(): [ThemeMode, (next: ThemeMode) => void] {
  const [mode, setMode] = useState<ThemeMode>(readStoredTheme);
  useEffect(() => {
    const sync = () => setMode(readStoredTheme());
    listeners.add(sync);
    return () => {
      listeners.delete(sync);
    };
  }, []);
  return [mode, setThemeMode];
}

export function useSatronixPreset(): [SatronixThemeId, (next: SatronixThemeId) => void] {
  const [preset, setPreset] = useState<SatronixThemeId>(() => resolvePresetForMode(readStoredTheme(), readStoredPreset()));
  useEffect(() => {
    const sync = () => setPreset(resolvePresetForMode(readStoredTheme(), readStoredPreset()));
    listeners.add(sync);
    return () => {
      listeners.delete(sync);
    };
  }, []);
  return [preset, setSatronixPreset];
}

const nextMode: Record<ThemeMode, ThemeMode> = {
  system: "dark",
  dark: "light",
  light: "system",
};

const modeLabels: Record<ThemeMode, string> = {
  light: ko.themeLight,
  dark: ko.themeDark,
  system: ko.themeSystem,
};

export function ThemeToggle({ compact = false }: { compact?: boolean }) {
  const [mode, updateMode] = useThemeMode();
  const Icon = mode === "dark" ? Moon : mode === "light" ? Sun : Monitor;
  const label = modeLabels[mode];
  return (
    <Button
      type="button"
      variant="outline"
      size={compact ? "sm" : "default"}
      className="theme-toggle-btn"
      aria-label={label}
      title={label}
      onClick={() => updateMode(nextMode[mode])}
    >
      <Icon size={15} strokeWidth={1.8} aria-hidden="true" />
      {!compact && <span>{label}</span>}
    </Button>
  );
}

export function ThemePresetMenu({ inTopbar = false }: { inTopbar?: boolean }) {
  const [preset, selectPreset] = useSatronixPreset();
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    function onDocClick(e: MouseEvent) {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") setOpen(false);
    }
    document.addEventListener("mousedown", onDocClick);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDocClick);
      window.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div className="sx-menu-anchor" ref={wrapRef}>
      <button
        type="button"
        className={inTopbar ? "sx-topbar-icon-btn" : "sx-surface-btn"}
        aria-label="테마 선택"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <Palette size={17} aria-hidden="true" />
      </button>
      {open && (
        <div className="sx-dropdown-menu sx-theme-menu" role="menu" aria-label="화면 테마 선택">
          <div className="sx-dropdown-header">화면 테마</div>
          {SATRONIX_THEMES.map((item) => {
            const active = item.id === preset;
            return (
              <button
                key={item.id}
                type="button"
                role="menuitemradio"
                aria-checked={active}
                className={`sx-dropdown-item${active ? " active" : ""}`}
                onClick={() => {
                  selectPreset(item.id);
                  setOpen(false);
                }}
              >
                <span
                  className="sx-theme-swatch"
                  style={{ background: item.swatchBg, borderColor: item.swatchAccent }}
                  aria-hidden="true"
                >
                  <i style={{ background: item.swatchAccent }} />
                </span>
                <span className="sx-theme-copy">
                  <strong>{item.label}</strong>
                  <small>{item.description}</small>
                </span>
                {active && <Check size={14} className="sx-theme-check" aria-hidden="true" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
