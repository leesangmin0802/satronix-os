package packageadmin

import (
	"encoding/json"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"net/http"
	"regexp"
	"time"
)

var packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{1,127}$`)
var versionName = regexp.MustCompile(`^[0-9][a-zA-Z0-9+.:~\-]{0,127}$`)

func ValidName(s string) bool { return packageName.MatchString(s) }

type Package struct {
	Application string   `json:"application"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Candidate   string   `json:"candidate,omitempty"`
	Versions    []string `json:"versions,omitempty"`
	Description string   `json:"description,omitempty"`
}
type Job struct {
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	Name      string    `json:"name"`
	Version   string    `json:"version,omitempty"`
	State     string    `json:"state"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (j Job) Terminal() bool { return j.State == "complete" || j.State == "failed" }

type Action struct {
	Action       string `json:"action"`
	Name         string `json:"name,omitempty"`
	Version      string `json:"version,omitempty"`
	Confirmation string `json:"confirmation,omitempty"`
}
type Snapshot struct {
	Installed []Package `json:"installed"`
	Jobs      []Job     `json:"jobs"`
}

func (a Action) Validate() error {
	switch a.Action {
	case "refresh":
		if a.Name != "" || a.Version != "" {
			return storage.Failed("invalid_request")
		}
		return nil
	case "install", "remove", "update", "reinstall", "change":
	default:
		return storage.Failed("invalid_request")
	}
	if !ValidName(a.Name) {
		return storage.Failed("invalid_request")
	}
	if a.Action == "change" {
		if !versionName.MatchString(a.Version) || a.Confirmation != a.Name {
			return storage.Failed("confirmation_required")
		}
	} else if a.Action == "install" {
		if a.Version != "" && !versionName.MatchString(a.Version) {
			return storage.Failed("invalid_request")
		}
	} else if a.Version != "" {
		return storage.Failed("invalid_request")
	}
	if a.Action == "remove" && a.Confirmation != a.Name {
		return storage.Failed("confirmation_required")
	}
	return nil
}
func Reply(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		code := storage.ErrorCode(err)
		status := http.StatusServiceUnavailable
		switch code {
		case "invalid_request", "confirmation_required", "package_invalid_deb":
			status = http.StatusBadRequest
		case "package_protected":
			status = http.StatusForbidden
		case "package_not_found":
			status = http.StatusNotFound
		case "package_busy", "package_exists", "package_version_unavailable", "package_up_to_date":
			status = http.StatusConflict
		}
		w.WriteHeader(status)
		value = storage.OperationError{Code: code}
	}
	_ = json.NewEncoder(w).Encode(value)
}
