// Package webserveradmin manages Nginx, Apache, Caddy, Lighttpd, and PHP-FPM virtual hosts and web roots.
package webserveradmin

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const (
	EngineNginx    = "nginx"
	EngineApache   = "apache2"
	EngineCaddy    = "caddy"
	EngineLighttpd = "lighttpd"

	ModeStatic = "static"
	ModeProxy  = "proxy"

	DefaultWebPort      = 8081
	DefaultDocumentRoot = "/var/www/html"
	DefaultIndexFiles   = "index.php index.html index.htm"
	DefaultMaxUploadMB  = 64
	MaxSites            = 24
)

var AllEngines = []string{EngineNginx, EngineApache, EngineCaddy, EngineLighttpd}

var (
	siteIDPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	serverNamePattern = regexp.MustCompile(`^(_|\*\.[a-zA-Z0-9.-]+|[a-zA-Z0-9][a-zA-Z0-9.-]{0,126})$`)
	indexTokenPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
)

type EngineStatus struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	PackageName string `json:"packageName"`
	Unit        string `json:"unit"`
	Installed   bool   `json:"installed"`
	Active      bool   `json:"active"`
	Version     string `json:"version,omitempty"`
}

type PHPStatus struct {
	Installed  bool   `json:"installed"`
	Active     bool   `json:"active"`
	Version    string `json:"version,omitempty"`
	Unit       string `json:"unit,omitempty"`
	SocketPath string `json:"socketPath,omitempty"`
}

type ShareRoot struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	VolumeName string `json:"volumeName"`
	Path       string `json:"path"`
}

type Site struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Enabled      bool   `json:"enabled"`
	Port         int    `json:"port"`
	ServerName   string `json:"serverName"`
	Mode         string `json:"mode"` // "static" | "proxy"
	DocumentRoot string `json:"documentRoot"`
	IndexFiles   string `json:"indexFiles"`
	PHPEnabled   bool   `json:"phpEnabled"`
	AutoIndex    bool   `json:"autoIndex"`
	CORSEnabled  bool   `json:"corsEnabled"`
	ProxyTarget  string `json:"proxyTarget,omitempty"`
}

type Config struct {
	Enabled         bool   `json:"enabled"`
	Engine          string `json:"engine"`
	MaxUploadMB     int    `json:"maxUploadMB"`
	Compression     bool   `json:"compression"`
	SecurityHeaders bool   `json:"securityHeaders"`
	AccessLog       bool   `json:"accessLog"`
	Sites           []Site `json:"sites"`
}

type Snapshot struct {
	Available   bool           `json:"available"`
	AnyEngine   bool           `json:"anyEngine"`
	ServiceUp   bool           `json:"serviceUp"`
	Config      Config         `json:"config"`
	Engines     []EngineStatus `json:"engines"`
	PHP         PHPStatus      `json:"php"`
	ShareRoots  []ShareRoot    `json:"shareRoots"`
	HostIPs     []string       `json:"hostIps"`
	UpdatedAt   *time.Time     `json:"updatedAt,omitempty"`
	LastError   string         `json:"lastError,omitempty"`
	Revision    int            `json:"revision"`
}

type ServiceActionRequest struct {
	Action string `json:"action"` // "start" | "stop" | "restart" | "reload"
}

type InitRootRequest struct {
	DocumentRoot string `json:"documentRoot"`
	WithPHP      bool   `json:"withPhp"`
	Overwrite    bool   `json:"overwrite"`
}

type LogsResponse struct {
	Engine  string `json:"engine"`
	Content string `json:"content"`
}

func DefaultConfig() Config {
	return Config{
		Enabled:         true,
		Engine:          EngineNginx,
		MaxUploadMB:     DefaultMaxUploadMB,
		Compression:     true,
		SecurityHeaders: true,
		AccessLog:       true,
		Sites: []Site{
			{
				ID:           "default",
				Name:         "기본 웹사이트",
				Enabled:      true,
				Port:         DefaultWebPort,
				ServerName:   "_",
				Mode:         ModeStatic,
				DocumentRoot: DefaultDocumentRoot,
				IndexFiles:   DefaultIndexFiles,
				PHPEnabled:   false,
				AutoIndex:    false,
				CORSEnabled:  false,
			},
		},
	}
}

func EngineMeta(id string) (label, pkg, unit string, ok bool) {
	switch id {
	case EngineNginx:
		return "Nginx", "nginx", "nginx.service", true
	case EngineApache:
		return "Apache HTTP Server", "apache2", "apache2.service", true
	case EngineCaddy:
		return "Caddy", "caddy", "caddy.service", true
	case EngineLighttpd:
		return "Lighttpd", "lighttpd", "lighttpd.service", true
	default:
		return "", "", "", false
	}
}

func ValidateDocumentRoot(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 320 || !strings.HasPrefix(trimmed, "/") {
		return "", storage.Failed("invalid_document_root")
	}
	for _, ch := range trimmed {
		if ch < 32 || ch == 127 || strings.ContainsRune(`"';{}$\`+"`", ch) {
			return "", storage.Failed("invalid_document_root")
		}
	}
	cleaned := filepath.Clean(trimmed)
	allowedVarWWW := cleaned == "/var/www" || strings.HasPrefix(cleaned, "/var/www/")
	allowedVolumes := strings.HasPrefix(cleaned, "/srv/satronix/volumes/") && len(cleaned) > len("/srv/satronix/volumes/")
	if !allowedVarWWW && !allowedVolumes {
		return "", storage.Failed("document_root_not_allowed")
	}
	// Never expose internal recycle bins as a web root.
	for _, part := range strings.Split(cleaned, "/") {
		if part == ".recycle" || part == ".." {
			return "", storage.Failed("document_root_not_allowed")
		}
	}
	return cleaned, nil
}

func NormalizeIndexFiles(raw string) ([]string, error) {
	cleaned := strings.ReplaceAll(raw, ",", " ")
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		fields = strings.Fields(DefaultIndexFiles)
	}
	if len(fields) > 10 {
		return nil, storage.Failed("invalid_index_files")
	}
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, tok := range fields {
		if !indexTokenPattern.MatchString(tok) || strings.HasPrefix(tok, ".") {
			return nil, storage.Failed("invalid_index_files")
		}
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out, nil
}

func ValidateProxyTarget(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 256 {
		return "", storage.Failed("invalid_proxy_target")
	}
	for _, ch := range trimmed {
		if ch <= 32 || ch == 127 || strings.ContainsRune(`"';{}$\`+"`", ch) {
			return "", storage.Failed("invalid_proxy_target")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", storage.Failed("invalid_proxy_target")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func (c Config) Normalized(reservedPorts map[int]bool) (Config, error) {
	if _, _, _, ok := EngineMeta(c.Engine); !ok {
		return Config{}, storage.Failed("invalid_web_engine")
	}
	maxMB := c.MaxUploadMB
	if maxMB <= 0 {
		maxMB = DefaultMaxUploadMB
	}
	if maxMB < 1 || maxMB > 2048 {
		return Config{}, storage.Failed("invalid_max_upload")
	}
	if len(c.Sites) == 0 || len(c.Sites) > MaxSites {
		return Config{}, storage.Failed("invalid_web_sites")
	}

	outSites := make([]Site, 0, len(c.Sites))
	seenIDs := map[string]bool{}
	seenPortHost := map[string]bool{}

	for idx, s := range c.Sites {
		id := strings.ToLower(strings.TrimSpace(s.ID))
		if id == "" {
			id = fmt.Sprintf("site-%d", idx+1)
		}
		if !siteIDPattern.MatchString(id) || seenIDs[id] {
			return Config{}, storage.Failed("invalid_web_sites")
		}
		seenIDs[id] = true

		name := strings.TrimSpace(s.Name)
		if name == "" {
			name = fmt.Sprintf("웹사이트 %d", idx+1)
		}
		if len([]rune(name)) > 64 {
			return Config{}, storage.Failed("invalid_web_sites")
		}
		for _, ch := range name {
			if ch < 32 || ch == 127 {
				return Config{}, storage.Failed("invalid_web_sites")
			}
		}

		if s.Port < 1 || s.Port > 65535 {
			return Config{}, storage.Failed("invalid_web_port")
		}
		if reservedPorts[s.Port] {
			return Config{}, storage.Failed("web_port_reserved")
		}

		serverName := strings.ToLower(strings.TrimSpace(s.ServerName))
		if serverName == "" {
			serverName = "_"
		}
		if !serverNamePattern.MatchString(serverName) {
			return Config{}, storage.Failed("invalid_server_name")
		}

		bindKey := fmt.Sprintf("%d:%s", s.Port, serverName)
		if s.Enabled {
			if seenPortHost[bindKey] {
				return Config{}, storage.Failed("duplicate_site_binding")
			}
			seenPortHost[bindKey] = true
		}

		mode := strings.ToLower(strings.TrimSpace(s.Mode))
		if mode == "" {
			mode = ModeStatic
		}
		if mode != ModeStatic && mode != ModeProxy {
			return Config{}, storage.Failed("invalid_web_mode")
		}

		var docRoot string
		var indexJoined string
		var proxyURL string
		var err error

		if mode == ModeStatic {
			docRoot, err = ValidateDocumentRoot(s.DocumentRoot)
			if err != nil {
				return Config{}, err
			}
			idxList, idxErr := NormalizeIndexFiles(s.IndexFiles)
			if idxErr != nil {
				return Config{}, idxErr
			}
			indexJoined = strings.Join(idxList, " ")
		} else {
			if strings.TrimSpace(s.DocumentRoot) != "" {
				if clean, rErr := ValidateDocumentRoot(s.DocumentRoot); rErr == nil {
					docRoot = clean
				} else {
					docRoot = DefaultDocumentRoot
				}
			} else {
				docRoot = DefaultDocumentRoot
			}
			indexJoined = DefaultIndexFiles
			proxyURL, err = ValidateProxyTarget(s.ProxyTarget)
			if err != nil {
				return Config{}, err
			}
		}

		outSites = append(outSites, Site{
			ID:           id,
			Name:         name,
			Enabled:      s.Enabled,
			Port:         s.Port,
			ServerName:   serverName,
			Mode:         mode,
			DocumentRoot: docRoot,
			IndexFiles:   indexJoined,
			PHPEnabled:   mode == ModeStatic && s.PHPEnabled,
			AutoIndex:    mode == ModeStatic && s.AutoIndex,
			CORSEnabled:  s.CORSEnabled,
			ProxyTarget:  proxyURL,
		})
	}

	return Config{
		Enabled:         c.Enabled,
		Engine:          c.Engine,
		MaxUploadMB:     maxMB,
		Compression:     c.Compression,
		SecurityHeaders: c.SecurityHeaders,
		AccessLog:       c.AccessLog,
		Sites:           outSites,
	}, nil
}

func (c Config) ActivePorts() []int {
	if !c.Enabled {
		return nil
	}
	var ports []int
	for _, s := range c.Sites {
		if s.Enabled && !slices.Contains(ports, s.Port) {
			ports = append(ports, s.Port)
		}
	}
	slices.Sort(ports)
	return ports
}
