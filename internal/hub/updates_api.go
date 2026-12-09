package hub

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/update"
)

// UpdateControl is what the HTTP API needs to report and steer the updates of
// the hub. *update.Manager implements it.
type UpdateControl interface {
	Status(ctx context.Context) (update.Status, error)
	SetSettings(ctx context.Context, by string, s update.Settings) (update.Status, error)
	Check(ctx context.Context) (update.Status, error)
	Download(ctx context.Context, by string) (update.Status, error)
	Apply(ctx context.Context, by string, opts update.ApplyOptions) (update.Status, error)
	RequestHostRepair(ctx context.Context, by string, ids []string) (update.Status, error)
}

type updateHandlers struct {
	updates UpdateControl
}

func (u updateHandlers) status(w http.ResponseWriter, r *http.Request) {
	if u.updates == nil {
		http.NotFound(w, r)
		return
	}
	st, err := u.updates.Status(r.Context())
	u.reply(w, http.StatusOK, st, err)
}

func (u updateHandlers) settings(w http.ResponseWriter, r *http.Request) {
	if u.updates == nil {
		http.NotFound(w, r)
		return
	}
	var req update.Settings
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := u.updates.SetSettings(r.Context(), by.Username, req)
	u.reply(w, http.StatusOK, st, err)
}

func (u updateHandlers) check(w http.ResponseWriter, r *http.Request) {
	if u.updates == nil {
		http.NotFound(w, r)
		return
	}
	var req struct{}
	if !decodeBody(w, r, &req) {
		return
	}
	st, err := u.updates.Check(r.Context())
	u.reply(w, http.StatusOK, st, err)
}

func (u updateHandlers) download(w http.ResponseWriter, r *http.Request) {
	if u.updates == nil {
		http.NotFound(w, r)
		return
	}
	var req struct{}
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := u.updates.Download(r.Context(), by.Username)
	u.reply(w, http.StatusAccepted, st, err)
}

func (u updateHandlers) apply(w http.ResponseWriter, r *http.Request) {
	if u.updates == nil {
		http.NotFound(w, r)
		return
	}
	// confirm_lower_level is the administrator's yes to an update that moves
	// to a less stable level (#487). A client that does not know it sends {}
	// and gets the refusal (409, update_lower_level) for such an update, and
	// is not affected for any other.
	var req struct {
		ConfirmLowerLevel bool `json:"confirm_lower_level"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := u.updates.Apply(r.Context(), by.Username, update.ApplyOptions{ConfirmLowerLevel: req.ConfirmLowerLevel})
	u.reply(w, http.StatusAccepted, st, err)
}

// hostRepair asks the helper to repair the units, directories and settings the
// administrator chose. The ids are those of `host.items` in the status; the
// helper checks them again and refuses any other.
func (u updateHandlers) hostRepair(w http.ResponseWriter, r *http.Request) {
	if u.updates == nil {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Items []string `json:"items"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := u.updates.RequestHostRepair(r.Context(), by.Username, req.Items)
	u.reply(w, http.StatusAccepted, st, err)
}

// reply writes the status, or the error as the status code that fits it.
func (u updateHandlers) reply(w http.ResponseWriter, ok int, st update.Status, err error) {
	switch {
	case err == nil:
		writeJSONBody(w, ok, st)
	case errors.Is(err, update.ErrTooSoon):
		w.Header().Set("Retry-After", strconv.Itoa(30))
		writeJSONErr(w, http.StatusTooManyRequests, err)
	case errors.Is(err, update.ErrChecksOff), errors.Is(err, update.ErrBusy),
		errors.Is(err, update.ErrNothingToFetch), errors.Is(err, update.ErrNotReleaseBuild),
		errors.Is(err, update.ErrApplyDisabled), errors.Is(err, update.ErrNothingToApply),
		errors.Is(err, update.ErrNotVerified), errors.Is(err, update.ErrApplying), errors.Is(err, update.ErrLowerLevelUnconfirmed), errors.Is(err, update.ErrPolicyRefused), errors.Is(err, update.ErrApplyBlocked), errors.Is(err, update.ErrRepairBusy):
		writeJSONErr(w, http.StatusConflict, err)
	case errors.Is(err, update.ErrInvalidSettings), errors.Is(err, update.ErrNoRepairItems):
		writeJSONErr(w, http.StatusBadRequest, err)
	case update.IsUpstream(err):
		writeJSONErr(w, http.StatusBadGateway, err)
	default:
		writeInternal(w)
	}
}

type rolloutHandlers struct {
	rollout RolloutControl
}

func (r rolloutHandlers) reply(w http.ResponseWriter, ok int, st RolloutStatus, err error) {
	switch {
	case err == nil:
		writeJSONBody(w, ok, st)
	case errors.Is(err, ErrRolloutRunning), errors.Is(err, ErrNothingToRoll), errors.Is(err, ErrNotRelease), errors.Is(err, ErrHubUpdating), errors.Is(err, update.ErrChecksOff), errors.Is(err, ErrRolloutLowerLevel):
		writeJSONErr(w, http.StatusConflict, err)
	case update.IsUpstream(err):
		writeJSONErr(w, http.StatusBadGateway, err)
	case errors.Is(err, errBadRollout):
		writeJSONErr(w, http.StatusBadRequest, err)
	default:
		writeInternal(w)
	}
}

func (r rolloutHandlers) status(w http.ResponseWriter, req *http.Request) {
	if r.rollout == nil {
		http.NotFound(w, req)
		return
	}
	st, err := r.rollout.RolloutStatus(req.Context())
	r.reply(w, http.StatusOK, st, err)
}

func (r rolloutHandlers) start(w http.ResponseWriter, req *http.Request) {
	if r.rollout == nil {
		http.NotFound(w, req)
		return
	}
	var opts RolloutOptions
	if !decodeBody(w, req, &opts) {
		return
	}
	by, _ := auth.UserFrom(req.Context())
	st, err := r.rollout.StartRollout(req.Context(), by.Username, opts)
	r.reply(w, http.StatusAccepted, st, err)
}

func (r rolloutHandlers) stop(w http.ResponseWriter, req *http.Request) {
	if r.rollout == nil {
		http.NotFound(w, req)
		return
	}
	var body struct{}
	if !decodeBody(w, req, &body) {
		return
	}
	by, _ := auth.UserFrom(req.Context())
	st, err := r.rollout.StopRollout(req.Context(), by.Username)
	r.reply(w, http.StatusOK, st, err)
}

// noteTrust is called when the Sigstore trusted root of the release
// verifier changes source (#214): it logs the fallback to the root compiled
// into the binary once, and again when a current root is back, and tells the
// Updates page.
func (h *Hub) noteTrust(st update.TrustState) {
	if st.Embedded {
		h.log.Warn("the Sigstore trusted root could not be fetched: releases are verified with the root compiled into this binary, which does not know about keys revoked since", "reason", st.Reason)
	} else {
		h.log.Info("the Sigstore trusted root was fetched: releases are verified with a current root")
	}
	if h.updates != nil {
		h.updates.SetTrustFallback(st.Reason)
	}
}

type aptHandlers struct {
	apt AptControl
}

func (a aptHandlers) reply(w http.ResponseWriter, ok int, st AptStatus, err error) {
	switch {
	case err == nil:
		writeJSONBody(w, ok, st)
	case errors.Is(err, ErrAptRunning), errors.Is(err, ErrAptNothing), errors.Is(err, ErrAptRefreshRequired), errors.Is(err, ErrAptServer):
		writeJSONErr(w, http.StatusConflict, err)
	case errors.Is(err, ErrAptNoServers), errors.Is(err, ErrAptConfirm), errors.Is(err, errAptScope), errors.Is(err, ErrAptNoPackages), errors.Is(err, ErrAptPackage):
		writeJSONErr(w, http.StatusBadRequest, err)
	default:
		writeInternal(w)
	}
}

func (a aptHandlers) status(w http.ResponseWriter, r *http.Request) {
	if a.apt == nil {
		http.NotFound(w, r)
		return
	}
	st, err := a.apt.AptStatus(r.Context())
	a.reply(w, http.StatusOK, st, err)
}

func (a aptHandlers) refresh(w http.ResponseWriter, r *http.Request) {
	if a.apt == nil {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Agents []string `json:"agents"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := a.apt.StartAptRefresh(r.Context(), by.Username, req.Agents)
	a.reply(w, http.StatusAccepted, st, err)
}

func (a aptHandlers) apply(w http.ResponseWriter, r *http.Request) {
	if a.apt == nil {
		http.NotFound(w, r)
		return
	}
	var req AptApplyOptions
	if !decodeBody(w, r, &req) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := a.apt.StartAptApply(r.Context(), by.Username, req)
	a.reply(w, http.StatusAccepted, st, err)
}

func (a aptHandlers) stop(w http.ResponseWriter, r *http.Request) {
	if a.apt == nil {
		http.NotFound(w, r)
		return
	}
	var body struct{}
	if !decodeBody(w, r, &body) {
		return
	}
	by, _ := auth.UserFrom(r.Context())
	st, err := a.apt.StopApt(r.Context(), by.Username)
	a.reply(w, http.StatusOK, st, err)
}
