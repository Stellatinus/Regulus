package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
)

// The fence of an old hub after a switch (decision 0109, #1093). A verified
// announcement of a higher term makes this hub refuse the changes of its API
// and send the dashboard's pages to the new hub. Nothing delivers such an
// announcement to a running hub yet: AcceptSwitchAnnouncement is the entry
// point for the fencing of #1089 and the switch of #1094. The fence covers
// the HTTP port only, not the agents' connections nor the hub's own jobs.
const (
	fenceFileName    = "fenced-announcement.json"
	maxFenceFile     = 64 << 10
	maxFenceAddrs    = 8
	maxFenceAddrSize = 256
)

// fenceTarget is what the announcement that fenced this hub said.
type fenceTarget struct {
	// Dashboard is the announced https address of the new hub's dashboard,
	// or "" when the announcement names none.
	Dashboard string
	// Addresses are the announced addresses, as signed.
	Addresses []string
}

// storedAnnouncement is fenceFileName. AcceptedAt is the time the chain was
// checked against, so that a certificate expiring later does not lift the
// fence.
type storedAnnouncement struct {
	AcceptedAt time.Time                  `json:"accepted_at"`
	Signed     *pki.SignedHubAnnouncement `json:"signed"`
}

var errFenceRefused = errors.New("the announcement does not fence this hub")

// verifyFence checks signed against this cluster's CA, and that it names a
// term above this hub's and another hub.
func (h *Hub) verifyFence(signed *pki.SignedHubAnnouncement, at time.Time) (pki.HubAnnouncement, fenceTarget, error) {
	store := noderole.NewStore(h.cfg.DataDir)
	ann, err := pki.VerifyHubAnnouncement(signed, h.fleet.CA().Fingerprint(), store.IsDelegationRevoked, at)
	if err != nil {
		return ann, fenceTarget{}, err
	}
	self := h.hubID()
	if st, ok, err := store.Load(); err != nil {
		return ann, fenceTarget{}, err
	} else if ok && st.SelfHubID != "" {
		self = st.SelfHubID
	}
	if term := h.currentTerm(); ann.Term <= term || ann.HubID == self {
		return ann, fenceTarget{}, fmt.Errorf("%w: term %d of hub %q, this hub is %q at term %d", errFenceRefused, ann.Term, ann.HubID, self, term)
	}
	var target fenceTarget
	for _, a := range ann.Addresses {
		if len(target.Addresses) == maxFenceAddrs {
			break
		}
		if len(a) > maxFenceAddrSize {
			continue
		}
		target.Addresses = append(target.Addresses, a)
		if target.Dashboard == "" && isDashboardAddress(a) {
			target.Dashboard = a
		}
	}
	return ann, target, nil
}

// isDashboardAddress reports whether a is an https origin: an announcement
// also carries the host:port the agents dial, which no browser can use.
func isDashboardAddress(a string) bool {
	u, err := url.Parse(a)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		(u.Path == "" || u.Path == "/") && !strings.ContainsAny(a, "?#\\")
}

// AcceptSwitchAnnouncement fences this hub with a verified announcement that
// another hub is the active one at a higher term. The fence is kept on disk
// first: a restart does not lift it.
func (h *Hub) AcceptSwitchAnnouncement(ctx context.Context, signed *pki.SignedHubAnnouncement) error {
	h.fenceMu.Lock()
	defer h.fenceMu.Unlock()
	now := time.Now().UTC()
	ann, target, err := h.verifyFence(signed, now)
	if err != nil {
		return err
	}
	if cur := h.fence.Load(); cur != nil && ann.Term <= h.fenceTerm {
		return fmt.Errorf("%w: already fenced at term %d", errFenceRefused, h.fenceTerm)
	}
	data, err := json.Marshal(storedAnnouncement{AcceptedAt: now, Signed: signed})
	if err != nil {
		return err
	}
	if len(data) > maxFenceFile {
		return fmt.Errorf("%w: it is larger than %d bytes", errFenceRefused, maxFenceFile)
	}
	if err := writeFileAtomic(filepath.Join(h.cfg.DataDir, fenceFileName), data); err != nil {
		return fmt.Errorf("keep the fence: %w", err)
	}
	h.fenceTerm = ann.Term
	h.fence.Store(&target)
	h.auditFailover(ctx, "", "failover_fenced", ann.HubID, "term="+strconv.FormatUint(ann.Term, 10))
	return nil
}

// loadFence restores the fence of an earlier run, verifying it again. A file
// that does not verify is reported and ignored: nothing in it can be trusted.
func (h *Hub) loadFence() {
	if h.cfg.DataDir == "" {
		return
	}
	stored, err := readStoredAnnouncement(filepath.Join(h.cfg.DataDir, fenceFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var ann pki.HubAnnouncement
	var target fenceTarget
	if err == nil {
		ann, target, err = h.verifyFence(stored.Signed, stored.AcceptedAt)
	}
	if err != nil {
		if h.log != nil {
			h.log.Warn("ignoring "+fenceFileName, "err", err)
		}
		return
	}
	h.fenceMu.Lock()
	defer h.fenceMu.Unlock()
	h.fenceTerm = ann.Term
	h.fence.Store(&target)
}

func readStoredAnnouncement(path string) (storedAnnouncement, error) {
	var s storedAnnouncement
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer func() { _ = f.Close() }()
	err = json.NewDecoder(io.LimitReader(f, maxFenceFile)).Decode(&s)
	return s, err
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp.*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already after the rename
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// fencedBy returns what fenced this hub, or nil.
func (h *Hub) fencedBy() *fenceTarget { return h.fence.Load() }

// fenceGuard answers for a fenced hub. A change to the API is refused with 503
// and the new hub's address, never redirected. A page is redirected to the
// announced dashboard address and to nothing else: no part of the request
// reaches the Location header (SEC-3).
func fenceGuard(fenced func() *fenceTarget, next http.Handler) http.Handler {
	if fenced == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := fenced()
		switch {
		case t == nil:
		case demotedChanges(r):
			body := map[string]any{
				"error":     "another hub has taken over: this hub is fenced and refuses changes",
				"code":      codeFenced,
				"addresses": t.Addresses,
			}
			if t.Dashboard != "" {
				body["address"] = t.Dashboard
			}
			writeJSONBody(w, http.StatusServiceUnavailable, body)
			return
		case t.Dashboard != "" && isPage(r):
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Location", t.Dashboard)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isPage reports whether r asks for something of the dashboard, not of the
// API or of a monitor.
func isPage(r *http.Request) bool {
	p := r.URL.Path
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		p != "/api" && !strings.HasPrefix(p, "/api/") && p != "/healthz" && p != "/metrics"
}
