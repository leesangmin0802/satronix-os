//go:build linux

package systemadmin

import (
	"bufio"
	"context"
	"encoding/json"
	"os/exec"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// pythonPTYBridge allocates a real Linux kernel PTY using Python 3 stdlib (pty/termios/fcntl),
// handles dynamic TIOCSWINSZ window resizing, and forwards UTF-8 stdout/stdin as JSON lines.
const pythonPTYBridge = `
import errno, fcntl, json, os, pty, select, signal, struct, subprocess, sys, termios

master, slave = pty.openpty()
def set_winsize(fd, rows, cols):
    rows = max(10, min(200, int(rows or 24)))
    cols = max(30, min(400, int(cols or 90)))
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))

set_winsize(master, 26, 96)
env = os.environ.copy()
env["TERM"] = "xterm-256color"
env["HOME"] = "/root"
env["PATH"] = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
env["LANG"] = env.get("LANG", "C.UTF-8")

shell = "/bin/bash" if os.path.exists("/bin/bash") else "/bin/sh"
proc = subprocess.Popen(
    [shell, "--login"],
    stdin=slave, stdout=slave, stderr=slave,
    cwd="/root", env=env, start_new_session=True, close_fds=True
)
os.close(slave)
fl = fcntl.fcntl(sys.stdin.fileno(), fcntl.F_GETFL)
fcntl.fcntl(sys.stdin.fileno(), fcntl.F_SETFL, fl | os.O_NONBLOCK)

in_buf = b""
def emit(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

try:
    while True:
        rlist, _, _ = select.select([master, sys.stdin], [], [], 0.5)
        if master in rlist:
            try:
                chunk = os.read(master, 4096)
                if not chunk:
                    break
                emit({"type": "output", "data": chunk.decode("utf-8", "replace")})
            except OSError as e:
                if e.errno == errno.EIO:
                    break
                raise
        if sys.stdin in rlist:
            try:
                raw = os.read(sys.stdin.fileno(), 8192)
            except BlockingIOError:
                raw = b""
            if not raw:
                break
            in_buf += raw
            while b"\n" in in_buf:
                line, in_buf = in_buf.split(b"\n", 1)
                if not line.strip():
                    continue
                try:
                    msg = json.loads(line.decode("utf-8", "replace"))
                except Exception:
                    continue
                t = msg.get("type")
                if t == "input":
                    data = msg.get("data", "")
                    if data:
                        os.write(master, data.encode("utf-8", "replace"))
                elif t == "resize":
                    set_winsize(master, msg.get("rows", 26), msg.get("cols", 96))
                    try:
                        os.killpg(os.getpgid(proc.pid), signal.SIGWINCH)
                    except Exception:
                        pass
        if proc.poll() is not None:
            break
finally:
    try:
        os.close(master)
    except Exception:
        pass
    if proc.poll() is None:
        try:
            os.killpg(os.getpgid(proc.pid), signal.SIGHUP)
        except Exception:
            proc.terminate()
    code = proc.wait() if proc.poll() is not None else 0
    try:
        emit({"type": "exit", "code": int(code)})
    except Exception:
        pass
`

const terminalIdleTimeout = 15 * time.Minute

func (LinuxBackend) ServeTerminal(ctx context.Context, conn *websocket.Conn) error {
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(sessionCtx, "/usr/bin/python3", "-u", "-c", pythonPTYBridge)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		_ = stdin.Close()
		cancel()
		_ = cmd.Wait()
	}()

	idleTimer := time.AfterFunc(terminalIdleTimeout, cancel)
	defer idleTimer.Stop()
	touch := func() { idleTimer.Reset(terminalIdleTimeout) }

	var writeMu sync.Mutex
	sendFrame := func(msg TerminalMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		wCtx, wCancel := context.WithTimeout(sessionCtx, 5*time.Second)
		defer wCancel()
		return wsjson.Write(wCtx, conn, msg)
	}

	if motd, err := commandOutput(sessionCtx, 2*time.Second, "/usr/local/bin/satronix-motd", "--art"); err == nil && motd != "" {
		_ = sendFrame(TerminalMessage{Type: "output", Data: motd + "\r\n"})
	}

	// Stream PTY output -> WebSocket
	doneOut := make(chan struct{})
	go func() {
		defer close(doneOut)
		defer cancel()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 512*1024)
		for scanner.Scan() {
			var msg TerminalMessage
			if json.Unmarshal(scanner.Bytes(), &msg) != nil {
				continue
			}
			touch()
			if sendFrame(msg) != nil {
				return
			}
			if msg.Type == "exit" {
				return
			}
		}
	}()

	// Stream WebSocket -> PTY input/resize
	for {
		var msg TerminalMessage
		if err := wsjson.Read(sessionCtx, conn, &msg); err != nil {
			break
		}
		touch()
		if msg.Type != "input" && msg.Type != "resize" {
			continue
		}
		encoded, err := json.Marshal(msg)
		if err != nil {
			continue
		}
		if _, err := stdin.Write(append(encoded, '\n')); err != nil {
			break
		}
	}

	_ = stdin.Close()
	<-doneOut
	_ = conn.Close(websocket.StatusNormalClosure, "terminal closed")
	return nil
}
