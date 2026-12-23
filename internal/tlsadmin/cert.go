package tlsadmin

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func GenerateSelfSigned(req SelfSignedRequest, now time.Time) (string, string, CertificateInfo, error) {
	norm, err := req.Normalized()
	if err != nil {
		return "", "", CertificateInfo{}, err
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", CertificateInfo{}, storage.Failed("tls_cert_generate_failed")
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", CertificateInfo{}, storage.Failed("tls_cert_generate_failed")
	}

	notBefore := now.UTC().Add(-5 * time.Minute)
	notAfter := now.UTC().Add(time.Duration(norm.Days) * 24 * time.Hour)
	ips := make([]net.IP, 0, len(norm.IPAddresses))
	for _, s := range norm.IPAddresses {
		if ip := net.ParseIP(s); ip != nil {
			ips = append(ips, ip)
		}
	}

	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   norm.CommonName,
			Organization: []string{"SatronixOS"},
		},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              norm.DNSNames,
		IPAddresses:           ips,
	}

	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", CertificateInfo{}, storage.Failed("tls_cert_generate_failed")
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", CertificateInfo{}, storage.Failed("tls_cert_generate_failed")
	}

	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	info, err := ValidateCertificatePair(certPEM, keyPEM, SourceSelfSigned, now)
	if err != nil {
		return "", "", CertificateInfo{}, err
	}
	return certPEM, keyPEM, info, nil
}

func GenerateCSR(req CSRRequest, extraDNS, extraIPs []string) (csrPEM, keyPEM, commonName string, err error) {
	cn := strings.TrimSpace(req.CommonName)
	if cn == "" || len([]rune(cn)) > 128 {
		return "", "", "", storage.Failed("invalid_domain")
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", storage.Failed("tls_cert_generate_failed")
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", "", storage.Failed("tls_cert_generate_failed")
	}

	org := strings.TrimSpace(req.Organization)
	if org == "" {
		org = "SatronixOS"
	}
	subject := pkix.Name{
		CommonName:   cn,
		Organization: []string{org},
	}
	country := strings.ToUpper(strings.TrimSpace(req.Country))
	if len(country) == 2 {
		subject.Country = []string{country}
	}

	seenDNS := map[string]bool{}
	dnsNames := []string{}
	addDNS := func(v string) {
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" && net.ParseIP(v) == nil && !seenDNS[v] {
			seenDNS[v] = true
			dnsNames = append(dnsNames, v)
		}
	}
	if net.ParseIP(cn) == nil {
		addDNS(cn)
	}
	for _, d := range req.DNSNames {
		addDNS(d)
	}
	for _, d := range extraDNS {
		addDNS(d)
	}

	seenIP := map[string]bool{}
	var ips []net.IP
	addIP := func(v string) {
		if ip := net.ParseIP(strings.TrimSpace(v)); ip != nil && !seenIP[ip.String()] {
			seenIP[ip.String()] = true
			ips = append(ips, ip)
		}
	}
	if net.ParseIP(cn) != nil {
		addIP(cn)
	}
	for _, ipStr := range req.IPAddresses {
		addIP(ipStr)
	}
	for _, ipStr := range extraIPs {
		addIP(ipStr)
	}

	tmpl := x509.CertificateRequest{
		Subject:     subject,
		DNSNames:    dnsNames,
		IPAddresses: ips,
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &tmpl, priv)
	if err != nil {
		return "", "", "", storage.Failed("tls_cert_generate_failed")
	}
	csrPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return csrPEM, keyPEM, cn, nil
}

func ValidateCertificatePair(certPEM, keyPEM, source string, now time.Time) (CertificateInfo, error) {
	if strings.TrimSpace(certPEM) == "" || strings.TrimSpace(keyPEM) == "" {
		return CertificateInfo{}, storage.Failed("tls_certificate_invalid")
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil || len(pair.Certificate) == 0 {
		return CertificateInfo{}, storage.Failed("tls_certificate_invalid")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return CertificateInfo{}, storage.Failed("tls_certificate_invalid")
	}
	if now.UTC().After(leaf.NotAfter) {
		return CertificateInfo{}, storage.Failed("tls_certificate_expired")
	}
	return certificateInfoFromLeaf(leaf, source), nil
}

func ParseCertificateInfo(certPEM, source string) (CertificateInfo, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return CertificateInfo{}, storage.Failed("tls_certificate_invalid")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return CertificateInfo{}, storage.Failed("tls_certificate_invalid")
	}
	return certificateInfoFromLeaf(leaf, source), nil
}

func certificateInfoFromLeaf(leaf *x509.Certificate, source string) CertificateInfo {
	sum := sha256.Sum256(leaf.Raw)
	ips := make([]string, 0, len(leaf.IPAddresses))
	for _, ip := range leaf.IPAddresses {
		ips = append(ips, ip.String())
	}
	nb := leaf.NotBefore.UTC()
	na := leaf.NotAfter.UTC()
	subject := leaf.Subject.CommonName
	if subject == "" && len(leaf.DNSNames) > 0 {
		subject = leaf.DNSNames[0]
	}
	issuer := leaf.Issuer.CommonName
	if issuer == "" && len(leaf.Issuer.Organization) > 0 {
		issuer = leaf.Issuer.Organization[0]
	}
	return CertificateInfo{
		Present:           true,
		Source:            source,
		Subject:           subject,
		Issuer:            issuer,
		DNSNames:          leaf.DNSNames,
		IPAddresses:       ips,
		NotBefore:         &nb,
		NotAfter:          &na,
		FingerprintSHA256: hex.EncodeToString(sum[:]),
		SelfSigned:        source == SourceSelfSigned || leaf.Issuer.String() == leaf.Subject.String(),
	}
}

func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func FileDigestDifference(path string, expectedSet bool, expectedHash string, actualPresent bool, actual []byte) string {
	if !expectedSet && !actualPresent {
		return ""
	}
	if expectedSet != actualPresent {
		if actualPresent {
			return fmt.Sprintf("%s · externally created · SHA256 %s", path, SHA256Hex(actual)[:12])
		}
		return fmt.Sprintf("%s · missing on disk", path)
	}
	actualHash := SHA256Hex(actual)
	if actualHash == expectedHash {
		return ""
	}
	return fmt.Sprintf("%s · SHA256 %s → %s", path, expectedHash[:min(12, len(expectedHash))], actualHash[:12])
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
