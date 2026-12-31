import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ClipboardEvent,
  type FormEvent,
  type KeyboardEvent,
} from "react";
import { Eraser, LockKeyhole, PlugZap, PowerOff, Terminal } from "lucide-react";
import { Badge } from "./components/ui/badge";
import { Button } from "./components/ui/button";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { Input } from "./components/ui/input";
import { ko } from "./messages";

type CellStyle = {
  fg?: string;
  bg?: string;
  bold?: boolean;
  dim?: boolean;
};

type TermCell = {
  ch: string;
  style?: CellStyle;
};

type TermBuffer = {
  lines: TermCell[][];
  row: number;
  col: number;
  style: CellStyle;
};

const ANSI_COLORS: Record<number, string> = {
  30: "#1e293b",
  31: "#f87171",
  32: "#4ade80",
  33: "#facc15",
  34: "#60a5fa",
  35: "#c084fc",
  36: "#22d3ee",
  37: "#e2e8f0",
  90: "#64748b",
  91: "#fca5a5",
  92: "#86efac",
  93: "#fde047",
  94: "#93c5fd",
  95: "#d8b4fe",
  96: "#67e8f9",
  97: "#ffffff",
};

const ANSI_BG_COLORS: Record<number, string> = {
  40: "#0f172a",
  41: "#7f1d1d",
  42: "#14532d",
  43: "#713f12",
  44: "#1e3a8a",
  45: "#581c87",
  46: "#164e63",
  47: "#cbd5e1",
  100: "#334155",
  101: "#991b1b",
  102: "#166534",
  103: "#854d0e",
  104: "#1d4ed8",
  105: "#7e22ce",
  106: "#0e7490",
  107: "#f8fafc",
};

function color256(idx: number): string {
  if (idx < 0 || idx > 255) return "#e2e8f0";
  const basic = [
    "#1e293b", "#f87171", "#4ade80", "#facc15", "#60a5fa", "#c084fc", "#22d3ee", "#e2e8f0",
    "#64748b", "#fca5a5", "#86efac", "#fde047", "#93c5fd", "#d8b4fe", "#67e8f9", "#ffffff",
  ];
  if (idx < 16) return basic[idx];
  if (idx >= 232) {
    const v = 8 + (idx - 232) * 10;
    return `rgb(${v},${v},${v})`;
  }
  const n = idx - 16;
  const r = Math.floor(n / 36);
  const g = Math.floor((n % 36) / 6);
  const b = n % 6;
  const conv = (x: number) => (x === 0 ? 0 : 55 + x * 40);
  return `rgb(${conv(r)},${conv(g)},${conv(b)})`;
}

function emptyBuffer(): TermBuffer {
  return { lines: [[]], row: 0, col: 0, style: {} };
}

function applySGR(params: number[], current: CellStyle): CellStyle {
  let next: CellStyle = { ...current };
  const codes = params.length === 0 ? [0] : params;
  for (let i = 0; i < codes.length; i++) {
    const code = codes[i];
    if (code === 0) {
      next = {};
    } else if (code === 1) {
      next.bold = true;
    } else if (code === 2) {
      next.dim = true;
    } else if (code === 22) {
      next.bold = false;
      next.dim = false;
    } else if (code === 39) {
      delete next.fg;
    } else if (code === 49) {
      delete next.bg;
    } else if (ANSI_COLORS[code]) {
      next.fg = ANSI_COLORS[code];
    } else if (ANSI_BG_COLORS[code]) {
      next.bg = ANSI_BG_COLORS[code];
    } else if (code === 38 && codes[i + 1] === 5 && codes[i + 2] != null) {
      next.fg = color256(codes[i + 2]);
      i += 2;
    } else if (code === 48 && codes[i + 1] === 5 && codes[i + 2] != null) {
      next.bg = color256(codes[i + 2]);
      i += 2;
    } else if (code === 38 && codes[i + 1] === 2 && codes[i + 4] != null) {
      next.fg = `rgb(${codes[i + 2]},${codes[i + 3]},${codes[i + 4]})`;
      i += 4;
    } else if (code === 48 && codes[i + 1] === 2 && codes[i + 4] != null) {
      next.bg = `rgb(${codes[i + 2]},${codes[i + 3]},${codes[i + 4]})`;
      i += 4;
    }
  }
  return next;
}

function feedTerminal(prev: TermBuffer, chunk: string): TermBuffer {
  const lines = prev.lines.map((line) => [...line]);
  let row = prev.row;
  let col = prev.col;
  let style: CellStyle = { ...prev.style };

  const ensureRow = (r: number) => {
    while (lines.length <= r) lines.push([]);
  };

  let i = 0;
  while (i < chunk.length) {
    const ch = chunk[i];
    if (ch === "\x1b") {
      // OSC sequence: ESC ] ... (BEL or ESC \)
      if (chunk[i + 1] === "]") {
        i += 2;
        while (i < chunk.length) {
          if (chunk[i] === "\x07") {
            i++;
            break;
          }
          if (chunk[i] === "\x1b" && chunk[i + 1] === "\\") {
            i += 2;
            break;
          }
          i++;
        }
        continue;
      }
      // CSI sequence: ESC [
      if (chunk[i + 1] === "[") {
        i += 2;
        let raw = "";
        while (i < chunk.length && !/[A-Za-z@`]/.test(chunk[i])) {
          raw += chunk[i];
          i++;
        }
        const finalChar = chunk[i] || "";
        i++;
        const cleanRaw = raw.replace(/^[?>=!]/, "");
        const nums = cleanRaw === "" ? [] : cleanRaw.split(";").map((s) => Number.parseInt(s || "0", 10) || 0);
        const n1 = nums[0] || 1;

        if (finalChar === "m") {
          style = applySGR(nums, style);
        } else if (finalChar === "J") {
          const mode = nums[0] || 0;
          if (mode === 2 || mode === 3) {
            lines.splice(0, lines.length, []);
            row = 0;
            col = 0;
          } else if (mode === 0) {
            ensureRow(row);
            lines[row] = lines[row].slice(0, col);
            lines.splice(row + 1);
          }
        } else if (finalChar === "K") {
          const mode = nums[0] || 0;
          ensureRow(row);
          if (mode === 0) {
            lines[row] = lines[row].slice(0, col);
          } else if (mode === 2) {
            lines[row] = [];
          }
        } else if (finalChar === "H" || finalChar === "f") {
          row = Math.max(0, (nums[0] || 1) - 1);
          col = Math.max(0, (nums[1] || 1) - 1);
          ensureRow(row);
        } else if (finalChar === "G") {
          col = Math.max(0, (nums[0] || 1) - 1);
        } else if (finalChar === "C") {
          col += n1;
        } else if (finalChar === "D") {
          col = Math.max(0, col - n1);
        } else if (finalChar === "A") {
          row = Math.max(0, row - n1);
        } else if (finalChar === "B") {
          row += n1;
          ensureRow(row);
        } else if (finalChar === "P") {
          ensureRow(row);
          lines[row].splice(col, n1);
        } else if (finalChar === "@") {
          ensureRow(row);
          const blanks = Array.from({ length: n1 }, () => ({ ch: " " }));
          lines[row].splice(col, 0, ...blanks);
        }
        continue;
      }
      i += 2;
      continue;
    }

    if (ch === "\r") {
      col = 0;
      i++;
      continue;
    }
    if (ch === "\n") {
      row += 1;
      ensureRow(row);
      i++;
      continue;
    }
    if (ch === "\b" || ch === "\x7f") {
      col = Math.max(0, col - 1);
      i++;
      continue;
    }
    if (ch === "\x07") {
      i++;
      continue;
    }
    if (ch === "\t") {
      const spaces = 8 - (col % 8);
      ensureRow(row);
      for (let s = 0; s < spaces; s++) {
        while (lines[row].length < col) lines[row].push({ ch: " " });
        lines[row][col] = { ch: " ", style };
        col++;
      }
      i++;
      continue;
    }
    if (ch.charCodeAt(0) < 32) {
      i++;
      continue;
    }

    ensureRow(row);
    while (lines[row].length < col) lines[row].push({ ch: " " });
    const hasStyle = style.fg || style.bg || style.bold || style.dim;
    lines[row][col] = hasStyle ? { ch, style: { ...style } } : { ch };
    col += 1;
    i++;
  }

  // Cap scrollback at 600 lines
  if (lines.length > 600) {
    const excess = lines.length - 600;
    lines.splice(0, excess);
    row = Math.max(0, row - excess);
  }
  return { lines, row, col, style };
}

export function WebTerminalCard({ onSessionExpired }: { onSessionExpired?: () => void }) {
  const [state, setState] = useState<"locked" | "connecting" | "connected" | "closed">("locked");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [buffer, setBuffer] = useState<TermBuffer>(emptyBuffer);
  const wsRef = useRef<WebSocket | null>(null);
  const screenRef = useRef<HTMLDivElement | null>(null);
  const hiddenInputRef = useRef<HTMLTextAreaElement | null>(null);

  const disconnect = useCallback(() => {
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    setState("locked");
  }, []);

  useEffect(() => {
    return () => {
      wsRef.current?.close();
    };
  }, []);

  useEffect(() => {
    if (screenRef.current) {
      screenRef.current.scrollTop = screenRef.current.scrollHeight;
    }
  }, [buffer]);

  const sendInput = useCallback((data: string) => {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN || !data) return;
    ws.send(JSON.stringify({ type: "input", data }));
  }, []);

  async function unlockAndConnect(event: FormEvent) {
    event.preventDefault();
    if (!password) return;
    setState("connecting");
    setError("");
    try {
      const res = await fetch("/api/system/terminal/ticket", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Satronix-Request": "1" },
        body: JSON.stringify({ currentPassword: password }),
      });
      setPassword("");
      if (res.status === 401) {
        onSessionExpired?.();
        return;
      }
      if (!res.ok) {
        const body = (await res.json().catch(() => null)) as { code?: string } | null;
        if (body?.code === "power_password_invalid") {
          setError(ko.powerPasswordInvalid);
        } else if (body?.code === "login_locked") {
          setError(ko.loginLocked);
        } else {
          setError("웹 터미널 세션을 시작하지 못했습니다.");
        }
        setState("locked");
        return;
      }
      const { ticket } = (await res.json()) as { ticket: string };
      const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(`${proto}//${window.location.host}/api/system/terminal/ws?ticket=${encodeURIComponent(ticket)}`);
      wsRef.current = ws;
      setBuffer(emptyBuffer());

      ws.onopen = () => {
        setState("connected");
        const cols = screenRef.current ? Math.max(60, Math.floor((screenRef.current.clientWidth - 28) / 8.2)) : 96;
        ws.send(JSON.stringify({ type: "resize", cols, rows: 26 }));
        window.requestAnimationFrame(() => hiddenInputRef.current?.focus());
      };

      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(String(ev.data)) as { type?: string; data?: string; code?: number };
          if (msg.type === "output" && typeof msg.data === "string") {
            setBuffer((prev) => feedTerminal(prev, msg.data!));
          } else if (msg.type === "exit") {
            setBuffer((prev) => feedTerminal(prev, `\r\n[세션이 종료되었습니다 · 코드 ${msg.code ?? 0}]\r\n`));
            setState("closed");
          }
        } catch {
          // Ignore malformed frame.
        }
      };

      ws.onclose = () => {
        setState((cur) => (cur === "connected" ? "closed" : cur === "connecting" ? "locked" : cur));
      };

      ws.onerror = () => {
        setError("웹 터미널 연결이 중단되었습니다.");
      };
    } catch {
      setPassword("");
      setError("웹 터미널 서버에 연결할 수 없습니다.");
      setState("locked");
    }
  }

  function handleKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (state !== "connected") return;
    if (e.nativeEvent.isComposing) return;

    if (e.ctrlKey && !e.metaKey && !e.altKey) {
      const k = e.key.toLowerCase();
      if (k === "c") {
        // If user hasn't selected text, send SIGINT (\x03)
        const sel = window.getSelection()?.toString();
        if (!sel) {
          e.preventDefault();
          sendInput("\x03");
          return;
        }
      } else if (k === "d") {
        e.preventDefault();
        sendInput("\x04");
        return;
      } else if (k === "l") {
        e.preventDefault();
        sendInput("\x0c");
        return;
      } else if (k === "u") {
        e.preventDefault();
        sendInput("\x15");
        return;
      } else if (k === "w") {
        e.preventDefault();
        sendInput("\x17");
        return;
      } else if (k === "a") {
        e.preventDefault();
        sendInput("\x01");
        return;
      } else if (k === "e") {
        e.preventDefault();
        sendInput("\x05");
        return;
      }
    }

    switch (e.key) {
      case "Enter":
        e.preventDefault();
        sendInput("\r");
        break;
      case "Backspace":
        e.preventDefault();
        sendInput("\x7f");
        break;
      case "Tab":
        e.preventDefault();
        sendInput("\t");
        break;
      case "Escape":
        e.preventDefault();
        sendInput("\x1b");
        break;
      case "ArrowUp":
        e.preventDefault();
        sendInput("\x1b[A");
        break;
      case "ArrowDown":
        e.preventDefault();
        sendInput("\x1b[B");
        break;
      case "ArrowRight":
        e.preventDefault();
        sendInput("\x1b[C");
        break;
      case "ArrowLeft":
        e.preventDefault();
        sendInput("\x1b[D");
        break;
      case "Home":
        e.preventDefault();
        sendInput("\x1b[H");
        break;
      case "End":
        e.preventDefault();
        sendInput("\x1b[F");
        break;
      case "Delete":
        e.preventDefault();
        sendInput("\x1b[3~");
        break;
      default:
        if (e.key.length === 1 && !e.ctrlKey && !e.metaKey) {
          e.preventDefault();
          sendInput(e.key);
        }
        break;
    }
  }

  function handlePaste(e: ClipboardEvent<HTMLTextAreaElement>) {
    if (state !== "connected") return;
    const text = e.clipboardData.getData("text");
    if (text) {
      e.preventDefault();
      sendInput(text.replace(/\r?\n/g, "\r"));
    }
  }

  return (
    <Card className="info-card sx-web-terminal-card">
      <CardHeader className="sx-widget-card-header">
        <CardTitle render={<h2 />}>
          <Terminal size={18} aria-hidden="true" />
          웹 터미널 (브라우저 셸)
        </CardTitle>
        <div className="flex items-center gap-2">
          <Badge variant={state === "connected" ? "success" : "outline"}>
            {state === "connected" ? "세션 연결됨" : state === "connecting" ? "연결 중..." : "대기 중"}
          </Badge>
          {state === "connected" && (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  setBuffer(emptyBuffer());
                  sendInput("\x0c");
                  hiddenInputRef.current?.focus();
                }}
              >
                <Eraser size={13} aria-hidden="true" />
                화면 지우기
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={disconnect}>
                <PowerOff size={13} aria-hidden="true" />
                세션 종료
              </Button>
            </>
          )}
          {state === "closed" && (
            <Button type="button" variant="outline" size="sm" onClick={() => setState("locked")}>
              <PlugZap size={13} aria-hidden="true" />
              다시 연결
            </Button>
          )}
        </div>
      </CardHeader>

      <CardPanel>
        {state === "locked" || state === "connecting" ? (
          <form className="sx-terminal-unlock" onSubmit={unlockAndConnect}>
            <div className="sx-terminal-unlock-head">
              <span className="sx-terminal-lock-icon">
                <LockKeyhole size={18} aria-hidden="true" />
              </span>
              <div>
                <strong>관리자 인증 후 터미널 열기</strong>
                <p>보안을 위해 브라우저 셸 세션을 시작할 때마다 현재 관리자 비밀번호를 다시 확인합니다.</p>
              </div>
            </div>
            <div className="sx-terminal-unlock-row">
              <Input
                type="password"
                autoComplete="current-password"
                placeholder="관리자 비밀번호 입력"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                maxLength={512}
                disabled={state === "connecting"}
              />
              <Button type="submit" disabled={!password || state === "connecting"}>
                <Terminal size={14} aria-hidden="true" />
                {state === "connecting" ? "연결 중..." : "터미널 연결"}
              </Button>
            </div>
            {error && <p className="volume-error" role="alert">{error}</p>}
          </form>
        ) : (
          <div
            className="sx-terminal-viewport"
            ref={screenRef}
            onClick={() => hiddenInputRef.current?.focus()}
          >
            <textarea
              ref={hiddenInputRef}
              className="sx-terminal-hidden-input"
              aria-label="웹 터미널 명령 입력"
              autoCapitalize="off"
              autoComplete="off"
              autoCorrect="off"
              spellCheck={false}
              value=""
              onChange={(e) => {
                if (e.target.value) sendInput(e.target.value);
              }}
              onKeyDown={handleKeyDown}
              onPaste={handlePaste}
            />
            <pre className="sx-terminal-screen">
              {buffer.lines.map((line, rIdx) => {
                const isCursorRow = state === "connected" && rIdx === buffer.row;
                const len = Math.max(line.length, isCursorRow ? buffer.col + 1 : 0);
                const nodes = [];
                for (let c = 0; c < len; c++) {
                  const cell = line[c] ?? { ch: " " };
                  const isCursor = isCursorRow && c === buffer.col;
                  const st = cell.style;
                  if (isCursor || st) {
                    nodes.push(
                      <span
                        key={c}
                        className={isCursor ? "sx-term-cursor" : undefined}
                        style={
                          st
                            ? {
                                color: st.fg,
                                backgroundColor: st.bg,
                                fontWeight: st.bold ? 700 : undefined,
                                opacity: st.dim ? 0.68 : undefined,
                              }
                            : undefined
                        }
                      >
                        {cell.ch || " "}
                      </span>,
                    );
                  } else {
                    nodes.push(cell.ch);
                  }
                }
                return (
                  <div key={rIdx} className="sx-term-line">
                    {nodes.length > 0 ? nodes : " "}
                  </div>
                );
              })}
            </pre>
          </div>
        )}
      </CardPanel>
    </Card>
  );
}
