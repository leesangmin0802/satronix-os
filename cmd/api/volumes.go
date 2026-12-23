package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/leesangmin0802/satronix-os/internal/auth"
	"github.com/leesangmin0802/satronix-os/internal/storage"
	"github.com/leesangmin0802/satronix-os/internal/volumeagent"
)

type volumeService interface {
	Submit(context.Context, storage.CreateVolumeRequest) (storage.Job, error)
	Jobs(context.Context) ([]storage.Job, error)
	Job(context.Context, string) (storage.Job, error)
	Retry(context.Context, string) (storage.Job, error)
}

type raidService interface {
	RaidVolumes(context.Context) ([]storage.Job, error)
	SubmitRaid(context.Context, storage.RaidRequest) (storage.Job, error)
	SubmitRepair(context.Context, storage.RaidRepairRequest) (storage.Job, error)
}

type diskManageService interface {
	WipeDisk(context.Context, storage.WipeDiskRequest) error
	ScrubVolume(context.Context, string, bool) (storage.VolumeScrubResult, error)
}

func volumeReply(w http.ResponseWriter, status int, value any, err error) {
	if err != nil {
		status = volumeagent.StatusFor(err)
		value = storage.OperationError{Code: storage.ErrorCode(err)}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func registerVolumes(mux *http.ServeMux, readStorage func(context.Context) (storage.Inventory, error), authentication *auth.Service, volumes volumeService) {
	available := func(w http.ResponseWriter) bool {
		if volumes == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/storage/volumes", func(w http.ResponseWriter, r *http.Request) {
		var request storage.CreateVolumeRequest
		if !auth.ReadJSONRequest(w, r, &request) {
			return
		}
		inventory, err := readStorage(r.Context())
		if err == nil {
			_, err = storage.ValidateTarget(inventory, request)
		}
		if err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		if !available(w) {
			return
		}
		job, err := volumes.Submit(r.Context(), request)
		volumeReply(w, http.StatusAccepted, job, err)
	})
	raid, _ := volumes.(raidService)
	mux.HandleFunc("GET /api/storage/raid", func(w http.ResponseWriter, r *http.Request) {
		if raid == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return
		}
		jobs, err := raid.RaidVolumes(r.Context())
		volumeReply(w, http.StatusOK, jobs, err)
	})
	mux.HandleFunc("POST /api/storage/raid", func(w http.ResponseWriter, r *http.Request) {
		var request storage.RaidRequest
		if !auth.ReadJSONRequestLimit(w, r, &request, 16384) {
			return
		}
		if err := request.Validate(); err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		inventory, err := readStorage(r.Context())
		if err == nil {
			for _, disk := range request.Disks {
				if _, err = storage.ValidateTarget(inventory, request.Target(disk)); err != nil {
					break
				}
			}
		}
		if err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		if raid == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return
		}
		job, err := raid.SubmitRaid(r.Context(), request)
		volumeReply(w, http.StatusAccepted, job, err)
	})
	mux.HandleFunc("POST /api/storage/raid/repair", func(w http.ResponseWriter, r *http.Request) {
		var request storage.RaidRepairRequest
		if !auth.ReadJSONRequest(w, r, &request) {
			return
		}
		if err := request.Validate(); err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		inventory, err := readStorage(r.Context())
		if err == nil {
			_, err = storage.ValidateTarget(inventory, request.Target())
		}
		if err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		if raid == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return
		}
		job, err := raid.SubmitRepair(r.Context(), request)
		volumeReply(w, http.StatusAccepted, job, err)
	})
	mux.HandleFunc("GET /api/storage/jobs", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		jobs, err := volumes.Jobs(r.Context())
		volumeReply(w, http.StatusOK, jobs, err)
	})
	mux.HandleFunc("GET /api/storage/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		job, err := volumes.Job(r.Context(), r.PathValue("id"))
		volumeReply(w, http.StatusOK, job, err)
	})
	mux.HandleFunc("POST /api/storage/jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		var request struct{}
		if !auth.ReadJSONRequest(w, r, &request) || !available(w) {
			return
		}
		job, err := volumes.Retry(r.Context(), r.PathValue("id"))
		volumeReply(w, http.StatusAccepted, job, err)
	})
	mux.HandleFunc("GET /api/storage/jobs/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		if !available(w) {
			return
		}
		id := r.PathValue("id")
		if _, err := volumes.Job(r.Context(), id); err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		streamJobEvents(w, r, authentication,
			func(ctx context.Context) (storage.Job, error) { return volumes.Job(ctx, id) },
			func(job storage.Job) time.Time { return job.UpdatedAt },
			func(job storage.Job) bool { return job.Terminal() },
			"job finished",
		)
	})
	diskSvc, _ := volumes.(diskManageService)
	mux.HandleFunc("POST /api/storage/disks/wipe", func(w http.ResponseWriter, r *http.Request) {
		var request storage.WipeDiskRequest
		if !auth.ReadJSONRequest(w, r, &request) {
			return
		}
		inventory, err := readStorage(r.Context())
		if err == nil {
			_, err = storage.ValidateWipeTarget(inventory, request)
		}
		if err != nil {
			volumeReply(w, 0, nil, err)
			return
		}
		if diskSvc == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return
		}
		err = diskSvc.WipeDisk(r.Context(), request)
		volumeReply(w, http.StatusOK, struct{}{}, err)
	})
	mux.HandleFunc("GET /api/storage/volumes/scrub", func(w http.ResponseWriter, r *http.Request) {
		mount := r.URL.Query().Get("mount")
		if !storage.ValidManagedVolumeMount(mount) {
			volumeReply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		if diskSvc == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return
		}
		res, err := diskSvc.ScrubVolume(r.Context(), mount, false)
		volumeReply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("POST /api/storage/volumes/scrub", func(w http.ResponseWriter, r *http.Request) {
		var request storage.VolumeScrubRequest
		if !auth.ReadJSONRequest(w, r, &request) {
			return
		}
		if !storage.ValidManagedVolumeMount(request.MountPoint) {
			volumeReply(w, 0, nil, storage.Failed("invalid_request"))
			return
		}
		if diskSvc == nil {
			volumeReply(w, 0, nil, storage.Failed("agent_unavailable"))
			return
		}
		res, err := diskSvc.ScrubVolume(r.Context(), request.MountPoint, true)
		volumeReply(w, http.StatusOK, res, err)
	})
}
