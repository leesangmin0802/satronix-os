package webserveradmin

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const ManagedHeader = "# Managed by SatronixOS Web Server Manager. Do not edit manually.\n"

// RenderNginx renders /etc/nginx/conf.d/satronix-webserver.conf.
func RenderNginx(cfg Config, phpSocket string) string {
	var b strings.Builder
	b.WriteString(ManagedHeader)
	if !cfg.Enabled {
		return b.String()
	}
	b.WriteString("server_tokens off;\n")
	b.WriteString(fmt.Sprintf("client_max_body_size %dm;\n", cfg.MaxUploadMB))

	defaultPerPort := map[int]bool{}
	for _, site := range cfg.Sites {
		if !site.Enabled {
			continue
		}
		isDefault := !defaultPerPort[site.Port] && site.ServerName == "_"
		if isDefault {
			defaultPerPort[site.Port] = true
		}
		listen := strconv.Itoa(site.Port)
		if isDefault {
			listen += " default_server"
		}
		b.WriteString("\nserver {\n")
		b.WriteString(fmt.Sprintf("    listen %s;\n", listen))
		b.WriteString(fmt.Sprintf("    listen [::]:%s;\n", listen))
		b.WriteString(fmt.Sprintf("    server_name %s;\n", site.ServerName))
		if !cfg.AccessLog {
			b.WriteString("    access_log off;\n")
		}
		if cfg.Compression {
			b.WriteString("    gzip on;\n")
			b.WriteString("    gzip_types text/plain text/css application/json application/javascript text/xml application/xml image/svg+xml;\n")
		}
		if cfg.SecurityHeaders {
			b.WriteString("    add_header X-Content-Type-Options \"nosniff\" always;\n")
			b.WriteString("    add_header X-Frame-Options \"SAMEORIGIN\" always;\n")
			b.WriteString("    add_header Referrer-Policy \"strict-origin-when-cross-origin\" always;\n")
		}
		if site.CORSEnabled {
			b.WriteString("    add_header Access-Control-Allow-Origin \"*\" always;\n")
		}

		// Protect dotfiles (.git, .env, .ht*) and Satronix recycle bin.
		b.WriteString("    location ~ /\\.(?!well-known) { deny all; }\n")
		b.WriteString("    location ^~ /.recycle { deny all; }\n")

		if site.Mode == ModeProxy {
			b.WriteString("    location / {\n")
			b.WriteString(fmt.Sprintf("        proxy_pass %s;\n", site.ProxyTarget))
			b.WriteString("        proxy_http_version 1.1;\n")
			b.WriteString("        proxy_set_header Host $host;\n")
			b.WriteString("        proxy_set_header X-Real-IP $remote_addr;\n")
			b.WriteString("        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n")
			b.WriteString("        proxy_set_header X-Forwarded-Proto $scheme;\n")
			b.WriteString("        proxy_set_header Upgrade $http_upgrade;\n")
			b.WriteString("        proxy_set_header Connection \"upgrade\";\n")
			b.WriteString("    }\n")
		} else {
			b.WriteString(fmt.Sprintf("    root %s;\n", site.DocumentRoot))
			b.WriteString(fmt.Sprintf("    index %s;\n", site.IndexFiles))
			if site.AutoIndex {
				b.WriteString("    autoindex on;\n")
			}
			b.WriteString("    location / {\n")
			b.WriteString("        try_files $uri $uri/ =404;\n")
			b.WriteString("    }\n")
			if site.PHPEnabled && phpSocket != "" {
				b.WriteString("    location ~ \\.php$ {\n")
				b.WriteString("        try_files $uri =404;\n")
				b.WriteString("        include fastcgi_params;\n")
				b.WriteString("        fastcgi_index index.php;\n")
				b.WriteString("        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;\n")
				b.WriteString(fmt.Sprintf("        fastcgi_pass unix:%s;\n", phpSocket))
				b.WriteString("    }\n")
			}
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// RenderApachePorts renders /etc/apache2/ports.conf with only active Satronix ports.
func RenderApachePorts(cfg Config) string {
	var b strings.Builder
	b.WriteString(ManagedHeader)
	for _, port := range cfg.ActivePorts() {
		b.WriteString(fmt.Sprintf("Listen %d\n", port))
	}
	return b.String()
}

// RenderApacheSites renders /etc/apache2/sites-available/satronix-webserver.conf.
func RenderApacheSites(cfg Config, phpSocket string) string {
	var b strings.Builder
	b.WriteString(ManagedHeader)
	if !cfg.Enabled {
		return b.String()
	}
	b.WriteString("ServerTokens Prod\n")
	b.WriteString("ServerSignature Off\n")
	b.WriteString(fmt.Sprintf("LimitRequestBody %d\n", int64(cfg.MaxUploadMB)*1024*1024))

	for _, site := range cfg.Sites {
		if !site.Enabled {
			continue
		}
		b.WriteString(fmt.Sprintf("\n<VirtualHost *:%d>\n", site.Port))
		if site.ServerName != "_" {
			b.WriteString(fmt.Sprintf("    ServerName %s\n", site.ServerName))
		}
		if cfg.AccessLog {
			b.WriteString("    CustomLog ${APACHE_LOG_DIR}/access.log combined\n")
		}
		b.WriteString("    ErrorLog ${APACHE_LOG_DIR}/error.log\n")

		if cfg.SecurityHeaders {
			b.WriteString("    <IfModule mod_headers.c>\n")
			b.WriteString("        Header always set X-Content-Type-Options \"nosniff\"\n")
			b.WriteString("        Header always set X-Frame-Options \"SAMEORIGIN\"\n")
			if site.CORSEnabled {
				b.WriteString("        Header always set Access-Control-Allow-Origin \"*\"\n")
			}
			b.WriteString("    </IfModule>\n")
		} else if site.CORSEnabled {
			b.WriteString("    <IfModule mod_headers.c>\n")
			b.WriteString("        Header always set Access-Control-Allow-Origin \"*\"\n")
			b.WriteString("    </IfModule>\n")
		}

		if site.Mode == ModeProxy {
			b.WriteString("    ProxyPreserveHost On\n")
			b.WriteString(fmt.Sprintf("    ProxyPass / %s/\n", site.ProxyTarget))
			b.WriteString(fmt.Sprintf("    ProxyPassReverse / %s/\n", site.ProxyTarget))
		} else {
			b.WriteString(fmt.Sprintf("    DocumentRoot \"%s\"\n", site.DocumentRoot))
			b.WriteString(fmt.Sprintf("    DirectoryIndex %s\n", site.IndexFiles))
			opts := "-Indexes +FollowSymLinks"
			if site.AutoIndex {
				opts = "+Indexes +FollowSymLinks"
			}
			b.WriteString(fmt.Sprintf("    <Directory \"%s\">\n", site.DocumentRoot))
			b.WriteString(fmt.Sprintf("        Options %s\n", opts))
			b.WriteString("        AllowOverride All\n")
			b.WriteString("        Require all granted\n")
			b.WriteString("    </Directory>\n")
			b.WriteString("    <DirectoryMatch \"/(\\.(?!well-known)|\\.recycle)\">\n")
			b.WriteString("        Require all denied\n")
			b.WriteString("    </DirectoryMatch>\n")
			if site.PHPEnabled && phpSocket != "" {
				b.WriteString("    <FilesMatch \\.php$>\n")
				b.WriteString(fmt.Sprintf("        SetHandler \"proxy:unix:%s|fcgi://localhost\"\n", phpSocket))
				b.WriteString("    </FilesMatch>\n")
			}
		}
		b.WriteString("</VirtualHost>\n")
	}
	return b.String()
}

// RenderCaddy renders /etc/caddy/Caddyfile.
func RenderCaddy(cfg Config, phpSocket string) string {
	var b strings.Builder
	b.WriteString(ManagedHeader)
	b.WriteString("{\n    auto_https off\n    admin off\n}\n")
	if !cfg.Enabled {
		return b.String()
	}

	for _, site := range cfg.Sites {
		if !site.Enabled {
			continue
		}
		addr := fmt.Sprintf(":%d", site.Port)
		if site.ServerName != "_" {
			addr = fmt.Sprintf("http://%s:%d", site.ServerName, site.Port)
		}
		b.WriteString(fmt.Sprintf("\n%s {\n", addr))
		b.WriteString(fmt.Sprintf("    request_body {\n        max_size %dMB\n    }\n", cfg.MaxUploadMB))
		if cfg.Compression {
			b.WriteString("    encode gzip\n")
		}
		if cfg.SecurityHeaders || site.CORSEnabled {
			b.WriteString("    header {\n")
			if cfg.SecurityHeaders {
				b.WriteString("        X-Content-Type-Options \"nosniff\"\n")
				b.WriteString("        X-Frame-Options \"SAMEORIGIN\"\n")
			}
			if site.CORSEnabled {
				b.WriteString("        Access-Control-Allow-Origin \"*\"\n")
			}
			b.WriteString("        -Server\n")
			b.WriteString("    }\n")
		}
		b.WriteString("    @blocked path /.recycle* /.*\n")
		b.WriteString("    respond @blocked 403\n")

		if site.Mode == ModeProxy {
			b.WriteString(fmt.Sprintf("    reverse_proxy %s\n", site.ProxyTarget))
		} else {
			b.WriteString(fmt.Sprintf("    root * %s\n", site.DocumentRoot))
			if site.PHPEnabled && phpSocket != "" {
				b.WriteString(fmt.Sprintf("    php_fastcgi unix/%s\n", phpSocket))
			}
			if site.AutoIndex {
				b.WriteString("    file_server browse\n")
			} else {
				b.WriteString("    file_server\n")
			}
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// RenderLighttpd renders /etc/lighttpd/lighttpd.conf.
func RenderLighttpd(cfg Config, phpSocket string) string {
	var b strings.Builder
	b.WriteString(ManagedHeader)

	var enabledSites []Site
	needPHP := false
	for _, s := range cfg.Sites {
		if s.Enabled && s.Mode == ModeStatic {
			enabledSites = append(enabledSites, s)
			if s.PHPEnabled && phpSocket != "" {
				needPHP = true
			}
		}
	}

	b.WriteString("server.modules = (\n")
	b.WriteString("    \"mod_indexfile\",\n")
	b.WriteString("    \"mod_access\",\n")
	b.WriteString("    \"mod_dirlisting\",\n")
	if cfg.SecurityHeaders {
		b.WriteString("    \"mod_setenv\",\n")
	}
	if needPHP {
		b.WriteString("    \"mod_fastcgi\",\n")
	}
	b.WriteString("    \"mod_staticfile\"\n)\n\n")

	b.WriteString("server.username = \"www-data\"\n")
	b.WriteString("server.groupname = \"www-data\"\n")
	b.WriteString("server.pid-file = \"/run/lighttpd.pid\"\n")
	b.WriteString("server.errorlog = \"/var/log/lighttpd/error.log\"\n")
	b.WriteString("server.tag = \"SatronixOS\"\n")
	b.WriteString(fmt.Sprintf("server.max-request-size = %d\n", cfg.MaxUploadMB*1024))
	b.WriteString("url.access-deny = ( \"~\", \".inc\", \".recycle\", \".git\", \".env\" )\n")

	if len(enabledSites) == 0 || !cfg.Enabled {
		b.WriteString(fmt.Sprintf("server.document-root = \"%s\"\n", DefaultDocumentRoot))
		b.WriteString(fmt.Sprintf("server.port = %d\n", DefaultWebPort))
		return b.String()
	}

	primary := enabledSites[0]
	b.WriteString(fmt.Sprintf("server.document-root = \"%s\"\n", primary.DocumentRoot))
	b.WriteString(fmt.Sprintf("server.port = %d\n", primary.Port))

	idxTokens := strings.Fields(primary.IndexFiles)
	quoted := make([]string, 0, len(idxTokens))
	for _, t := range idxTokens {
		quoted = append(quoted, fmt.Sprintf("%q", t))
	}
	b.WriteString(fmt.Sprintf("index-file.names = ( %s )\n", strings.Join(quoted, ", ")))
	if primary.AutoIndex {
		b.WriteString("dir-listing.activate = \"enable\"\n")
	} else {
		b.WriteString("dir-listing.activate = \"disable\"\n")
	}

	if cfg.SecurityHeaders {
		b.WriteString("setenv.add-response-header = ( \"X-Content-Type-Options\" => \"nosniff\", \"X-Frame-Options\" => \"SAMEORIGIN\" )\n")
	}

	if needPHP {
		b.WriteString(fmt.Sprintf("\nfastcgi.server = ( \".php\" => (( \"socket\" => %q, \"broken-scriptfilename\" => \"enable\" )) )\n", phpSocket))
	}

	extraPorts := []int{primary.Port}
	for _, site := range enabledSites[1:] {
		if slices.Contains(extraPorts, site.Port) {
			continue
		}
		extraPorts = append(extraPorts, site.Port)
		b.WriteString(fmt.Sprintf("\n$SERVER[\"socket\"] == \":%d\" {\n", site.Port))
		b.WriteString(fmt.Sprintf("    server.document-root = %q\n", site.DocumentRoot))
		if site.AutoIndex {
			b.WriteString("    dir-listing.activate = \"enable\"\n")
		} else {
			b.WriteString("    dir-listing.activate = \"disable\"\n")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// SampleIndexContent generates a clean Korean SatronixOS test landing page.
func SampleIndexContent(engine string, withPHP bool, docRoot string) string {
	label, _, _, _ := EngineMeta(engine)
	if label == "" {
		label = engine
	}
	if withPHP {
		return fmt.Sprintf(`<?php
$phpVer = phpversion();
?>
<!doctype html>
<html lang="ko">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>SatronixOS 웹 서버</title>
  <style>
    body { margin: 0; min-height: 100vh; display: grid; place-items: center; font-family: -apple-system, BlinkMacSystemFont, "Noto Sans KR", sans-serif; background: #14171f; color: #f8fafc; }
    .box { max-width: 520px; padding: 32px; border-radius: 14px; background: #1e2330; border: 1px solid rgba(255,255,255,0.1); box-shadow: 0 18px 48px rgba(0,0,0,0.35); }
    .pill { display: inline-block; padding: 4px 10px; border-radius: 999px; background: rgba(14,165,233,0.16); color: #38bdf8; font-size: 12px; font-weight: 700; margin-bottom: 12px; }
    h1 { margin: 0 0 10px; font-size: 22px; }
    p { margin: 0 0 16px; color: #94a3b8; font-size: 14px; line-height: 1.6; }
    dl { margin: 0; display: grid; gap: 8px; font-size: 13px; border-top: 1px solid rgba(255,255,255,0.08); padding-top: 14px; }
    div.row { display: flex; justify-content: space-between; gap: 12px; }
    dt { color: #94a3b8; }
    dd { margin: 0; font-family: ui-monospace, monospace; color: #e2e8f0; }
  </style>
</head>
<body>
  <div class="box">
    <span class="pill">정상 작동 중 · PHP 연동됨</span>
    <h1>SatronixOS 웹 서버가 준비되었습니다</h1>
    <p>웹 파일 경로에 사이트 파일을 업로드하면 이 안내 페이지 대신 사용자 웹사이트가 표시됩니다.</p>
    <dl>
      <div class="row"><dt>웹 서버 엔진</dt><dd>%s</dd></div>
      <div class="row"><dt>PHP 런타임</dt><dd>PHP <?= htmlspecialchars($phpVer) ?></dd></div>
      <div class="row"><dt>웹 파일 경로</dt><dd>%s</dd></div>
    </dl>
  </div>
</body>
</html>
`, label, docRoot)
	}

	return fmt.Sprintf(`<!doctype html>
<html lang="ko">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>SatronixOS 웹 서버</title>
  <style>
    body { margin: 0; min-height: 100vh; display: grid; place-items: center; font-family: -apple-system, BlinkMacSystemFont, "Noto Sans KR", sans-serif; background: #14171f; color: #f8fafc; }
    .box { max-width: 520px; padding: 32px; border-radius: 14px; background: #1e2330; border: 1px solid rgba(255,255,255,0.1); box-shadow: 0 18px 48px rgba(0,0,0,0.35); }
    .pill { display: inline-block; padding: 4px 10px; border-radius: 999px; background: rgba(74,222,128,0.16); color: #4ade80; font-size: 12px; font-weight: 700; margin-bottom: 12px; }
    h1 { margin: 0 0 10px; font-size: 22px; }
    p { margin: 0 0 16px; color: #94a3b8; font-size: 14px; line-height: 1.6; }
    dl { margin: 0; display: grid; gap: 8px; font-size: 13px; border-top: 1px solid rgba(255,255,255,0.08); padding-top: 14px; }
    div.row { display: flex; justify-content: space-between; gap: 12px; }
    dt { color: #94a3b8; }
    dd { margin: 0; font-family: ui-monospace, monospace; color: #e2e8f0; }
  </style>
</head>
<body>
  <div class="box">
    <span class="pill">정상 작동 중</span>
    <h1>SatronixOS 웹 서버가 준비되었습니다</h1>
    <p>지정한 웹 파일 경로에 HTML·정적 자산 파일을 업로드하면 이 안내 페이지 대신 사용자 웹사이트가 표시됩니다.</p>
    <dl>
      <div class="row"><dt>웹 서버 엔진</dt><dd>%s</dd></div>
      <div class="row"><dt>웹 파일 경로</dt><dd>%s</dd></div>
    </dl>
  </div>
</body>
</html>
`, label, docRoot)
}
