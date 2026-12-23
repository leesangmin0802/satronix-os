import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel } from "./components/ui/card";
import { Skeleton } from "./components/ui/skeleton";
import { ko } from "./messages";

export function CopyButton({
  value,
  label = ko.copy,
  variant = "ghost",
  size = "sm",
  className,
}: {
  value: string;
  label?: string;
  variant?: "ghost" | "outline";
  size?: "sm" | "default" | "lg";
  className?: string;
}) {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1600);
    return () => window.clearTimeout(timer);
  }, [copied]);

  async function handleCopy() {
    if (!value) return;
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(value);
      } else {
        const area = document.createElement("textarea");
        area.value = value;
        area.setAttribute("readonly", "");
        area.style.position = "fixed";
        area.style.opacity = "0";
        document.body.appendChild(area);
        area.select();
        document.execCommand("copy");
        document.body.removeChild(area);
      }
      setCopied(true);
    } catch {
      // Clipboard write unavailable in non-interactive environments.
    }
  }

  const buttonClass = className ?? (variant === "ghost" ? "copy-inline-btn" : undefined);

  return (
    <Button
      type="button"
      variant={variant}
      size={size}
      className={buttonClass}
      aria-label={copied ? ko.copied : `${label}: ${value}`}
      onClick={() => void handleCopy()}
    >
      {copied ? <Check size={variant === "ghost" ? 13 : 14} aria-hidden="true" /> : <Copy size={variant === "ghost" ? 13 : 14} aria-hidden="true" />}
      <span>{copied ? ko.copied : label}</span>
    </Button>
  );
}

export function PageSkeleton({ cards = 2, kpis = 3 }: { cards?: number; kpis?: number }) {
  return (
    <div className="page-skeleton" role="status" aria-label="불러오는 중">
      {kpis > 0 && (
        <div className="skeleton-kpi-grid" style={{ gridTemplateColumns: `repeat(${Math.min(kpis, 4)}, minmax(0, 1fr))` }}>
          {Array.from({ length: kpis }).map((_, idx) => (
            <Card key={idx}>
              <CardPanel className="docker-stat">
                <Skeleton className="h-3 w-20" />
                <Skeleton className="h-7 w-24" />
              </CardPanel>
            </Card>
          ))}
        </div>
      )}
      <div className="skeleton-card-stack">
        {Array.from({ length: cards }).map((_, idx) => (
          <Card key={idx} className="info-card">
            <CardHeader>
              <Skeleton className="h-5 w-40" />
            </CardHeader>
            <CardPanel className="grid gap-3">
              <Skeleton className="h-4 w-full" />
              <Skeleton className="h-4 w-5/6" />
              <Skeleton className="h-9 w-36" />
            </CardPanel>
          </Card>
        ))}
      </div>
    </div>
  );
}

export function StatusKpiStrip({
  items,
}: {
  items: { label: string; value: string | number; hint?: string }[];
}) {
  return (
    <section className="kpi-strip">
      {items.map((item, idx) => (
        <Card key={`${item.label}-${idx}`} className="kpi-card">
          <CardPanel className="kpi-stat">
            <span>{item.label}</span>
            <strong>{item.value}</strong>
            {item.hint && <small>{item.hint}</small>}
          </CardPanel>
        </Card>
      ))}
    </section>
  );
}
