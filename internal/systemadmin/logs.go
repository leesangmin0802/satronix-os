package systemadmin

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	DefaultLogLimit = 200
	MaxLogLimit     = 500
	MaxLogQueryLen  = 80
)

type LogSourceOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type LogQuery struct {
	Source string `json:"source"`
	Level  string `json:"level"`
	Limit  int    `json:"limit"`
	Query  string `json:"query,omitempty"`
}

type LogEntry struct {
	Timestamp string `json:"timestamp"`
	Unit      string `json:"unit"`
	Level     string `json:"level"`
	Priority  int    `json:"priority"`
	Message   string `json:"message"`
}

type LogsSnapshot struct {
	Available  bool              `json:"available"`
	Source     string            `json:"source"`
	Level      string            `json:"level"`
	Limit      int               `json:"limit"`
	Sources    []LogSourceOption `json:"sources"`
	Entries    []LogEntry        `json:"entries"`
	Truncated  bool              `json:"truncated"`
	ObservedAt time.Time         `json:"observedAt"`
}

var allowedLogSources = []LogSourceOption{
	{ID: "all", Label: "전체 시스템"},
	{ID: "satronix-api", Label: "Satronix API"},
	{ID: "satronix-agent", Label: "Satronix 에이전트"},
	{ID: "ssh", Label: "SSH"},
	{ID: "smb", Label: "SMB 파일 공유"},
	{ID: "firewall", Label: "방화벽"},
	{ID: "network", Label: "네트워크 · mDNS"},
	{ID: "docker", Label: "Docker"},
	{ID: "updates", Label: "보안 업데이트 · 점검"},
	{ID: "kernel", Label: "커널"},
}

var (
	secretKVPattern = regexp.MustCompile(`(?i)(\b(?:password|currentPassword|newPassword|passphrase|token|secret|satronix_session|RESTIC_PASSWORD|Authorization)\b\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)
	pemBlockPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
)

func ValidLogSource(source string) bool {
	for _, opt := range allowedLogSources {
		if opt.ID == source {
			return true
		}
	}
	return false
}

func AllowedLogSources() []LogSourceOption {
	out := make([]LogSourceOption, len(allowedLogSources))
	copy(out, allowedLogSources)
	return out
}

func (q LogQuery) Normalized() (LogQuery, error) {
	source := strings.TrimSpace(q.Source)
	if source == "" {
		source = "all"
	}
	if !ValidLogSource(source) {
		return LogQuery{}, storage.Failed("invalid_log_source")
	}
	level := strings.TrimSpace(strings.ToLower(q.Level))
	if level == "" {
		level = "all"
	}
	switch level {
	case "all", "err", "warning", "info":
	default:
		return LogQuery{}, storage.Failed("invalid_log_level")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLogLimit
	}
	if limit < 10 {
		limit = 10
	}
	if limit > MaxLogLimit {
		limit = MaxLogLimit
	}
	search := strings.TrimSpace(q.Query)
	if utf8.RuneCountInString(search) > MaxLogQueryLen {
		return LogQuery{}, storage.Failed("invalid_request")
	}
	for _, r := range search {
		if r < 0x20 || r == 0x7f {
			return LogQuery{}, storage.Failed("invalid_request")
		}
	}
	return LogQuery{
		Source: source,
		Level:  level,
		Limit:  limit,
		Query:  search,
	}, nil
}

func ParseLogQuery(values url.Values) (LogQuery, error) {
	var limit int
	if raw := strings.TrimSpace(values.Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return LogQuery{}, storage.Failed("invalid_request")
		}
		limit = parsed
	}
	return (LogQuery{
		Source: values.Get("source"),
		Level:  values.Get("level"),
		Limit:  limit,
		Query:  values.Get("q"),
	}).Normalized()
}

func JournalctlArgs(q LogQuery, fetchLimit int) []string {
	args := []string{"--no-pager", "-o", "json", "-r", "-n", strconv.Itoa(fetchLimit)}
	switch q.Level {
	case "err":
		args = append(args, "-p", "err")
	case "warning":
		args = append(args, "-p", "warning")
	case "info":
		args = append(args, "-p", "info")
	}
	switch q.Source {
	case "satronix-api":
		args = append(args, "-u", "satronix-api.service")
	case "satronix-agent":
		args = append(args, "-u", "satronix-agent.service")
	case "ssh":
		args = append(args, "-u", "ssh.service", "-u", "sshd.service")
	case "smb":
		args = append(args, "-u", "satronix-smb.service", "-u", "smbd.service", "-u", "nmbd.service")
	case "firewall":
		args = append(args, "-u", "satronix-firewall.service", "-u", "nftables.service")
	case "network":
		args = append(args, "-u", "systemd-networkd.service", "-u", "NetworkManager.service", "-u", "avahi-daemon.service")
	case "docker":
		args = append(args, "-u", "docker.service", "-u", "containerd.service")
	case "updates":
		args = append(args, "-u", "unattended-upgrades.service", "-u", "apt-daily.service", "-u", "apt-daily-upgrade.service", "-t", "lynis")
	case "kernel":
		args = append(args, "-k")
	}
	return args
}

func SanitizeLogMessage(msg string) string {
	clean := pemBlockPattern.ReplaceAllString(msg, "[REDACTED PRIVATE KEY]")
	clean = secretKVPattern.ReplaceAllString(clean, "${1}[REDACTED]")
	return clean
}

func priorityLabel(p int) string {
	switch p {
	case 0:
		return "emerg"
	case 1:
		return "alert"
	case 2:
		return "crit"
	case 3:
		return "err"
	case 4:
		return "warning"
	case 5:
		return "notice"
	case 6:
		return "info"
	case 7:
		return "debug"
	default:
		return "info"
	}
}

func decodeJournalMessage(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bytesArr []byte
	if json.Unmarshal(raw, &bytesArr) == nil {
		return string(bytesArr)
	}
	var numArr []int
	if json.Unmarshal(raw, &numArr) == nil {
		buf := make([]byte, 0, len(numArr))
		for _, v := range numArr {
			if v >= 0 && v <= 255 {
				buf = append(buf, byte(v))
			}
		}
		return string(buf)
	}
	return strings.TrimSpace(string(raw))
}

func ParseJournalJSONLines(raw string, q LogQuery) ([]LogEntry, bool) {
	entries := make([]LogEntry, 0, min(q.Limit, 256))
	needle := strings.ToLower(q.Query)
	truncated := false

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var doc struct {
			RealtimeTS string          `json:"__REALTIME_TIMESTAMP"`
			Priority   string          `json:"PRIORITY"`
			Unit       string          `json:"_SYSTEMD_UNIT"`
			Identifier string          `json:"SYSLOG_IDENTIFIER"`
			Comm       string          `json:"_COMM"`
			Transport  string          `json:"_TRANSPORT"`
			Message    json.RawMessage `json:"MESSAGE"`
		}
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			continue
		}
		msg := SanitizeLogMessage(strings.TrimSpace(decodeJournalMessage(doc.Message)))
		if msg == "" {
			continue
		}
		unit := strings.TrimSpace(doc.Unit)
		if unit == "" {
			unit = strings.TrimSpace(doc.Identifier)
		}
		if unit == "" {
			unit = strings.TrimSpace(doc.Comm)
		}
		if unit == "" && doc.Transport == "kernel" {
			unit = "kernel"
		}
		if needle != "" && !strings.Contains(strings.ToLower(msg), needle) && !strings.Contains(strings.ToLower(unit), needle) {
			continue
		}
		prio := 6
		if doc.Priority != "" {
			if parsed, err := strconv.Atoi(doc.Priority); err == nil && parsed >= 0 && parsed <= 7 {
				prio = parsed
			}
		}
		ts := ""
		if us, err := strconv.ParseInt(doc.RealtimeTS, 10, 64); err == nil && us > 0 {
			ts = time.UnixMicro(us).UTC().Format(time.RFC3339)
		}
		if len(entries) >= q.Limit {
			truncated = true
			break
		}
		entries = append(entries, LogEntry{
			Timestamp: ts,
			Unit:      unit,
			Level:     priorityLabel(prio),
			Priority:  prio,
			Message:   msg,
		})
	}
	return entries, truncated
}
