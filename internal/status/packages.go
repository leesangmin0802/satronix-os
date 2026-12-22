package status

import (
	"bufio"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

// InstalledPackage identifies a user-facing application and its Debian package.
// The inventory deliberately excludes operating system dependencies.
type InstalledPackage struct {
	Application string `json:"application"`
	Name        string `json:"name"`
	Version     string `json:"version"`
}

var openJDKPackage = regexp.MustCompile(`^openjdk-[0-9]+-(jre|jdk)(-headless)?$`)
var phpPackage = regexp.MustCompile(`^php[0-9]+\.[0-9]+(-cli|-fpm)?$`)

func ApplicationForPackage(name string) string {
	switch name {
	case "docker-ce", "docker.io":
		return "docker"
	case "plexmediaserver":
		return "plex"
	case "default-jre", "default-jre-headless", "default-jdk", "default-jdk-headless":
		return "java"
	case "php", "php-cli", "php-fpm":
		return "php"
	case "nginx", "apache2", "caddy", "lighttpd":
		return "web-server"
	}
	if openJDKPackage.MatchString(name) {
		return "java"
	}
	if phpPackage.MatchString(name) {
		return "php"
	}
	return ""
}

// ReadInstalledPackages reads dpkg's status database without invoking package
// management commands. A missing or unreadable database is an error, not an empty inventory.
func ReadInstalledPackages(root fs.FS) ([]InstalledPackage, error) {
	file, err := root.Open("var/lib/dpkg/status")
	if err != nil {
		return nil, err
	}
	defer file.Close()

	result := make([]InstalledPackage, 0)
	seen := make(map[InstalledPackage]bool)
	var name, version, state string
	finish := func() {
		fields := strings.Fields(state)
		if len(fields) == 3 && fields[2] == "installed" && version != "" {
			if application := ApplicationForPackage(name); application != "" {
				item := InstalledPackage{Application: application, Name: name, Version: version}
				if !seen[item] {
					result = append(result, item)
					seen[item] = true
				}
			}
		}
		name, version, state = "", "", ""
	}

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			finish()
			continue
		}
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		switch key {
		case "Package":
			name = strings.TrimSpace(value)
		case "Version":
			version = strings.TrimSpace(value)
		case "Status":
			state = strings.TrimSpace(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	finish()
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].Version < result[j].Version
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}
