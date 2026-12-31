import { useEffect, useState, useSyncExternalStore } from "react";
import { Check, CheckCircle2, Power, RefreshCw, RotateCw, Server } from "lucide-react";
import { brandLogoUrl } from "./brand";
import { Button } from "./components/ui/button";

export type PowerMode = "reboot" | "shutdown";
export type PowerPhase = "stopping" | "rebooting" | "online" | "halted";

export type PowerTransitionState = {
  action: PowerMode;
  hostname?: string;
  startedAt: number;
};

let currentTransition: PowerTransitionState | null = null;
const transitionListeners = new Set<() => void>();

function notifyListeners() {
  for (const fn of transitionListeners) fn();
}

export function subscribePowerTransition(listener: () => void): () => void {
  transitionListeners.add(listener);
  return () => {
    transitionListeners.delete(listener);
  };
}

export function getPowerTransition(): PowerTransitionState | null {
  return currentTransition;
}

export function isPowerTransitionActive(): boolean {
  return currentTransition !== null;
}

export function triggerPowerTransition(action: PowerMode, hostname?: string) {
  currentTransition = {
    action,
    hostname,
    startedAt: Date.now(),
  };
  notifyListeners();
}

export function clearPowerTransition() {
  currentTransition = null;
  notifyListeners();
}

function formatElapsed(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function PowerTransitionView({
  action,
  phase,
  hostname,
  elapsedSeconds,
  progressPercent,
  onReconnectNow,
}: {
  action: PowerMode;
  phase: PowerPhase;
  hostname?: string;
  elapsedSeconds: number;
  progressPercent: number;
  onReconnectNow?: () => void;
}) {
  const isReboot = action === "reboot";
  const pct = Math.max(4, Math.min(100, Math.round(progressPercent)));

  let title = "";
  let description = "";
  if (isReboot) {
    if (phase === "stopping") {
      title = "서버 재부팅을 준비하고 있습니다";
      description = "실행 중인 서비스와 마운트된 볼륨을 안전하게 정리한 뒤 시스템을 다시 시작합니다.";
    } else if (phase === "online") {
      title = "서버 재부팅이 완료되었습니다";
      description = "시스템이 정상적으로 시작되었습니다. 잠시 후 웹 관리 콘솔로 자동 이동합니다.";
    } else {
      title = "시스템 재부팅 중...";
      description = "커널 및 스토리지·네트워크 서비스를 다시 시작하고 있습니다. 서버가 응답하면 자동으로 재연결됩니다.";
    }
  } else {
    if (phase === "halted") {
      title = "시스템이 안전하게 종료되었습니다";
      description = "서버 전원이 꺼졌습니다. 다시 사용하려면 본체 또는 가상머신의 전원을 켠 뒤 재연결하세요.";
    } else {
      title = "시스템 종료 중...";
      description = "데이터 손실을 방지하기 위해 스토리지 동기화와 서비스 종료를 진행하고 있습니다.";
    }
  }

  const steps = isReboot
    ? [
        {
          label: "서비스 및 볼륨 안전 정리",
          state: phase === "stopping" ? "active" : "done",
        },
        {
          label: "시스템 커널 재시작 및 부팅",
          state: phase === "stopping" ? "pending" : phase === "rebooting" ? "active" : "done",
        },
        {
          label: "웹 관리 콘솔 자동 재연결",
          state: phase === "online" ? "done" : "pending",
        },
      ]
    : [
        {
          label: "실행 서비스 및 파일 공유 정리",
          state: phase === "stopping" ? "active" : "done",
        },
        {
          label: "스토리지 동기화 및 전원 차단",
          state: phase === "halted" ? "done" : "pending",
        },
      ];

  return (
    <div
      className="sx-power-screen"
      role="dialog"
      aria-modal="true"
      aria-live="polite"
      aria-label={title}
    >
      <div className="sx-power-card">
        <div className="sx-power-brand-row">
          <div className="sx-power-brand">
            <img src={brandLogoUrl} alt="SatronixOS" />
            <span>SatronixOS</span>
          </div>
          {hostname && (
            <span className="sx-power-host-badge">
              <Server size={13} aria-hidden="true" />
              {hostname}
            </span>
          )}
        </div>

        <div className="sx-power-hero">
          <div
            className={`sx-power-orb${
              phase === "online" ? " is-online" : phase === "halted" ? " is-halted" : " is-active"
            }`}
            aria-hidden="true"
          >
            {phase === "online" ? (
              <CheckCircle2 size={34} />
            ) : isReboot ? (
              <RotateCw size={32} className="sx-power-spin" />
            ) : (
              <Power size={32} />
            )}
          </div>

          <h1>{title}</h1>
          <p>{description}</p>
        </div>

        <div className="sx-power-progress-block">
          <div className="sx-power-progress-meta">
            <span>
              {phase === "online"
                ? "재연결 준비 완료"
                : phase === "halted"
                  ? "전원 종료 완료"
                  : `경과 시간 ${formatElapsed(elapsedSeconds)}`}
            </span>
            <strong>{pct}%</strong>
          </div>
          <div
            className="sx-update-progress-track sx-power-track"
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={pct}
          >
            <div
              className={`sx-update-progress-fill${phase === "online" ? " is-complete" : phase === "halted" ? " is-halted" : ""}`}
              style={{ width: `${pct}%` }}
            />
          </div>
        </div>

        <ol className="sx-power-steps">
          {steps.map((step) => (
            <li key={step.label} className={`sx-power-step is-${step.state}`}>
              <span className="sx-power-step-dot" aria-hidden="true">
                {step.state === "done" ? <Check size={12} strokeWidth={2.6} /> : null}
              </span>
              <span>{step.label}</span>
            </li>
          ))}
        </ol>

        {(phase === "halted" || (isReboot && elapsedSeconds >= 20 && phase !== "online")) && (
          <div className="sx-power-actions">
            <Button type="button" variant="outline" onClick={onReconnectNow}>
              <RefreshCw size={14} aria-hidden="true" />
              {phase === "halted" ? "서버 전원 켠 후 다시 연결" : "지금 다시 연결 확인"}
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}

export function PowerTransitionOverlay() {
  const transition = useSyncExternalStore(
    subscribePowerTransition,
    getPowerTransition,
    () => null,
  );
  const [phase, setPhase] = useState<PowerPhase>("stopping");
  const [elapsed, setElapsed] = useState(0);

  useEffect(() => {
    if (!transition) return;
    setPhase("stopping");
    setElapsed(0);
    let cancelled = false;
    let sawOffline = false;
    const started = transition.startedAt;

    const clock = window.setInterval(() => {
      if (!cancelled) {
        setElapsed(Math.max(0, Math.floor((Date.now() - started) / 1000)));
      }
    }, 1000);

    async function probe() {
      if (cancelled || !transition) return;
      const ageMs = Date.now() - started;
      try {
        const res = await fetch("/api/health", {
          cache: "no-store",
          signal: AbortSignal.timeout(1600),
        });
        const ok = res.ok;
        if (cancelled) return;

        if (!ok) {
          sawOffline = true;
          setPhase(transition.action === "reboot" ? "rebooting" : "halted");
          return;
        }

        // Server responded 200 OK.
        if (transition.action === "reboot") {
          // Wait until we've either observed downtime or passed initial shutdown delay (6.5s).
          if (sawOffline || ageMs >= 6500) {
            setPhase("online");
            window.setTimeout(() => {
              if (!cancelled) {
                clearPowerTransition();
                window.location.reload();
              }
            }, 1000);
          } else if (ageMs >= 3000) {
            setPhase("rebooting");
          }
        } else {
          if (ageMs >= 8000) {
            setPhase("halted");
          }
        }
      } catch {
        if (cancelled) return;
        sawOffline = true;
        if (transition.action === "reboot") {
          setPhase("rebooting");
        } else if (ageMs >= 3500) {
          setPhase("halted");
        }
      }
    }

    const poller = window.setInterval(() => void probe(), 1800);
    const initial = window.setTimeout(() => void probe(), 1500);

    return () => {
      cancelled = true;
      window.clearInterval(clock);
      window.clearInterval(poller);
      window.clearTimeout(initial);
    };
  }, [transition]);

  if (!transition) return null;

  let progress = 16;
  if (transition.action === "reboot") {
    if (phase === "online") {
      progress = 100;
    } else if (phase === "stopping") {
      progress = Math.min(28, 12 + elapsed * 4);
    } else {
      // Smoothly approach 92% over ~35s while waiting for server boot.
      progress = Math.min(92, Math.round(30 + 62 * (1 - Math.exp(-elapsed / 16))));
    }
  } else {
    if (phase === "halted") {
      progress = 100;
    } else {
      progress = Math.min(90, 20 + elapsed * 12);
    }
  }

  return (
    <PowerTransitionView
      action={transition.action}
      phase={phase}
      hostname={transition.hostname}
      elapsedSeconds={elapsed}
      progressPercent={progress}
      onReconnectNow={() => {
        clearPowerTransition();
        window.location.reload();
      }}
    />
  );
}
