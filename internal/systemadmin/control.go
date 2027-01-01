package systemadmin

import (
	"context"
	"strings"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

// PowerRequest triggers a safe system reboot or poweroff.
type PowerRequest struct {
	Action string `json:"action"` // "reboot" | "shutdown"
}

func (r PowerRequest) Validate() error {
	switch strings.TrimSpace(r.Action) {
	case "reboot", "shutdown":
		return nil
	default:
		return storage.Failed("invalid_power_action")
	}
}

// ManagedServiceSpec defines an allowlisted systemd service that can be controlled from the console.
type ManagedServiceSpec struct {
	Unit  string
	Label string
	Href  string
}

var allowedManagedServices = []ManagedServiceSpec{
	{Unit: "ssh.service", Label: "SSH 서비스", Href: "#/connectivity/terminal"},
	{Unit: "smbd.service", Label: "SMB 파일 공유", Href: "#/files/services"},
	{Unit: "avahi-daemon.service", Label: "mDNS (satronix.local)", Href: "#/connectivity/network"},
	{Unit: "docker.service", Label: "Docker 컨테이너", Href: "#/packages/containers"},
	{Unit: "systemd-timesyncd.service", Label: "NTP 시간 동기화", Href: "#/system/region"},
	{Unit: "nginx.service", Label: "Nginx 웹 서버", Href: "#/packages/webserver"},
	{Unit: "apache2.service", Label: "Apache 웹 서버", Href: "#/packages/webserver"},
	{Unit: "caddy.service", Label: "Caddy 웹 서버", Href: "#/packages/webserver"},
	{Unit: "lighttpd.service", Label: "Lighttpd 웹 서버", Href: "#/packages/webserver"},
}

// AllowedManagedServices returns a copy of the allowlisted services.
func AllowedManagedServices() []ManagedServiceSpec {
	out := make([]ManagedServiceSpec, len(allowedManagedServices))
	copy(out, allowedManagedServices)
	return out
}

func FindManagedService(unit string) (ManagedServiceSpec, bool) {
	clean := strings.TrimSpace(unit)
	for _, spec := range allowedManagedServices {
		if spec.Unit == clean {
			return spec, true
		}
	}
	return ManagedServiceSpec{}, false
}

// ManagedServiceStatus represents the observed runtime state of a managed systemd unit.
type ManagedServiceStatus struct {
	Unit      string `json:"unit"`
	Label     string `json:"label"`
	Href      string `json:"href"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Active    bool   `json:"active"`
	SubState  string `json:"subState"`
}

type ManagedServicesSnapshot struct {
	Available bool                   `json:"available"`
	Services  []ManagedServiceStatus `json:"services"`
}

type ServiceActionRequest struct {
	Action string `json:"action"` // "start" | "stop" | "restart"
}

func (r ServiceActionRequest) Validate() error {
	switch strings.TrimSpace(r.Action) {
	case "start", "stop", "restart":
		return nil
	default:
		return storage.Failed("invalid_service_action")
	}
}

type PowerBackend interface {
	ExecutePower(ctx context.Context, action string) error
}

type ServiceControlBackend interface {
	ObserveManagedServices(ctx context.Context, specs []ManagedServiceSpec) []ManagedServiceStatus
	ControlManagedService(ctx context.Context, unit string, action string) error
}

func (m *Manager) Power(ctx context.Context, req PowerRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	power, ok := m.backend.(PowerBackend)
	if !ok {
		return storage.Failed("system_unavailable")
	}
	return power.ExecutePower(ctx, strings.TrimSpace(req.Action))
}

func (m *Manager) ManagedServices(ctx context.Context) ManagedServicesSnapshot {
	ctrl, ok := m.backend.(ServiceControlBackend)
	if !ok {
		return ManagedServicesSnapshot{Available: false, Services: []ManagedServiceStatus{}}
	}
	items := ctrl.ObserveManagedServices(ctx, AllowedManagedServices())
	if items == nil {
		items = []ManagedServiceStatus{}
	}
	return ManagedServicesSnapshot{Available: true, Services: items}
}

func (m *Manager) ControlManagedService(ctx context.Context, unit string, req ServiceActionRequest) (ManagedServicesSnapshot, error) {
	spec, ok := FindManagedService(unit)
	if !ok {
		return ManagedServicesSnapshot{}, storage.Failed("service_not_allowed")
	}
	if err := req.Validate(); err != nil {
		return ManagedServicesSnapshot{}, err
	}
	ctrl, ok := m.backend.(ServiceControlBackend)
	if !ok {
		return ManagedServicesSnapshot{}, storage.Failed("system_unavailable")
	}
	if err := ctrl.ControlManagedService(ctx, spec.Unit, strings.TrimSpace(req.Action)); err != nil {
		return ManagedServicesSnapshot{}, err
	}
	return m.ManagedServices(ctx), nil
}
