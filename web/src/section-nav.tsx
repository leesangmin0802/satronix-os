import { pages, type Page } from "./navigation";
import { ko } from "./messages";

type SectionTab = {
  key: string;
  label: string;
  href: string;
  active: boolean;
};

type SectionGroup = {
  ariaLabel: string;
  items: Page[];
};

const groups: SectionGroup[] = [
  { ariaLabel: ko.storage, items: ["disks", "volumes", "raid", "external-devices"] },
  { ariaLabel: ko.fileSharing, items: ["shares", "file-services", "users", "file-manager"] },
  { ariaLabel: ko.connectivity, items: ["network", "security", "terminal"] },
  { ariaLabel: ko.updateBackup, items: ["data-backup", "settings-backup"] },
  { ariaLabel: ko.system, items: ["system-info", "logs", "region", "updates", "system-reset"] },
];

export function SectionNavTabs({
  ariaLabel,
  tabs,
}: {
  ariaLabel: string;
  tabs: SectionTab[];
}) {
  return (
    <nav className="section-nav" aria-label={ariaLabel}>
      <div className="section-nav-track">
        {tabs.map((tab) => (
          <a
            key={tab.key}
            href={tab.href}
            className={`section-nav-item${tab.active ? " active" : ""}`}
            aria-current={tab.active ? "page" : undefined}
          >
            {tab.label}
          </a>
        ))}
      </div>
    </nav>
  );
}

export function SectionNav({ page }: { page: Page }) {
  const group = groups.find((entry) => entry.items.includes(page));
  if (!group) return null;
  const tabs: SectionTab[] = group.items.map((item) => ({
    key: item,
    label: pages[item].label,
    href: pages[item].path,
    active: item === page,
  }));
  return <SectionNavTabs ariaLabel={group.ariaLabel} tabs={tabs} />;
}

export function PackageSectionNav({ active }: { active: "packages" | "containers" | "webserver" }) {
  return (
    <SectionNavTabs
      ariaLabel={ko.packages}
      tabs={[
        { key: "packages", label: ko.packages, href: "#/packages", active: active === "packages" },
        { key: "containers", label: ko.containersTitle, href: "#/packages/containers", active: active === "containers" },
        { key: "webserver", label: "웹 서버", href: "#/packages/webserver", active: active === "webserver" },
      ]}
    />
  );
}
