package securityadmin

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	aptInstPattern       = regexp.MustCompile(`^Inst\s+(\S+)(?:\s+\[([^\]]+)\])?\s+\(([^)\s]+)(?:\s+([^)]+))?\)`)
	debsecanFixedPattern = regexp.MustCompile(`fixed in [^:]+:\s*(\S+)`)
)

// ParseLynisReport extracts version, hardening index, warnings, and suggestions from /var/log/lynis-report.dat.
func ParseLynisReport(raw string, auditedAt time.Time) LynisReport {
	report := LynisReport{
		Warnings:    []LynisFinding{},
		Suggestions: []LynisFinding{},
	}
	if strings.TrimSpace(raw) == "" {
		return report
	}
	report.Available = true
	ts := auditedAt.UTC()
	report.AuditedAt = &ts

	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "lynis_version":
			report.Version = val
		case "hardening_index":
			if idx, err := strconv.Atoi(strings.TrimSpace(val)); err == nil && idx >= 0 && idx <= 100 {
				report.HardeningIndex = idx
			}
		case "report_datetime_end":
			if parsed, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(val)); err == nil {
				utc := parsed.UTC()
				report.AuditedAt = &utc
			}
		case "warning[]":
			if f, ok := parseLynisFinding("warning", val); ok {
				report.Warnings = append(report.Warnings, f)
			}
		case "suggestion[]":
			if f, ok := parseLynisFinding("suggestion", val); ok {
				report.Suggestions = append(report.Suggestions, f)
			}
		}
	}
	report.WarningCount = len(report.Warnings)
	report.SuggestionCount = len(report.Suggestions)
	return report
}

func parseLynisFinding(severity, val string) (LynisFinding, bool) {
	parts := strings.Split(val, "|")
	if len(parts) < 2 {
		return LynisFinding{}, false
	}
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		if s == "-" {
			return ""
		}
		return s
	}
	testID := clean(parts[0])
	summary := clean(parts[1])
	if testID == "" && summary == "" {
		return LynisFinding{}, false
	}
	f := LynisFinding{
		TestID:   testID,
		Severity: severity,
		Summary:  summary,
	}
	if len(parts) >= 3 {
		f.Details = clean(parts[2])
	}
	if len(parts) >= 4 {
		f.Solution = clean(parts[3])
	}
	return f, true
}

// ParseDebsecan parses debsecan `--format detail` output combined with `--only-fixed --format simple`.
func ParseDebsecan(detailRaw, onlyFixedRaw, suite string, auditedAt time.Time) DebsecanReport {
	ts := auditedAt.UTC()
	report := DebsecanReport{
		Available: true,
		Suite:     suite,
		AuditedAt: &ts,
		Findings:  []DebsecanFinding{},
	}

	fixedKeys := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(onlyFixedRaw, "\r\n", "\n"), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 {
			fixedKeys[fields[0]+"|"+fields[1]] = true
		}
	}

	pkgs := map[string]bool{}
	blocks := strings.Split(strings.ReplaceAll(detailRaw, "\r\n", "\n"), "\n\n")
	for _, block := range blocks {
		lines := strings.Split(strings.TrimRight(block, "\n"), "\n")
		if len(lines) == 0 {
			continue
		}
		cve := strings.TrimSpace(lines[0])
		if cve == "" {
			continue
		}
		var summaryLines []string
		var pkgName, installedVer, fixedNote string
		for _, rawLine := range lines[1:] {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" {
				continue
			}
			switch {
			case strings.HasPrefix(trimmed, "installed:"):
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "installed:"))
				fields := strings.Fields(rest)
				if len(fields) >= 1 {
					pkgName = fields[0]
				}
				if len(fields) >= 2 {
					installedVer = fields[1]
				}
			case strings.HasPrefix(trimmed, "(built from"):
				continue
			case strings.HasPrefix(trimmed, "fixed "):
				fixedNote = trimmed
			default:
				summaryLines = append(summaryLines, trimmed)
			}
		}
		if pkgName == "" {
			continue
		}
		fixedInSuite := fixedKeys[cve+"|"+pkgName]
		if !fixedInSuite && strings.Contains(strings.ToLower(fixedNote), strings.ToLower(suite)) && suite != "" {
			if debsecanFixedPattern.MatchString(fixedNote) {
				fixedInSuite = true
			}
		}
		finding := DebsecanFinding{
			CVE:              cve,
			Package:          pkgName,
			InstalledVersion: installedVer,
			Summary:          strings.Join(summaryLines, " "),
			FixedInSuite:     fixedInSuite,
			FixedNote:        fixedNote,
		}
		report.Findings = append(report.Findings, finding)
		pkgs[pkgName] = true
		if fixedInSuite {
			report.FixableCVEs++
		}
	}

	sort.SliceStable(report.Findings, func(i, j int) bool {
		if report.Findings[i].FixedInSuite != report.Findings[j].FixedInSuite {
			return report.Findings[i].FixedInSuite
		}
		if report.Findings[i].Package != report.Findings[j].Package {
			return report.Findings[i].Package < report.Findings[j].Package
		}
		return report.Findings[i].CVE < report.Findings[j].CVE
	})
	report.TotalCVEs = len(report.Findings)
	report.AffectedPackages = len(pkgs)
	return report
}

// ParseAPTUpgradeSimulation parses `apt-get -s -o APT::Get::Show-Versions=true dist-upgrade` output.
func ParseAPTUpgradeSimulation(raw string) []UpdatePackage {
	out := []UpdatePackage{}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		m := aptInstPattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := m[1]
		if seen[name] {
			continue
		}
		seen[name] = true
		origin := strings.TrimSpace(m[4])
		originLower := strings.ToLower(origin)
		isSecurity := strings.Contains(originLower, "security")
		out = append(out, UpdatePackage{
			Name:             name,
			CurrentVersion:   strings.TrimSpace(m[2]),
			CandidateVersion: strings.TrimSpace(m[3]),
			Security:         isSecurity,
			Origin:           origin,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Security != out[j].Security {
			return out[i].Security
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ParseOSRelease extracts PRETTY_NAME, VERSION_ID, and VERSION_CODENAME from /etc/os-release.
func ParseOSRelease(raw string) (osName, osVersion, codename string) {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "PRETTY_NAME":
			osName = v
		case "VERSION_ID":
			osVersion = v
		case "VERSION_CODENAME":
			codename = v
		}
	}
	if osName == "" {
		osName = "Debian GNU/Linux"
	}
	if codename == "" {
		codename = "trixie"
	}
	return osName, osVersion, codename
}

// ParseRebootPackages extracts unique package names from /var/run/reboot-required.pkgs.
func ParseRebootPackages(raw string) []string {
	seen := map[string]bool{}
	pkgs := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(line)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		pkgs = append(pkgs, name)
	}
	return pkgs
}

// RenderUpdatesConf renders SatronixOS's separate APT periodic / unattended-upgrades drop-in config.
func RenderUpdatesConf(policy UpdatesPolicy) string {
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	boolWord := func(v bool) string {
		if v {
			return "true"
		}
		return "false"
	}
	rebootTime := policy.RebootTime
	if rebootTime == "" {
		rebootTime = DefaultRebootTime
	}
	return fmt.Sprintf(`// Managed by SatronixOS. Direct edits trigger a conflict notice in the web UI.
APT::Periodic::Update-Package-Lists "%s";
APT::Periodic::Unattended-Upgrade "%s";
APT::Periodic::AutocleanInterval "%s";
Unattended-Upgrade::Remove-Unused-Dependencies "%s";
Unattended-Upgrade::Remove-Unused-Kernel-Packages "%s";
Unattended-Upgrade::Automatic-Reboot "%s";
Unattended-Upgrade::Automatic-Reboot-Time "%s";
`,
		b(policy.AutoEnabled),
		b(policy.AutoEnabled),
		func() string {
			if policy.AutoEnabled {
				return "7"
			}
			return "0"
		}(),
		boolWord(policy.CleanupUnused),
		boolWord(policy.CleanupUnused),
		boolWord(policy.AutoReboot),
		rebootTime,
	)
}

// TailLogLines returns the last N non-empty lines from a log snippet.
func TailLogLines(raw string, maxLines int) string {
	if maxLines <= 0 {
		return ""
	}
	lines := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SimpleDiff returns changed lines between expected and actual managed config content.
func SimpleDiff(expected, actual string) string {
	expLines := strings.Split(strings.TrimRight(expected, "\n"), "\n")
	actLines := strings.Split(strings.TrimRight(actual, "\n"), "\n")
	maxLen := len(expLines)
	if len(actLines) > maxLen {
		maxLen = len(actLines)
	}
	var out []string
	for i := 0; i < maxLen; i++ {
		var e, a string
		if i < len(expLines) {
			e = expLines[i]
		}
		if i < len(actLines) {
			a = actLines[i]
		}
		if e != a {
			if e != "" {
				out = append(out, "- "+e)
			}
			if a != "" {
				out = append(out, "+ "+a)
			}
		}
	}
	return strings.Join(out, "\n")
}
