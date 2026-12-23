package volumeagent

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/leesangmin0802/satronix-os/internal/storage"
)

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func StatusFor(err error) int {
	switch storage.ErrorCode(err) {
	case "invalid_request", "confirmation_required", "raid_disk_count", "raid_duplicate_disk":
		return http.StatusBadRequest
	case "protected_disk", "system_disks_unknown":
		return http.StatusForbidden
	case "job_not_found", "raid_not_managed":
		return http.StatusNotFound
	case "disk_changed", "disk_read_only", "disk_not_empty", "disk_in_use", "storage_busy", "mount_retry_unavailable", "raid_not_degraded", "raid_disk_too_small", "raid_array_changed", "raid_array_unavailable":
		return http.StatusConflict
	default:
		return http.StatusServiceUnavailable
	}
}

func reply(w http.ResponseWriter, code int, value any, err error) {
	if err != nil {
		write(w, StatusFor(err), storage.OperationError{Code: storage.ErrorCode(err)})
		return
	}
	write(w, code, value)
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	limit := int64(4096)
	if r.URL.Path == "/raid" {
		limit = 16384
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(value) != nil || decoder.Decode(&extra) != io.EOF {
		reply(w, 0, nil, storage.Failed("invalid_request"))
		return false
	}
	return true
}

func Handler(manager *Manager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /volumes", func(w http.ResponseWriter, r *http.Request) {
		var req storage.CreateVolumeRequest
		if !decode(w, r, &req) {
			return
		}
		job, err := manager.Submit(r.Context(), req)
		reply(w, http.StatusAccepted, job, err)
	})
	mux.HandleFunc("POST /disks/wipe", func(w http.ResponseWriter, r *http.Request) {
		var req storage.WipeDiskRequest
		if !decode(w, r, &req) {
			return
		}
		err := manager.WipeDisk(r.Context(), req)
		reply(w, http.StatusOK, struct{}{}, err)
	})
	mux.HandleFunc("GET /volumes/scrub", func(w http.ResponseWriter, r *http.Request) {
		res, err := manager.ScrubVolume(r.Context(), r.URL.Query().Get("mount"), false)
		reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("POST /volumes/scrub", func(w http.ResponseWriter, r *http.Request) {
		var req storage.VolumeScrubRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := manager.ScrubVolume(r.Context(), req.MountPoint, true)
		reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("GET /raid", func(w http.ResponseWriter, r *http.Request) { write(w, http.StatusOK, manager.RaidVolumes()) })
	mux.HandleFunc("POST /raid", func(w http.ResponseWriter, r *http.Request) {
		var req storage.RaidRequest
		if !decode(w, r, &req) {
			return
		}
		job, err := manager.SubmitRaid(r.Context(), req)
		reply(w, http.StatusAccepted, job, err)
	})
	mux.HandleFunc("POST /raid/repair", func(w http.ResponseWriter, r *http.Request) {
		var req storage.RaidRepairRequest
		if !decode(w, r, &req) {
			return
		}
		job, err := manager.SubmitRepair(r.Context(), req)
		reply(w, http.StatusAccepted, job, err)
	})
	mux.HandleFunc("GET /jobs", func(w http.ResponseWriter, r *http.Request) { write(w, http.StatusOK, manager.Jobs()) })
	mux.HandleFunc("GET /jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, err := manager.Job(r.PathValue("id"))
		reply(w, http.StatusOK, job, err)
	})
	mux.HandleFunc("POST /jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		var req struct{}
		if !decode(w, r, &req) {
			return
		}
		job, err := manager.Retry(r.Context(), r.PathValue("id"))
		reply(w, http.StatusAccepted, job, err)
	})
	return mux
}
