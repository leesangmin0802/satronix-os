package firewalladmin

import (
	"crypto/sha256"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strings"
)

// RenderNFT generates an atomic nftables configuration restricted to SatronixOS's dedicated table
// so Docker's iptables/nf_tables chains and other custom tables are never flushed.
func RenderNFT(state State, services ObservedServices) string {
	var b strings.Builder
	b.WriteString("# Managed by SatronixOS. Do not edit manually.\n")
	b.WriteString("table inet " + TableName + "\n")
	b.WriteString("delete table inet " + TableName + "\n")
	if !state.Enabled {
		return b.String()
	}

	b.WriteString("table inet " + TableName + " {\n")
	b.WriteString("\tchain input {\n")
	b.WriteString("\t\ttype filter hook input priority filter; policy drop;\n")
	b.WriteString("\t\tiif \"lo\" accept\n")
	b.WriteString("\t\tct state invalid drop\n")
	b.WriteString("\t\tct state established,related accept\n")
	b.WriteString("\t\tip protocol icmp accept\n")
	b.WriteString("\t\tip6 nexthdr ipv6-icmp icmpv6 type { destination-unreachable, packet-too-big, time-exceeded, parameter-problem, echo-request, echo-reply, nd-router-solicit, nd-router-advert, nd-neighbor-solicit, nd-neighbor-advert } accept\n")
	b.WriteString("\t\tudp sport 67 udp dport 68 accept\n")
	b.WriteString("\t\tip6 saddr fe80::/10 udp sport 547 udp dport 546 accept\n")

	// Web management UI is kept reachable (with optional source CIDR restriction).
	writePortRule(&b, "tcp", WebUIPort, WebUIPort, state.WebUISourceCIDR)
	if services.HTTPSEnabled {
		httpsPort := services.HTTPSPort
		if httpsPort <= 0 || httpsPort > 65535 {
			httpsPort = 443
		}
		writePortRule(&b, "tcp", httpsPort, httpsPort, state.WebUISourceCIDR)
	}
	if services.HTTPOpen {
		writePortRule(&b, "tcp", 80, 80, "")
	}

	if state.AllowSSH {
		sshPort := services.SSHPort
		if sshPort <= 0 || sshPort > 65535 {
			sshPort = SSHPort
		}
		writePortRule(&b, "tcp", sshPort, sshPort, "")
	}
	if services.SMB {
		writePortRule(&b, "tcp", SMBPort, SMBPort, "")
	}
	if services.SFTP {
		writePortRule(&b, "tcp", SFTPPort, SFTPPort, "")
	}
	if services.MDNS {
		writePortRule(&b, "udp", MDNSPort, MDNSPort, "")
	}

	rules := slices.Clone(state.Rules)
	slices.SortFunc(rules, func(a, b CustomRule) int {
		if a.Protocol != b.Protocol {
			return strings.Compare(a.Protocol, b.Protocol)
		}
		if a.PortStart != b.PortStart {
			return a.PortStart - b.PortStart
		}
		if a.PortEnd != b.PortEnd {
			return a.PortEnd - b.PortEnd
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		writePortRule(&b, rule.Protocol, rule.PortStart, rule.PortEnd, rule.SourceCIDR)
	}

	b.WriteString("\t}\n")
	b.WriteString("}\n")
	return b.String()
}

func writePortRule(b *strings.Builder, proto string, start, end int, sourceCIDR string) {
	b.WriteString("\t\t")
	if sourceCIDR != "" {
		prefix, err := netip.ParsePrefix(sourceCIDR)
		if err == nil {
			if prefix.Addr().Is6() {
				b.WriteString("ip6 saddr ")
			} else {
				b.WriteString("ip saddr ")
			}
			b.WriteString(prefix.Masked().String())
			b.WriteString(" ")
		}
	}
	b.WriteString(proto)
	b.WriteString(" dport ")
	if start == end {
		fmt.Fprintf(b, "%d", start)
	} else {
		fmt.Fprintf(b, "%d-%d", start, end)
	}
	b.WriteString(" accept\n")
}

func ConfigurationDifference(path string, expectedPresent bool, expected string, actualPresent bool, actual []byte) string {
	if !expectedPresent && !actualPresent {
		return ""
	}
	if expectedPresent != actualPresent {
		if actualPresent {
			sum := sha256.Sum256(actual)
			return fmt.Sprintf("%s · externally created · SHA256 %x", path, sum[:6])
		}
		return fmt.Sprintf("%s · missing on disk", path)
	}
	if string(actual) == expected {
		return ""
	}
	oldLines := strings.Split(expected, "\n")
	newLines := strings.Split(string(actual), "\n")
	line := 0
	for line < min(len(oldLines), len(newLines)) && oldLines[line] == newLines[line] {
		line++
	}
	oldHash := sha256.Sum256([]byte(expected))
	newHash := sha256.Sum256(actual)
	return fmt.Sprintf("%s · line %d · SHA256 %x → %x", path, line+1, oldHash[:6], newHash[:6])
}

func ReadRegularFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("unsafe managed file: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, true, err
	}
	return data, true, nil
}
