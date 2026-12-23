import { useEffect, useState } from "react";
import { Monitor, Moon, Sun } from "lucide-react";
import { Button } from "./components/ui/button";
import { ko } from "./messages";

export type ThemeMode = "light" | "dark" | "system";

const storageKey = "satronix-theme";
const listeners = new Set<() => void>();

function readStoredTheme(): ThemeMode {
  if (typeof window === "undefined") return "system";
  try {
    const raw = window.localStorage.getItem(storageKey);
    if (raw === "light" || raw === "dark" || raw === "system") return raw;
  } catch {
    // Ignore storage read errors in restricted contexts.
  }
  return "system";
}

function systemPrefersDark(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

export function resolveDark(mode: ThemeMode): boolean {
  return mode === "dark" || (mode === "system" && systemPrefersDark());
}

export function applyTheme(mode: ThemeMode) {
  if (typeof document === "undefined") return;
  document.documentElement.classList.toggle("dark", resolveDark(mode));
  document.documentElement.dataset.themeMode = mode;
}

export function initTheme() {
  const mode = readStoredTheme();
  applyTheme(mode);
  if (typeof window !== "undefined" && typeof window.matchMedia === "function") {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    media.addEventListener("change", () => {
      if (readStoredTheme() === "system") applyTheme("system");
    });
  }
}

export function setThemeMode(mode: ThemeMode) {
  try {
    window.localStorage.setItem(storageKey, mode);
  } catch {
    // Ignore storage write errors.
  }
  applyTheme(mode);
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
