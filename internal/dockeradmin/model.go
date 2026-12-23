// Package dockeradmin manages containers and bounded Compose deployments through the root agent.
package dockeradmin

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
	"go.yaml.in/yaml/v3"
)

const MaxComposeBytes = 64 << 10
const MaxRequestBytes = 2*MaxComposeBytes + 4096

var containerID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var projectName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
var resourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
var imageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,255}$`)
var imageID = regexp.MustCompile(`^(sha256:)?[a-f0-9]{12,64}$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

func ValidContainerID(id string) bool   { return containerID.MatchString(id) }
func ValidProjectName(name string) bool { return projectName.MatchString(name) }
func ValidImageRef(ref string) bool     { return imageName.MatchString(ref) }
func ValidImageID(id string) bool       { return imageID.MatchString(id) }

type Container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Ports   string `json:"ports"`
	Project string `json:"project"`
}
type Image struct {
	ID        string `json:"id"`
	Reference string `json:"reference"`
	Tag       string `json:"tag"`
	SizeBytes uint64 `json:"sizeBytes"`
	CreatedAt string `json:"createdAt"`
	InUse     bool   `json:"inUse"`
}
type Project struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	ComposeName          string    `json:"composeName"`
	Digest               string    `json:"digest"`
	ObservedDigest       string    `json:"observedDigest,omitempty"`
	ConfigurationChanged bool      `json:"configurationChanged,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}
type Action struct {
	Action       string `json:"action"`
	ID           string `json:"id,omitempty"`
	Name         string `json:"name,omitempty"`
	YAML         string `json:"yaml,omitempty"`
	Confirmation string `json:"confirmation,omitempty"`
}
type Job struct {
	ID         string    `json:"id"`
	Action     string    `json:"action"`
	TargetID   string    `json:"targetId"`
	TargetName string    `json:"targetName"`
	State      string    `json:"state"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (job Job) Terminal() bool { return job.State == "complete" || job.State == "failed" }

type Snapshot struct {
	Available  bool        `json:"available"`
	Containers []Container `json:"containers"`
	Images     []Image     `json:"images"`
	Projects   []Project   `json:"projects"`
	Jobs       []Job       `json:"jobs"`
	BindPaths  []string    `json:"bindPaths"`
}
type Logs struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

type composeEnvironment map[string]string

func (environment *composeEnvironment) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		var values map[string]string
		if err := node.Decode(&values); err != nil {
			return err
		}
		*environment = values
		return nil
	}
	if node.Kind != yaml.SequenceNode {
		return storage.Failed("compose_invalid")
	}
	values := make(map[string]string)
	for _, item := range node.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return storage.Failed("compose_invalid")
		}
		key, value, ok := strings.Cut(item.Value, "=")
		if !ok || !envName.MatchString(key) {
			return storage.Failed("compose_invalid")
		}
		if _, exists := values[key]; exists {
			return storage.Failed("compose_invalid")
		}
		values[key] = value
	}
	*environment = values
	return nil
}

type composeService struct {
	Image       string             `yaml:"image" json:"image"`
	Command     any                `yaml:"command" json:"command,omitempty"`
	Environment composeEnvironment `yaml:"environment" json:"environment,omitempty"`
	Ports       []string           `yaml:"ports" json:"ports,omitempty"`
	Volumes     []string           `yaml:"volumes" json:"volumes,omitempty"`
	Restart     string             `yaml:"restart" json:"restart,omitempty"`
	DependsOn   []string           `yaml:"depends_on" json:"depends_on,omitempty"`
	User        string             `yaml:"user" json:"user,omitempty"`
	ReadOnly    bool               `yaml:"read_only" json:"read_only,omitempty"`
}
type composeSpec struct {
	Version  string                    `yaml:"version" json:"-"`
	Services map[string]composeService `yaml:"services" json:"services"`
	Volumes  map[string]struct{}       `yaml:"volumes" json:"volumes,omitempty"`
}

// Decode the input before invoking Compose. Only fields that cannot request host
// privileges, host networking, arbitrary host paths, or additional config files
// are accepted. The normalized JSON document is also valid Compose YAML.
func NormalizeCompose(input string, allowedPaths []string) ([]byte, error) {
	if len(input) == 0 || len(input) > MaxComposeBytes {
		return nil, storage.Failed("compose_invalid")
	}
	var root yaml.Node
	decoder := yaml.NewDecoder(strings.NewReader(input))
	if decoder.Decode(&root) != nil || !safeYAML(&root, 0) {
		return nil, storage.Failed("compose_invalid")
	}
	var extra yaml.Node
	if decoder.Decode(&extra) != io.EOF {
		return nil, storage.Failed("compose_invalid")
	}
	var spec composeSpec
	decoder = yaml.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	if decoder.Decode(&spec) != nil || len(spec.Services) == 0 || len(spec.Services) > 24 || len(spec.Volumes) > 32 {
		return nil, storage.Failed("compose_unsupported")
	}
	for name := range spec.Volumes {
		if !resourceName.MatchString(name) {
			return nil, storage.Failed("compose_invalid")
		}
	}
	for name, service := range spec.Services {
		if !resourceName.MatchString(name) || !imageName.MatchString(service.Image) || len(service.Ports) > 32 || len(service.Volumes) > 32 || len(service.Environment) > 100 {
			return nil, storage.Failed("compose_invalid")
		}
		for _, port := range service.Ports {
			if !validPort(port) {
				return nil, storage.Failed("compose_invalid_port")
			}
		}
		for _, volume := range service.Volumes {
			if !validMount(volume, spec.Volumes, allowedPaths) {
				return nil, storage.Failed("compose_unsafe_volume")
			}
		}
		for _, dependency := range service.DependsOn {
			if _, exists := spec.Services[dependency]; !exists || dependency == name {
				return nil, storage.Failed("compose_invalid")
			}
		}
		switch service.Restart {
		case "", "no", "always", "unless-stopped", "on-failure":
		default:
			return nil, storage.Failed("compose_invalid")
		}
		if strings.ContainsAny(service.User, "$\r\n\x00") {
			return nil, storage.Failed("compose_invalid")
		}
		for key, value := range service.Environment {
			if !envName.MatchString(key) || strings.ContainsRune(value, 0) {
				return nil, storage.Failed("compose_invalid")
			}
			service.Environment[key] = escapeDollar(value)
		}
		switch command := service.Command.(type) {
		case nil:
		case string:
			service.Command = escapeDollar(command)
		case []any:
			for i, value := range command {
				literal, ok := value.(string)
				if !ok {
					return nil, storage.Failed("compose_invalid")
				}
				command[i] = escapeDollar(literal)
			}
		default:
			return nil, storage.Failed("compose_invalid")
		}
		spec.Services[name] = service
	}
	return json.MarshalIndent(spec, "", "  ")
}
func escapeDollar(value string) string { return strings.ReplaceAll(value, "$", "$$") }
func safeYAML(node *yaml.Node, depth int) bool {
	if depth > 32 || node.Kind == yaml.AliasNode || node.Anchor != "" {
		return false
	}
	if node.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || seen[key.Value] || key.Value == "<<" {
				return false
			}
			seen[key.Value] = true
		}
	}
	for _, child := range node.Content {
		if !safeYAML(child, depth+1) {
			return false
		}
	}
	return true
}
func validPort(value string) bool {
	value, protocol, ok := strings.Cut(value, "/")
	if ok && protocol != "tcp" && protocol != "udp" {
		return false
	}
	parts := strings.Split(value, ":")
	if len(parts) == 3 {
		ip := net.ParseIP(parts[0])
		if ip == nil || ip.To4() == nil {
			return false
		}
		parts = parts[1:]
	}
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}
func validMount(value string, volumes map[string]struct{}, allowed []string) bool {
	parts := strings.Split(value, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return false
	}
	source, target := parts[0], parts[1]
	if !strings.HasPrefix(target, "/") || target == "/" || path.Clean(target) != target || strings.ContainsAny(target, "$\r\n\x00") {
		return false
	}
	if len(parts) == 3 && parts[2] != "ro" && parts[2] != "rw" {
		return false
	}
	if resourceName.MatchString(source) {
		_, ok := volumes[source]
		return ok
	}
	for _, allowedPath := range allowed {
		if source == allowedPath {
			return true
		}
	}
	return false
}

// Revalidate normalized input with the current list of safe bind roots before up.
func CheckStoredCompose(value []byte, allowed []string) error {
	var spec composeSpec
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return storage.Failed("compose_invalid")
	}
	for _, service := range spec.Services {
		for _, mount := range service.Volumes {
			if !validMount(mount, spec.Volumes, allowed) {
				return storage.Failed("compose_unsafe_volume")
			}
		}
	}
	return nil
}
