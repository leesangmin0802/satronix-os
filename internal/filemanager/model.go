// Package filemanager provides access to published SatronixOS shares.
package filemanager

import (
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

const PageSize = 100
const MaxPreviewBytes = 8 << 20

// Paths are always relative to a share. An empty path denotes its root.
func ValidPath(path string) bool {
	if path == "" {
		return true
	}
	if len(path) > 4096 || !utf8.ValidString(path) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if !ValidName(part) {
			return false
		}
	}
	return true
}

func ValidName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 || !utf8.ValidString(name) || strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

type Share struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Volume   string `json:"volume"`
	Recycle  bool   `json:"recycle"`
	Writable bool   `json:"writable"`
}
type Snapshot struct {
	Enabled bool    `json:"enabled"`
	Shares  []Share `json:"shares"`
}
type Entry struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}
type Listing struct {
	Entries []Entry `json:"entries"`
	Offset  int     `json:"offset"`
	More    bool    `json:"more"`
}
type Action struct {
	ShareID            string `json:"shareId"`
	Action             string `json:"action"`
	Path               string `json:"path"`
	Destination        string `json:"destination,omitempty"`
	DestinationShareID string `json:"destinationShareId,omitempty"`
	Confirmation       string `json:"confirmation,omitempty"`
}

func (a Action) Validate() error {
	if !storage.ValidJobID(a.ShareID) || !ValidPath(a.Path) || a.Path == "" || a.Path == ".recycle" || !ValidPath(a.Destination) {
		return storage.Failed("file_invalid_path")
	}
	if a.DestinationShareID != "" && (a.Action != "move" || !storage.ValidJobID(a.DestinationShareID)) {
		return storage.Failed("file_invalid_path")
	}
	switch a.Action {
	case "mkdir":
		if a.Destination != "" {
			return storage.Failed("invalid_request")
		}
	case "move":
		if a.Destination == "" || a.Destination == ".recycle" || ((a.DestinationShareID == "" || a.DestinationShareID == a.ShareID) && (a.Destination == a.Path || strings.HasPrefix(a.Destination, a.Path+"/"))) {
			return storage.Failed("file_invalid_path")
		}
	case "delete":
		if a.Destination != "" || a.Confirmation != a.Path {
			return storage.Failed("confirmation_required")
		}
	default:
		return storage.Failed("invalid_request")
	}
	return nil
}
func StatusFor(err error) int {
	switch storage.ErrorCode(err) {
	case "invalid_request", "file_invalid_path", "confirmation_required", "sftp_invalid_port":
		return http.StatusBadRequest
	case "file_disabled", "file_unsafe", "file_share_unavailable", "file_read_only":
		return http.StatusForbidden
	case "file_not_found":
		return http.StatusNotFound
	case "file_exists", "file_not_empty", "file_changed", "file_cross_volume", "sftp_port_unavailable":
		return http.StatusConflict
	case "file_preview_unsupported":
		return http.StatusUnsupportedMediaType
	case "file_preview_too_large", "file_quota_exceeded":
		return http.StatusRequestEntityTooLarge
	case "file_storage_full":
		return http.StatusInsufficientStorage
	case "file_busy":
		return http.StatusTooManyRequests
	default:
		return http.StatusServiceUnavailable
	}
}

// QuotaExceeded evaluates decimal MB storage quotas consistent with display units.
func QuotaExceeded(usedBytes, addBytes int64, quotaMB int) bool {
	if quotaMB <= 0 {
		return false
	}
	limit := int64(quotaMB) * 1_000_000
	return usedBytes+addBytes > limit
}
