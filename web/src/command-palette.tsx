import { useEffect, useMemo, useRef, useState } from "react";
import { Container, Search, SunMoon, ArrowRight, X } from "lucide-react";
import { pages, type Page } from "./navigation";
import { ko } from "./messages";
import { useThemeMode } from "./theme";

export type CommandItem = {
  id: string;
  label: string;
  group: string;
  href?: string;
  action?: () => void;
  keywords?: string;
};

const groupLabels: Partial<Record<Page, string>> = {
  dashboard: ko.dashboard,
  packages: ko.packages,
  "file-manager": ko.fileSharing,
  disks: ko.storage,
  volumes: ko.storage,
  raid: ko.storage,
  "external-devices": ko.storage,
  shares: ko.fileSharing,
  "file-services": ko.fileSharing,
  users: ko.fileSharing,
  network: ko.connectivity,
  security: ko.connectivity,
  terminal: ko.connectivity,
  "data-backup": ko.updateBackup,
  "settings-backup": ko.updateBackup,
  "system-info": ko.system,
  logs: ko.system,
  region: ko.system,
  updates: ko.system,
  "system-reset": ko.system,
};

export function CommandPaletteView({
  open,
  query = "",
  onQueryChange,
  onClose,
  onSelect,
  onToggleTheme,
}: {
  open: boolean;
  query?: string;
  onQueryChange?: (q: string) => void;
  onClose?: () => void;
  onSelect?: (item: CommandItem) => void;
  onToggleTheme?: () => void;
}) {
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  const items = useMemo<CommandItem[]>(() => {
    const routeItems: CommandItem[] = (Object.keys(pages) as Page[]).map((key) => ({
      id: `page-${key}`,
      label: pages[key].label,
      group: groupLabels[key] ?? ko.system,
      href: pages[key].path,
      keywords: `${key} ${pages[key].path}`,
    }));
    const quickItems: CommandItem[] = [
      {
        id: "action-containers",
        label: ko.cmdContainersShortcut,
        group: ko.cmdQuickActions,
        href: "#/packages/containers",
        keywords: "docker compose container 컨테이너 도커",
      },
      {
        id: "action-webserver",
        label: "웹 서버 설정 및 가상 호스트 관리 열기",
        group: ko.cmdQuickActions,
        href: "#/packages/webserver",
        keywords: "web server nginx apache caddy php 웹 서버 가상 호스트",
      },
      {
        id: "action-theme",
        label: ko.cmdToggleTheme,
        group: ko.cmdQuickActions,
        action: onToggleTheme,
        keywords: "theme dark light 테마 다크 라이트",
      },
    ];
    return [...routeItems, ...quickItems];
  }, [onToggleTheme]);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) return items;
    return items.filter((item) =>
      `${item.label} ${item.group} ${item.keywords ?? ""}`.toLowerCase().includes(needle),
    );
  }, [items, query]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query, open]);

  useEffect(() => {
    if (!open) return;
    const frame = window.requestAnimationFrame(() => inputRef.current?.focus());
    return () => window.cancelAnimationFrame(frame);
  }, [open]);

  if (!open) return null;

  function runItem(item: CommandItem) {
    if (onSelect) {
      onSelect(item);
      return;
    }
    if (item.action) item.action();
    else if (item.href) window.location.hash = item.href;
    onClose?.();
  }

  return (
    <div className="cmd-root" role="dialog" aria-modal="true" aria-label={ko.cmdTitle}>
      <button type="button" className="cmd-backdrop" aria-label={ko.close} onClick={onClose} />
      <div className="cmd-panel">
        <div className="cmd-input-row">
          <Search size={16} className="cmd-search-icon" aria-hidden="true" />
          <input
            ref={inputRef}
            type="text"
            className="cmd-input"
            value={query}
            placeholder={ko.cmdPlaceholder}
            aria-label={ko.cmdPlaceholder}
            onChange={(e) => onQueryChange?.(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault();
                onClose?.();
              } else if (e.key === "ArrowDown") {
                e.preventDefault();
                setActiveIndex((idx) => (filtered.length ? (idx + 1) % filtered.length : 0));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setActiveIndex((idx) => (filtered.length ? (idx - 1 + filtered.length) % filtered.length : 0));
              } else if (e.key === "Enter" && filtered[activeIndex]) {
                e.preventDefault();
                runItem(filtered[activeIndex]);
              }
            }}
          />
          <button type="button" className="cmd-close-btn" aria-label={ko.close} onClick={onClose}>
            <X size={15} aria-hidden="true" />
          </button>
        </div>

        <div className="cmd-list" role="listbox" aria-label={ko.cmdTitle}>
          {filtered.length === 0 ? (
            <p className="cmd-empty">{ko.cmdNoResults}</p>
          ) : (
            filtered.map((item, idx) => {
              const Icon =
                item.id === "action-containers" ? Container :
                item.id === "action-theme" ? SunMoon : ArrowRight;
              return (
                <button
                  key={item.id}
                  type="button"
                  role="option"
                  aria-selected={idx === activeIndex}
                  className={`cmd-item${idx === activeIndex ? " active" : ""}`}
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={() => runItem(item)}
                >
                  <span className="cmd-item-main">
                    <Icon size={14} aria-hidden="true" />
                    <strong>{item.label}</strong>
                  </span>
                  <span className="cmd-item-group">{item.group}</span>
                </button>
              );
            })
          )}
        </div>

        <div className="cmd-footer">
          <span>↑↓ {ko.cmdHintMove}</span>
          <span>Enter {ko.cmdHintOpen}</span>
          <span>Esc {ko.cmdHintClose}</span>
        </div>
      </div>
    </div>
  );
}

export function CommandPalette({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  const [mode, updateMode] = useThemeMode();

  useEffect(() => {
    if (!open) setQuery("");
  }, [open]);

  return (
    <CommandPaletteView
      open={open}
      query={query}
      onQueryChange={setQuery}
      onClose={onClose}
      onToggleTheme={() => {
        updateMode(mode === "dark" ? "light" : "dark");
        onClose();
      }}
    />
  );
}
