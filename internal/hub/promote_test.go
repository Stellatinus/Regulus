package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/noderole"
)

func TestPromoteManagerFlowAndSecurity(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	var applied []string
	var audited []string
	roles := map[string]noderole.Role{
		"node-1": noderole.RoleAgent,
		"node-2": noderole.RoleAgent,
	}
	names := map[string]string{
		"node-1": "alpha",
		"node-2": "beta",
	}

	mgr := NewPromoteManager(PromoteHooks{
		Now: func() time.Time { return now },
		LookupNode: func(id string) (string, noderole.Role, bool, bool) {
			r, ok := roles[id]
			return names[id], r, true, ok
		},
		CountHubs: func() int {
			c := 0
			for _, r := range roles {
				if r == noderole.RoleHub {
					c++
				}
			}
			return c
		},
		ApplyRole: func(_ context.Context, id string, target noderole.Role, transfer bool, oldRole string) error {
			roles[id] = target
			applied = append(applied, id+"->"+string(target))
			return nil
		},
		Audit: func(_ context.Context, actor, event, target, detail string) {
			audited = append(audited, actor+":"+event+":"+target+":"+detail)
		},
	})

	raw, hashHex, err := NewPromotionToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 22 { // 192 bits base64url is 32 chars
		t.Fatalf("token too short: %d", len(raw))
	}

	// Request capped at 6h.
	p, err := mgr.Request(context.Background(), "node-1", "alpha", hashHex, now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if p.ExpiresAt.Sub(now) != MaxPromotionTTL {
		t.Fatalf("expiry = %v, want %v", p.ExpiresAt.Sub(now), MaxPromotionTTL)
	}

	// Second concurrent request from another node is refused (ENG-6).
	_, hash2, _ := NewPromotionToken()
	if _, err := mgr.Request(context.Background(), "node-2", "beta", hash2, now.Add(time.Hour)); !errors.Is(err, ErrPromotionBusy) {
		t.Fatalf("concurrent Request err = %v, want ErrPromotionBusy", err)
	}

	// Status never leaks token hash.
	stBytes, _ := json.Marshal(mgr.Status())
	if strings.Contains(string(stBytes), hashHex) || strings.Contains(string(stBytes), raw) {
		t.Fatal("status leaked token or hash")
	}

	// Wrong confirmation name is refused.
	if _, err := mgr.Approve(context.Background(), "admin", "127.0.0.1", PromoteApproveRequest{
		AgentID:     "node-1",
		Token:       raw,
		Target:      PromoteTargetRedundant,
		ConfirmName: "wrong",
	}); !errors.Is(err, ErrPromotionBadInput) {
		t.Fatalf("wrong confirm err = %v, want ErrPromotionBadInput", err)
	}

	// Wrong token is refused and audited without exposing the token.
	if _, err := mgr.Approve(context.Background(), "admin", "127.0.0.1", PromoteApproveRequest{
		AgentID:     "node-1",
		Token:       "bad-token",
		Target:      PromoteTargetRedundant,
		ConfirmName: "alpha",
	}); !errors.Is(err, ErrPromotionTokenInvalid) {
		t.Fatalf("wrong token err = %v, want ErrPromotionTokenInvalid", err)
	}

	// Valid approval promotes to hub-redundant (T3).
	res, err := mgr.Approve(context.Background(), "admin", "127.0.0.1", PromoteApproveRequest{
		AgentID:     "node-1",
		Token:       raw,
		Target:      PromoteTargetRedundant,
		ConfirmName: "alpha",
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if res.Target != noderole.RoleHubRedundant || res.Transition != string(noderole.T3) {
		t.Fatalf("res = %+v", res)
	}

	// Single-use: reusing the token fails.
	roles["node-1"] = noderole.RoleAgent
	if _, err := mgr.Approve(context.Background(), "admin", "127.0.0.1", PromoteApproveRequest{
		AgentID:     "node-1",
		Token:       raw,
		Target:      PromoteTargetRedundant,
		ConfirmName: "alpha",
	}); !errors.Is(err, ErrPromotionTokenInvalid) {
		t.Fatalf("reuse err = %v, want ErrPromotionTokenInvalid", err)
	}

	// Autonomous opt-in reported via Heartbeat allows promotion without token.
	mgr.NoteAutonomous("node-2", true)
	if !mgr.IsAutonomous("node-2") {
		t.Fatal("expected node-2 to be autonomous")
	}
	res2, err := mgr.Approve(context.Background(), "admin", "127.0.0.1", PromoteApproveRequest{
		AgentID:     "node-2",
		Target:      PromoteTargetActive,
		ConfirmName: "beta",
	})
	if err != nil {
		t.Fatalf("autonomous Approve: %v", err)
	}
	if res2.Target != noderole.RoleHub || res2.Transition != string(noderole.T4) || !res2.TransferData {
		t.Fatalf("res2 = %+v", res2)
	}

	// Demote last active hub is refused; demoting after adding another hub succeeds.
	if _, err := mgr.Demote(context.Background(), "admin", DemoteRequest{AgentID: "node-2", ConfirmName: "beta"}); !errors.Is(err, ErrDemoteRefused) {
		t.Fatalf("demote last hub err = %v, want ErrDemoteRefused", err)
	}
	roles["node-1"] = noderole.RoleHub
	if _, err := mgr.Demote(context.Background(), "admin", DemoteRequest{AgentID: "node-2", ConfirmName: "beta"}); err != nil {
		t.Fatalf("demote with second hub: %v", err)
	}

	// Audit never contains raw token.
	for _, a := range audited {
		if strings.Contains(a, raw) {
			t.Fatalf("audit leaked raw token: %s", a)
		}
	}
	if len(applied) == 0 {
		t.Fatal("expected ApplyRole to be called")
	}
}

func TestPromoteExpiryAndRateLimit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	mgr := NewPromoteManager(PromoteHooks{
		Now:       func() time.Time { return now },
		ApplyRole: func(context.Context, string, noderole.Role, bool, string) error { return nil },
	})
	raw, hashHex, _ := NewPromotionToken()
	if _, err := mgr.Request(context.Background(), "node-1", "alpha", hashHex, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Rate limit after 10 failures.
	for i := 0; i < 10; i++ {
		_, err := mgr.Approve(context.Background(), "admin", "10.0.0.1", PromoteApproveRequest{
			AgentID: "node-1", Token: "wrong", Target: PromoteTargetRedundant, ConfirmName: "node-1",
		})
		if !errors.Is(err, ErrPromotionTokenInvalid) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	if _, err := mgr.Approve(context.Background(), "admin", "10.0.0.1", PromoteApproveRequest{
		AgentID: "node-1", Token: raw, Target: PromoteTargetRedundant, ConfirmName: "node-1",
	}); !errors.Is(err, ErrPromotionRateLimited) {
		t.Fatalf("11th attempt err = %v, want ErrPromotionRateLimited", err)
	}

	// Advance past expiry: pending request disappears.
	now = now.Add(2 * time.Hour)
	if mgr.Status().Pending != nil {
		t.Fatal("expected expired request to be cleared")
	}
}

func TestPromoteHTTPRequiresPermAndStepUp(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)

	// An API token cannot pass step-up (SEC-4, SEC-5) and must be refused on /api/redundancy/promote/approve.
	tokRec := admin.do("POST", "/api/tokens", map[string]any{
		"name":        "no-stepup",
		"permissions": []string{auth.PermHubPromote},
	})
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", tokRec.Code, tokRec.Body)
	}
	var tokBody struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokBody); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(PromoteApproveRequest{
		AgentID: "local", Target: PromoteTargetRedundant, ConfirmName: "local",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/redundancy/promote/approve", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokBody.Token)
	rec := httptest.NewRecorder()
	admin.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("without step-up status = %d (%s), want 403", rec.Code, rec.Body.String())
	}

	// With role transition wired, GET /api/redundancy/promote returns 200 OK.
	grec := admin.do(http.MethodGet, "/api/redundancy/promote", nil)
	if grec.Code != http.StatusOK {
		t.Fatalf("GET /api/redundancy/promote status = %d (%s)", grec.Code, grec.Body.String())
	}
}

// Without a role transition wired, nothing is stored, consumed or audited.
func TestPromoteUnavailableFailsClosed(t *testing.T) {
	t.Parallel()
	var audited int
	mgr := NewPromoteManager(PromoteHooks{
		Audit: func(context.Context, string, string, string, string) { audited++ },
	})
	ctx := context.Background()
	raw, hashHex, err := NewPromotionToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Request(ctx, "node-1", "alpha", hashHex, time.Time{}); !errors.Is(err, ErrPromotionUnavailable) {
		t.Fatalf("Request err = %v", err)
	}
	mgr.NoteAutonomous("node-1", true)
	if _, err := mgr.Approve(ctx, "admin", "127.0.0.1", PromoteApproveRequest{
		AgentID: "node-1", Token: raw, Target: PromoteTargetRedundant, ConfirmName: "node-1",
	}); !errors.Is(err, ErrPromotionUnavailable) {
		t.Fatalf("Approve err = %v", err)
	}
	if _, err := mgr.Demote(ctx, "admin", DemoteRequest{AgentID: "node-1", ConfirmName: "node-1"}); !errors.Is(err, ErrPromotionUnavailable) {
		t.Fatalf("Demote err = %v", err)
	}
	if err := mgr.Cancel(ctx, "admin", ""); !errors.Is(err, ErrPromotionUnavailable) {
		t.Fatalf("Cancel err = %v", err)
	}
	if mgr.Status().Pending != nil || audited != 0 {
		t.Fatalf("pending = %v, audited = %d", mgr.Status().Pending, audited)
	}
}
