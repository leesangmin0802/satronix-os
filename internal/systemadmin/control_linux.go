//go:build linux

package systemadmin

import (
	"context"
	"strings"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func (LinuxBackend) ExecutePower(ctx context.Context, action string) error {
	sub := ""
	switch action {
	case "reboot":
		sub = "reboot"
	case "shutdown":
		sub = "poweroff"
	default:
		return storage.Failed("invalid_power_action")
	}
	// Run asynchronously after a brief delay so the HTTP response finishes cleanly.
	go func() {
		time.Sleep(450 * time.Millisecond)
		_ = runCommand(context.Background(), 15*time.Second, syncBinary)
		_ = runCommand(context.Background(), 15*time.Second, systemctlBinary, sub)
	}()
	return nil
}

func (LinuxBackend) ObserveManagedServices(ctx context.Context, specs []ManagedServiceSpec) []ManagedServiceStatus {
	out := make([]ManagedServiceStatus, 0, len(specs))
	for _, spec := range specs {
		unit := spec.Unit
		if unit == "ssh.service" {
			unit = sshUnitName(ctx)
		}
		status := ManagedServiceStatus{
			Unit:     spec.Unit,
			Label:    spec.Label,
			Href:     spec.Href,
			SubState: "unknown",
		}
		show, err := commandOutput(ctx, 4*time.Second, systemctlBinary, "show", "-p", "LoadState", "-p", "ActiveState", "-p", "SubState", "-p", "UnitFileState", unit)
		if err != nil {
			out = append(out, status)
			continue
		}
		for _, line := range strings.Split(show, "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if !ok {
				continue
			}
			switch k {
			case "LoadState":
				status.Installed = v == "loaded"
			case "ActiveState":
				status.Active = v == "active"
			case "SubState":
				if v != "" {
					status.SubState = v
				}
			case "UnitFileState":
				status.Enabled = v == "enabled" || v == "enabled-runtime" || v == "static"
			}
		}
		out = append(out, status)
	}
	return out
}

func (LinuxBackend) ControlManagedService(ctx context.Context, unit string, action string) error {
	target := unit
	if target == "ssh.service" {
		target = sshUnitName(ctx)
	}
	switch action {
	case "start", "stop", "restart":
	default:
		return storage.Failed("invalid_service_action")
	}
	if err := runCommand(ctx, 15*time.Second, systemctlBinary, action, target); err != nil {
		return storage.Failed("service_action_failed")
	}
	return nil
}
