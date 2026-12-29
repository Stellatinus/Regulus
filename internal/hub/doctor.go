package hub

import (
	"context"
	"net/http"

	"github.com/CodexCircle/Regulus/internal/doctor"
)

const codeDoctorUnavailable = "doctor_unavailable"

// DoctorRunner runs read-only self-diagnosis checks on the hub machine.
type DoctorRunner interface {
	RunDoctor(ctx context.Context) doctor.Report
}

// RunDoctor implements DoctorRunner for Hub.
func (h *Hub) RunDoctor(ctx context.Context) doctor.Report {
	cfg := h.cfg
	o := h.hostOptions()
	opts := doctor.Options{
		Config:      &cfg,
		HostOptions: &o,
	}
	if feats, err := h.Features(ctx); err == nil {
		enabled := feats.Apps.Enabled
		opts.AppsEnabled = &enabled
	}
	return doctor.Run(ctx, opts)
}

type doctorHandlers struct {
	runner DoctorRunner
}

func (d doctorHandlers) get(w http.ResponseWriter, r *http.Request) {
	if d.runner == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "diagnostics are not available", codeDoctorUnavailable)
		return
	}
	rep := d.runner.RunDoctor(r.Context())
	writeJSONBody(w, http.StatusOK, rep)
}
