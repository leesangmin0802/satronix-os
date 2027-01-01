package firewalladmin

import (
	"crypto/sha256"
	"fmt"
	"net/netip"
	"os"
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
	b.WriteString("\t\tip protocol icmp icmp type echo-request limit rate 10/second burst 20 packets accept\n")
	b.WriteString("\t\tip protocol icmp icmp type { destination-unreachable, time-exceeded, parameter-problem } accept\n")
	b.WriteString("\t\tip6 nexthdr ipv6-icmp icmpv6 type echo-request limit rate 10/second burst 20 packets accept\n")
	b.WriteString("\t\tip6 nexthdr ipv6-icmp icmpv6 type { destination-unreachable, packet-too-big, time-exceeded, parameter-problem, nd-router-solicit, nd-router-advert, nd-neighbor-solicit, nd-neighbor-advert } accept\n")
	b.WriteString("\t\tudp sport 67 udp dport 68 accept\n")
	b.WriteString("\t\tip6 saddr fe80::/10 udp sport 547 udp dport 546 accept\n")

	for _, blocked := range state.BlockedIPs {
		if blocked.CIDR == "" || ipMatchesAllowlist(blocked.CIDR, state.AutoBlock.AllowCIDRs) {
			continue
		}
		writeSourceAction(&b, blocked.CIDR, "drop")
	}

	for _, rule := range state.Rules {
		if !rule.Enabled {
			continue
		}
		writeCustomRule(&b, rule)
	}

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
		sftpPort := services.SFTPPort
		if sftpPort <= 0 || sftpPort > 65535 {
			sftpPort = SFTPPort
		}
		writePortRule(&b, "tcp", sftpPort, sftpPort, "")
	}
	if services.MDNS {
		writePortRule(&b, "udp", MDNSPort, MDNSPort, "")
	}
	for _, port := range services.WebServerPorts {
		if port > 0 && port <= 65535 {
			writePortRule(&b, "tcp", port, port, "")
		}
	}

	b.WriteString("\t}\n")
	b.WriteString("}\n")
	return b.String()
}

func ipMatchesAllowlist(cidr string, allowlist []string) bool {
	blockedPrefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return false
	}
	for _, allow := range allowlist {
		allowPrefix, err := netip.ParsePrefix(allow)
		if err != nil {
			continue
		}
		if allowPrefix.Overlaps(blockedPrefix) && allowPrefix.Bits() <= blockedPrefix.Bits() {
			return true
		}
	}
	return false
}

func writeSourcePrefix(b *strings.Builder, sourceCIDR string) bool {
	prefix, err := netip.ParsePrefix(sourceCIDR)
	if err != nil {
		return false
	}
	if prefix.Addr().Is6() {
		b.WriteString("ip6 saddr ")
	} else {
		b.WriteString("ip saddr ")
	}
	b.WriteString(prefix.Masked().String())
	b.WriteString(" ")
	return true
}

func writeSourceAction(b *strings.Builder, sourceCIDR, action string) {
	b.WriteString("\t\t")
	if !writeSourcePrefix(b, sourceCIDR) {
		return
	}
	b.WriteString(action)
	b.WriteString("\n")
}

func writeCustomRule(b *strings.Builder, rule CustomRule) {
	action := "accept"
	if rule.Action == "drop" {
		action = "drop"
	}
	if rule.Protocol == "all" {
		writeSourceAction(b, rule.SourceCIDR, action)
		return
	}
	if rule.PortStart == 0 {
		b.WriteString("\t\t")
		if rule.SourceCIDR != "" {
			writeSourcePrefix(b, rule.SourceCIDR)
		}
		fmt.Fprintf(b, "meta l4proto %s %s\n", rule.Protocol, action)
		return
	}
	writePortAction(b, rule.Protocol, rule.PortStart, rule.PortEnd, rule.SourceCIDR, action)
}

func writePortRule(b *strings.Builder, proto string, start, end int, sourceCIDR string) {
	writePortAction(b, proto, start, end, sourceCIDR, "accept")
}

func writePortAction(b *strings.Builder, proto string, start, end int, sourceCIDR, action string) {
	b.WriteString("\t\t")
	if sourceCIDR != "" {
		writeSourcePrefix(b, sourceCIDR)
	}
	b.WriteString(proto)
	b.WriteString(" dport ")
	if start == end {
		fmt.Fprintf(b, "%d", start)
	} else {
		fmt.Fprintf(b, "%d-%d", start, end)
	}
	b.WriteString(" ")
	b.WriteString(action)
	b.WriteString("\n")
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
