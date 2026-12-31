import { useEffect, useMemo, useRef, useState } from "react";
import {
  Bell,
  BellOff,
  CheckCircle2,
  ChevronRight,
  CircleAlert,
  Info,
  KeyRound,
  LogOut,
  Menu,
  Power,
  RefreshCw,
  RotateCw,
  ScrollText,
  Search,
  Server,
  Shield,
  TerminalSquare,
  User,
  X,
} from "lucide-react";
import { PowerDialog } from "./system-controls";
import { ThemePresetMenu } from "./theme";
import { groupLabelForPage, pages, type Page } from "./navigation";
import type { ConnectionState } from "./server-status";
import type { DashboardOverview, SystemAlertItem } from "./dashboard";
import type { SmartView } from "./smart";
import type { AdminActions } from "./auth";
import { ko } from "./messages";

type AlertFilter = "all" | "critical" | "warning" | "info" | "dismissed";

type NormalizedAlert = {
  id: string;
  severity: "critical" | "warning" | "info";
  category: string;
  title: string;
  detail?: string;
  href?: string;
  timestamp?: string;
};

const dismissedStorageKey = "satronix-dismissed-alerts";

function readDismissedIds(): string[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(dismissedStorageKey);
    const parsed = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function writeDismissedIds(ids: string[]) {
  try {
    window.localStorage.setItem(dismissedStorageKey, JSON.stringify(ids));
  } catch {
    // Ignore storage write errors.
  }
}

export function buildUnifiedAlerts(
  connection: ConnectionState,
  overview: DashboardOverview | null | undefined,
  smart?: SmartView,
): NormalizedAlert[] {
  const list: NormalizedAlert[] = [];
  if (connection === "unavailable") {
    list.push({
      id: "conn-unavailable",
      severity: "critical",
      category: "SYSTEM",
      title: ko.connectionAlert,
      detail: "서버 상태 API 응답이 일시적으로 지연되고 있습니다.",
    });
  }
  if (overview?.security?.rebootRequired) {
    list.push({
      id: "sec-reboot-required",
      severity: "warning",
      category: "SYSTEM",
      title: ko.dashboardRebootAlertTitle,
      detail: overview.security.rebootPackages.length > 0 ? overview.security.rebootPackages.join(", ") : undefined,
      href: "#/maintenance/updates",
    });
  }
  if (overview?.security && overview.security.securityPendingCount > 0) {
    list.push({
      id: "sec-pending-updates",
      severity: "warning",
      category: "SECURITY",
      title: `${ko.dashboardSecurityUpdatesAlert} ${overview.security.securityPendingCount}${ko.itemCount}`,
      href: "#/maintenance/updates",
    });
  }
  if (overview?.security && overview.security.fixableCveCount > 0) {
    list.push({
      id: "sec-fixable-cve",
      severity: "critical",
      category: "SECURITY",
      title: `${ko.dashboardFixableCveAlert} ${overview.security.fixableCveCount}${ko.itemCount}`,
      href: "#/connectivity/security",
    });
  }
  for (const report of smart?.snapshot?.reports ?? []) {
    if (report.state === "warning" || report.state === "failing") {
      const dev = report.disk?.device || "disk";
      list.push({
        id: `smart-${dev}`,
        severity: report.state === "failing" ? "critical" : "warning",
        category: "STORAGE",
        title: `SMART ${report.state === "failing" ? "위험" : "주의"}: ${dev}`,
        detail: report.reasons?.join(", ") || report.disk?.serial || undefined,
        href: "#/storage/disks",
      });
    }
  }
  for (const item of (overview?.alerts ?? []) as SystemAlertItem[]) {
    list.push({
      id: item.id,
      severity: item.severity === "error" ? "critical" : item.severity === "warning" ? "warning" : "info",
      category: (item.category || "SYSTEM").toUpperCase(),
      title: item.title,
      detail: item.detail,
      href: item.href,
      timestamp: item.timestamp,
    });
  }
  return list;
}

export function ConsoleTopbar({
  page,
  sidebarExpanded,
  onToggleSidebar,
  onOpenSearch,
  hostname,
  connection,
  overview,
  smart,
  alertsOpen,
  onToggleAlerts,
  admin,
  onSessionExpired,
}: {
  page: Page;
  sidebarExpanded: boolean;
  onToggleSidebar: () => void;
  onOpenSearch: () => void;
  hostname?: string;
  connection: ConnectionState;
  overview?: DashboardOverview | null;
  smart?: SmartView;
  alertsOpen: boolean;
  onToggleAlerts: () => void;
  admin: AdminActions;
  onSessionExpired: () => void;
}) {
  const [userMenuOpen, setUserMenuOpen] = useState(false);
  const [powerModal, setPowerModal] = useState<{ open: boolean; action: "reboot" | "shutdown" }>({
    open: false,
    action: "reboot",
  });
  const userMenuRef = useRef<HTMLDivElement>(null);
  const allAlerts = useMemo(() => buildUnifiedAlerts(connection, overview, smart), [connection, overview, smart]);
  const [dismissed, setDismissed] = useState<string[]>(readDismissedIds);

  useEffect(() => {
    const sync = () => setDismissed(readDismissedIds());
    window.addEventListener("satronix-alerts-sync", sync);
    return () => window.removeEventListener("satronix-alerts-sync", sync);
  }, []);

  useEffect(() => {
    if (!userMenuOpen) return;
    function onDocClick(e: MouseEvent) {
      if (userMenuRef.current && !userMenuRef.current.contains(e.target as Node)) setUserMenuOpen(false);
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") setUserMenuOpen(false);
    }
    document.addEventListener("mousedown", onDocClick);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDocClick);
      window.removeEventListener("keydown", onKey);
    };
  }, [userMenuOpen]);

  const activeAlerts = allAlerts.filter((a) => !dismissed.includes(a.id));
  const hasCritical = activeAlerts.some((a) => a.severity === "critical");
  const hasWarning = activeAlerts.some((a) => a.severity === "warning");

  return (
    <>
      <header className="sx-topbar" aria-label="상단 제어 바">
        <div className="sx-topbar-left">
          <button
            id="sidenavToggle"
            type="button"
            className="sx-topbar-icon-btn"
            aria-label={sidebarExpanded ? ko.collapseSidebar : ko.expandSidebar}
            aria-expanded={sidebarExpanded}
            onClick={onToggleSidebar}
          >
            <Menu size={20} aria-hidden="true" />
          </button>

          <button
            type="button"
            className="sx-global-search-box"
            onClick={onOpenSearch}
            aria-label={ko.cmdTitle}
          >
            <Search size={15} className="sx-global-search-icon" aria-hidden="true" />
            <span className="sx-global-search-placeholder">메뉴 · 기능 검색</span>
            <kbd className="sx-global-search-kbd">⌘K</kbd>
          </button>

          {hostname && (
            <div className="sx-topbar-hostname">
              <Server size={14} aria-hidden="true" />
              <span className="sx-hostname-text">{hostname}</span>
              {connection === "unavailable" && (
                <span className="sx-conn-offline-pill">연결 끊김</span>
              )}
            </div>
          )}
        </div>

        <div className="sx-topbar-right">
          {overview?.security?.rebootRequired && (
            <a
              href="#/maintenance/updates"
              className="sx-topbar-icon-btn sx-topbar-warn"
              aria-label={ko.dashboardRebootAlertTitle}
            >
              <RefreshCw size={17} aria-hidden="true" />
            </a>
          )}

          <a
            href="#/connectivity/terminal"
            className={`sx-topbar-icon-btn${page === "terminal" ? " active" : ""}`}
            aria-label="웹 터미널 및 SSH 관리"
          >
            <TerminalSquare size={17} aria-hidden="true" />
          </a>

          <ThemePresetMenu inTopbar />

          <button
            type="button"
            className={`sx-topbar-icon-btn sx-alerts-trigger${hasCritical ? " severity-critical" : hasWarning ? " severity-warning" : ""}`}
            aria-label={ko.notifications}
            aria-expanded={alertsOpen}
            onClick={onToggleAlerts}
          >
            <Bell size={18} aria-hidden="true" />
            {activeAlerts.length > 0 && (
              <span className="sx-topbar-badge">{activeAlerts.length}</span>
            )}
          </button>

          <div className="sx-menu-anchor" ref={userMenuRef}>
            <button
              type="button"
              className="sx-topbar-user-btn"
              aria-label="프로필 및 전원 메뉴"
              aria-expanded={userMenuOpen}
              onClick={() => setUserMenuOpen((v) => !v)}
            >
              <User size={16} aria-hidden="true" />
              <span className="sx-topbar-username">{admin.session.username || "admin"}</span>
            </button>
            {userMenuOpen && (
              <div className="sx-dropdown-menu" role="menu">
                <div className="sx-dropdown-header">
                  계정: <strong>{admin.session.username || "admin"}</strong>
                </div>
                <a
                  href="#/files/users"
                  role="menuitem"
                  className="sx-dropdown-item"
                  onClick={() => setUserMenuOpen(false)}
                >
                  <KeyRound size={15} aria-hidden="true" />
                  <span>계정 및 권한 설정</span>
                </a>
                <div className="sx-dropdown-divider" role="separator" />
                <button
                  type="button"
                  role="menuitem"
                  className="sx-dropdown-item"
                  onClick={() => {
                    setUserMenuOpen(false);
                    setPowerModal({ open: true, action: "reboot" });
                  }}
                >
                  <RotateCw size={15} aria-hidden="true" />
                  <span>{ko.powerReboot}</span>
                </button>
                <button
                  type="button"
                  role="menuitem"
                  className="sx-dropdown-item sx-dropdown-danger"
                  onClick={() => {
                    setUserMenuOpen(false);
                    setPowerModal({ open: true, action: "shutdown" });
                  }}
                >
                  <Power size={15} aria-hidden="true" />
                  <span>{ko.powerShutdown}</span>
                </button>
                <div className="sx-dropdown-divider" role="separator" />
                <button
                  type="button"
                  role="menuitem"
                  className="sx-dropdown-item"
                  onClick={() => {
                    setUserMenuOpen(false);
                    void admin.onLogout();
                  }}
                >
                  <LogOut size={15} aria-hidden="true" />
                  <span>{ko.logout}</span>
                </button>
              </div>
            )}
          </div>
        </div>
      </header>

      <PowerDialog
        open={powerModal.open}
        onOpenChange={(open) => setPowerModal((prev) => ({ ...prev, open }))}
        initialAction={powerModal.action}
        hideTrigger
        hostname={hostname}
        onSessionExpired={onSessionExpired}
      />
    </>
  );
}

export function ConsoleAlertsDrawer({
  open,
  onClose,
  connection,
  overview,
  smart,
}: {
  open: boolean;
  onClose: () => void;
  connection: ConnectionState;
  overview?: DashboardOverview | null;
  smart?: SmartView;
}) {
  const [filter, setFilter] = useState<AlertFilter>("all");
  const [dismissed, setDismissed] = useState<string[]>(readDismissedIds);

  useEffect(() => {
    if (!open) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") onClose();
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  function updateDismissed(next: string[]) {
    setDismissed(next);
    writeDismissedIds(next);
    if (typeof window !== "undefined") {
      window.dispatchEvent(new Event("satronix-alerts-sync"));
    }
  }

  const allAlerts = useMemo(() => buildUnifiedAlerts(connection, overview, smart), [connection, overview, smart]);
  const unread = allAlerts.filter((a) => !dismissed.includes(a.id));
  const dismissedList = allAlerts.filter((a) => dismissed.includes(a.id));

  const counts = {
    all: unread.length,
    critical: unread.filter((a) => a.severity === "critical").length,
    warning: unread.filter((a) => a.severity === "warning").length,
    info: unread.filter((a) => a.severity === "info").length,
    dismissed: dismissedList.length,
  };

  const visible =
    filter === "dismissed"
      ? dismissedList
      : filter === "all"
        ? unread
        : unread.filter((a) => a.severity === filter);

  const grouped = useMemo(() => {
    const map = new Map<string, NormalizedAlert[]>();
    for (const item of visible) {
      const list = map.get(item.category) ?? [];
      list.push(item);
      map.set(item.category, list);
    }
    return Array.from(map.entries());
  }, [visible]);

  const categoryNames: Record<string, string> = {
    STORAGE: ko.alertCategoryStorage,
    SECURITY: ko.alertCategorySecurity,
    SERVICE: ko.alertCategoryService,
    SYSTEM: ko.alertCategorySystem,
  };

  return (
    <>
      <div
        className={`sx-alert-backdrop${open ? " visible" : ""}`}
        aria-hidden="true"
        onClick={onClose}
      />
      <aside
        className={`sx-alert-drawer${open ? " open" : ""}`}
        aria-label={ko.notifications}
        aria-hidden={!open}
      >
        <div className="sx-alert-header">
          <h3>{ko.notifications}</h3>
          <div className="sx-alert-header-actions">
            <a href="#/system/logs" className="sx-topbar-icon-btn" onClick={onClose} aria-label={ko.logCenter}>
              <ScrollText size={16} aria-hidden="true" />
            </a>
            <button type="button" className="sx-topbar-icon-btn" onClick={onClose} aria-label={ko.close}>
              <X size={18} aria-hidden="true" />
            </button>
          </div>
        </div>

        <div className="sx-severity-filters" role="tablist">
          {(
            [
              { id: "all", label: "전체", count: counts.all },
              { id: "critical", label: ko.alertSeverityError, count: counts.critical },
              { id: "warning", label: ko.alertSeverityWarning, count: counts.warning },
              { id: "info", label: ko.alertSeverityInfo, count: counts.info },
              { id: "dismissed", label: "해제됨", count: counts.dismissed },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={filter === tab.id}
              className={`sx-filter-btn${filter === tab.id ? " active" : ""}`}
              onClick={() => setFilter(tab.id)}
            >
              <span>{tab.label}</span>
              <span className="count">{tab.count}</span>
            </button>
          ))}
        </div>

        <div className="sx-alert-body">
          {grouped.length === 0 ? (
            <div className="sx-no-alerts">
              <BellOff size={46} aria-hidden="true" />
              <h4>{filter === "dismissed" ? "해제된 알림이 없습니다." : ko.alertsNoneOther}</h4>
            </div>
          ) : (
            grouped.map(([category, items]) => (
              <div key={category} className="sx-alert-category">
                <div className="sx-alert-category-head">
                  <Shield size={14} aria-hidden="true" />
                  <h4>{categoryNames[category] ?? category}</h4>
                  <span className="cat-count">{items.length}</span>
                </div>
                <div className="sx-alert-items">
                  {items.map((item) => {
                    const SevIcon = item.severity === "info" ? Info : CircleAlert;
                    const isDismissed = dismissed.includes(item.id);
                    return (
                      <div key={item.id} className={`sx-alert-card sev-${item.severity}`}>
                        <SevIcon size={18} className="sx-alert-sev-icon" aria-hidden="true" />
                        <div className="sx-alert-copy">
                          <strong>{item.title}</strong>
                          {item.detail && <p>{item.detail}</p>}
                          <div className="sx-alert-links">
                            {item.href && (
                              <a href={item.href} onClick={onClose}>
                                {ko.alertInspectAction} →
                              </a>
                            )}
                            <button
                              type="button"
                              onClick={() =>
                                updateDismissed(
                                  isDismissed
                                    ? dismissed.filter((id) => id !== item.id)
                                    : [...dismissed, item.id],
                                )
                              }
                            >
                              {isDismissed ? "다시 열기" : "알림 해제"}
                            </button>
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            ))
          )}
        </div>

        {filter !== "dismissed" && unread.length > 0 && (
          <button
            type="button"
            className="sx-alert-footer-btn"
            onClick={() => updateDismissed(Array.from(new Set([...dismissed, ...unread.map((a) => a.id)])))}
          >
            <CheckCircle2 size={14} aria-hidden="true" />
            모든 알림 해제 ({unread.length})
          </button>
        )}
        {filter === "dismissed" && dismissedList.length > 0 && (
          <button
            type="button"
            className="sx-alert-footer-btn"
            onClick={() => updateDismissed([])}
          >
            해제된 알림 모두 복원
          </button>
        )}
      </aside>
    </>
  );
}

export function ConsoleBreadcrumb({ page }: { page: Page }) {
  if (page === "dashboard") return null;
  const group = groupLabelForPage(page);
  const current = pages[page].label;
  return (
    <nav className="sx-breadcrumb-bar" aria-label="현재 위치">
      <ol className="sx-breadcrumb-list">
        <li>
          <a href="#/dashboard">{ko.dashboard}</a>
        </li>
        {group && (
          <li>
            <ChevronRight size={12} aria-hidden="true" />
            <span>{group}</span>
          </li>
        )}
        <li aria-current="page">
          <ChevronRight size={12} aria-hidden="true" />
          <strong>{current}</strong>
        </li>
      </ol>
    </nav>
  );
}

export function useGlobalOverview(enabled: boolean): {
  overview: DashboardOverview | null;
  reload: () => void;
} {
  const [overview, setOverview] = useState<DashboardOverview | null>(null);
  const loadRef = useRef<() => Promise<void>>(async () => {});

  loadRef.current = async () => {
    try {
      const res = await fetch("/api/system/overview", {
        cache: "no-store",
        signal: AbortSignal.timeout(4000),
      });
      if (!res.ok) return;
      const data = (await res.json()) as DashboardOverview;
      if (data?.services) setOverview(data);
    } catch {
      // Ignore transient polling failure.
    }
  };

  useEffect(() => {
    if (!enabled) return;
    let stopped = false;
    async function tick() {
      if (!stopped) await loadRef.current();
    }
    void tick();
    const timer = window.setInterval(() => void tick(), 5000);
    return () => {
      stopped = true;
      window.clearInterval(timer);
    };
  }, [enabled]);

  return { overview, reload: () => void loadRef.current() };
}
