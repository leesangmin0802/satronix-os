// Package tlsadmin manages HTTPS listener configuration, X.509 certificates, and Let's Encrypt ACME issuance.
package tlsadmin

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	ManagedTLSDir     = "/etc/satronix/tls"
	ManagedCertPath   = "/etc/satronix/tls/cert.pem"
	ManagedKeyPath    = "/etc/satronix/tls/key.pem"
	ManagedConfigPath = "/etc/satronix/tls/config.json"

	DefaultHTTPSPort = 443
	ACMEHTTPPort     = 80
	RollbackTimeout  = 90 * time.Second
	ApplyDelay       = 250 * time.Millisecond

	SourceSelfSigned  = "self_signed"
	SourceCustom      = "custom"
	SourceLetsEncrypt = "letsencrypt"

	LetsEncryptProductionURL = "https://acme-v02.api.letsencrypt.org/directory"
	LetsEncryptStagingURL    = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

var (
	domainLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	emailPattern       = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

type CertificateInfo struct {
	Present           bool       `json:"present"`
	Source            string     `json:"source,omitempty"`
	Subject           string     `json:"subject,omitempty"`
	Issuer            string     `json:"issuer,omitempty"`
	DNSNames          []string   `json:"dnsNames,omitempty"`
	IPAddresses       []string   `json:"ipAddresses,omitempty"`
	NotBefore         *time.Time `json:"notBefore,omitempty"`
	NotAfter          *time.Time `json:"notAfter,omitempty"`
	FingerprintSHA256 string     `json:"fingerprintSha256,omitempty"`
	SelfSigned        bool       `json:"selfSigned,omitempty"`
}

type ACMEConfig struct {
	AutoRenew    bool       `json:"autoRenew"`
	Domain       string     `json:"domain,omitempty"`
	Email        string     `json:"email,omitempty"`
	Staging      bool       `json:"staging"`
	DirectoryURL string     `json:"-"`
	LastAttempt  *time.Time `json:"lastAttempt,omitempty"`
	LastSuccess  *time.Time `json:"lastSuccess,omitempty"`
	LastError    string     `json:"lastError,omitempty"`
}

type APIConfig struct {
	Enabled         bool   `json:"enabled"`
	HTTPSPort       int    `json:"httpsPort"`
	RedirectHTTP    bool   `json:"redirectHttp"`
	ChallengeActive bool   `json:"challengeActive"`
	CertPath        string `json:"certPath"`
	KeyPath         string `json:"keyPath"`
	Revision        uint64 `json:"revision"`
}

type PendingState struct {
	PreviousEnabled  bool      `json:"previousEnabled"`
	TargetEnabled    bool      `json:"targetEnabled"`
	TargetPort       int       `json:"targetPort"`
	AppliedAt        time.Time `json:"appliedAt"`
	Deadline         time.Time `json:"deadline"`
	SecondsRemaining int       `json:"secondsRemaining"`
	Applying         bool      `json:"applying"`
	LastError        string    `json:"lastError,omitempty"`
}

type ManagedCertificate struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	IsDefault   bool            `json:"isDefault"`
	Services    []string        `json:"services,omitempty"`
	Info        CertificateInfo `json:"info"`
	CreatedAt   time.Time       `json:"createdAt"`
}

type PendingCSR struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	CommonName   string    `json:"commonName"`
	Organization string    `json:"organization,omitempty"`
	DNSNames     []string  `json:"dnsNames,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

type Snapshot struct {
	Available          bool                 `json:"available"`
	Enabled            bool                 `json:"enabled"`
	HTTPSPort          int                  `json:"httpsPort"`
	RedirectHTTP       bool                 `json:"redirectHttp"`
	Certificate        CertificateInfo      `json:"certificate"`
	Certificates       []ManagedCertificate `json:"certificates"`
	CSRs               []PendingCSR         `json:"csrs"`
	ACME               ACMEConfig           `json:"acme"`
	Pending            *PendingState        `json:"pending,omitempty"`
	Issuing            bool                 `json:"issuing"`
	ConfigConflict     bool                 `json:"configConflict"`
	ConfigIssue        string               `json:"configIssue,omitempty"`
	LastRollbackReason string               `json:"lastRollbackReason,omitempty"`
	Revision           uint64               `json:"revision"`
}

type PolicyRequest struct {
	Enabled      bool `json:"enabled"`
	HTTPSPort    int  `json:"httpsPort"`
	RedirectHTTP bool `json:"redirectHttp"`
}

type SelfSignedRequest struct {
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	CommonName  string   `json:"commonName,omitempty"`
	DNSNames    []string `json:"dnsNames,omitempty"`
	IPAddresses []string `json:"ipAddresses,omitempty"`
	Days        int      `json:"days,omitempty"`
	SetDefault  *bool    `json:"setDefault,omitempty"`
}

type CustomCertRequest struct {
	Name           string `json:"name,omitempty"`
	Description    string `json:"description,omitempty"`
	CertificatePEM string `json:"certificatePem"`
	PrivateKeyPEM  string `json:"privateKeyPem,omitempty"`
	CSRId          string `json:"csrId,omitempty"`
	SetDefault     *bool  `json:"setDefault,omitempty"`
}

type CSRRequest struct {
	Name         string   `json:"name,omitempty"`
	CommonName   string   `json:"commonName"`
	Organization string   `json:"organization,omitempty"`
	Country      string   `json:"country,omitempty"`
	DNSNames     []string `json:"dnsNames,omitempty"`
	IPAddresses  []string `json:"ipAddresses,omitempty"`
}

type CSRResult struct {
	CSR    PendingCSR `json:"csr"`
	CSRPEM string     `json:"csrPem"`
}

type SetDefaultCertRequest struct {
	ID string `json:"id"`
}

type ExportCertResult struct {
	Name           string `json:"name"`
	CertificatePEM string `json:"certificatePem"`
}

type ACMEIssueRequest struct {
	Domain       string `json:"domain"`
	Email        string `json:"email,omitempty"`
	Staging      bool   `json:"staging"`
	AutoRenew    bool   `json:"autoRenew"`
	DirectoryURL string `json:"directoryUrl,omitempty"`
}

type ACMEConfigRequest struct {
	AutoRenew bool   `json:"autoRenew"`
	Domain    string `json:"domain,omitempty"`
	Email     string `json:"email,omitempty"`
	Staging   bool   `json:"staging"`
}

type State struct {
	Enabled            bool                 `json:"enabled"`
	HTTPSPort          int                  `json:"httpsPort"`
	RedirectHTTP       bool                 `json:"redirectHttp"`
	CertSource         string               `json:"certSource,omitempty"`
	Certificates       []ManagedCertificate `json:"certificates,omitempty"`
	CSRs               []PendingCSR         `json:"csrs,omitempty"`
	ACME               ACMEConfig           `json:"acme"`
	ExpectedCertSHA256 string               `json:"expectedCertSha256,omitempty"`
	ExpectedKeySHA256  string               `json:"expectedKeySha256,omitempty"`
	ExpectedCfgSHA256  string               `json:"expectedCfgSha256,omitempty"`
	ExpectedFilesSet   bool                 `json:"expectedFilesSet"`
}

func EmptyState() State {
	return State{
		Enabled:      false,
		HTTPSPort:    DefaultHTTPSPort,
		Certificates: []ManagedCertificate{},
		CSRs:         []PendingCSR{},
	}
}

func (s State) Clone() State {
	return s
}

func (r PolicyRequest) Validate(sshPort int) error {
	if r.HTTPSPort < 1 || r.HTTPSPort > 65535 {
		return storage.Failed("invalid_https_port")
	}
	switch r.HTTPSPort {
	case 22, 80, 445, 2222, 5353, 8080:
		return storage.Failed("https_port_reserved")
	}
	if sshPort > 0 && r.HTTPSPort == sshPort {
		return storage.Failed("https_port_reserved")
	}
	return nil
}

func NormalizePublicDomain(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(parts) == 0 || len(parts) > 5 {
		return nil, storage.Failed("invalid_domain")
	}
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(p)), ".")
		if d == "" || len(d) > 253 || !strings.Contains(d, ".") || strings.HasSuffix(d, ".local") || strings.HasSuffix(d, ".internal") || strings.HasSuffix(d, ".localhost") {
			return nil, storage.Failed("invalid_domain")
		}
		if _, err := netip.ParseAddr(d); err == nil {
			return nil, storage.Failed("invalid_domain")
		}
		labels := strings.Split(d, ".")
		for _, label := range labels {
			if !domainLabelPattern.MatchString(label) {
				return nil, storage.Failed("invalid_domain")
			}
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out, nil
}

func ValidateEmail(raw string) (string, error) {
	e := strings.TrimSpace(raw)
	if e == "" {
		return "", nil
	}
	if len(e) > 254 || !emailPattern.MatchString(e) {
		return "", storage.Failed("invalid_email")
	}
	return e, nil
}

func ValidateDirectoryURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", storage.Failed("invalid_request")
	}
	return trimmed, nil
}

func (r SelfSignedRequest) Normalized() (SelfSignedRequest, error) {
	cn := strings.TrimSpace(r.CommonName)
	if cn == "" {
		cn = "satronix.local"
	}
	if len(cn) > 128 || strings.ContainsAny(cn, "\r\n") {
		return SelfSignedRequest{}, storage.Failed("invalid_request")
	}
	dns := []string{"satronix.local"}
	for _, raw := range r.DNSNames {
		name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if name == "" || len(name) > 253 || strings.ContainsAny(name, " \t\r\n") {
			return SelfSignedRequest{}, storage.Failed("invalid_domain")
		}
		if !slices.Contains(dns, name) {
			dns = append(dns, name)
		}
	}
	ips := []string{}
	for _, raw := range r.IPAddresses {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || addr.IsMulticast() || addr.IsUnspecified() {
			return SelfSignedRequest{}, storage.Failed("invalid_ip_address")
		}
		norm := addr.Unmap().String()
		if !slices.Contains(ips, norm) {
			ips = append(ips, norm)
		}
	}
	days := r.Days
	if days == 0 {
		days = 365
	}
	if days < 1 || days > 3650 {
		return SelfSignedRequest{}, storage.Failed("invalid_request")
	}
	return SelfSignedRequest{
		CommonName:  cn,
		DNSNames:    dns,
		IPAddresses: ips,
		Days:        days,
	}, nil
}

func (r ACMEIssueRequest) Normalized() (ACMEIssueRequest, []string, error) {
	domains, err := NormalizePublicDomain(r.Domain)
	if err != nil {
		return ACMEIssueRequest{}, nil, err
	}
	email, err := ValidateEmail(r.Email)
	if err != nil {
		return ACMEIssueRequest{}, nil, err
	}
	dirURL, err := ValidateDirectoryURL(r.DirectoryURL)
	if err != nil {
		return ACMEIssueRequest{}, nil, err
	}
	return ACMEIssueRequest{
		Domain:       strings.Join(domains, ", "),
		Email:        email,
		Staging:      r.Staging,
		AutoRenew:    r.AutoRenew,
		DirectoryURL: dirURL,
	}, domains, nil
}
