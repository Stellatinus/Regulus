package hub

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP test helper
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
)

func testTOTPCodeAt(t *testing.T, secretB32 string, at time.Time) string {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secretB32)
	if err != nil {
		t.Fatal(err)
	}
	step := uint64(at.Unix() / 30)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], step)
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", bin%1_000_000)
}

func TestOOBThreatTableAndFlow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := startRemoteHub(t)

	now := time.Now().UTC()
	var term uint64 = 3
	var executed []string
	var audited []string

	oob := NewOOBManager(OOBHooks{
		Now:   func() time.Time { return now },
		Auth:  h.auth,
		HubID: func() string { return "hub-a" },
		Term:  func() uint64 { return term },
		Execute: func(_ context.Context, actor, cmd, hubID string, tm uint64) (string, error) {
			executed = append(executed, fmt.Sprintf("%s:%s:%s:%d", actor, cmd, hubID, tm))
			return "ok", nil
		},
		Audit: func(_ context.Context, actor, event, target, detail string) {
			audited = append(audited, actor+":"+event+":"+target+":"+detail)
		},
	})

	// Create an admin with TOTP enabled.
	api := newAPI(t, h, auth.RoleAdmin)
	users, err := h.auth.Users(ctx)
	if err != nil || len(users) == 0 {
		t.Fatalf("Users: %v", err)
	}
	var adminUser auth.User
	for _, u := range users {
		if u.Role == auth.RoleAdmin {
			adminUser = u
			break
		}
	}
	setupRec := api.do("POST", "/api/account/two-factor/setup", map[string]string{"password": "correct horse battery"})
	if setupRec.Code != 200 {
		t.Fatalf("2fa setup: %d %s", setupRec.Code, setupRec.Body)
	}
	var setupBody struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(setupRec.Body.Bytes(), &setupBody); err != nil {
		t.Fatal(err)
	}
	secretB32 := strings.ReplaceAll(setupBody.Secret, " ", "")
	if secretB32 == "" {
		t.Fatalf("could not extract secret from %s", setupRec.Body.String())
	}
	// The hub checks this one against the real clock: take it when it is used,
	// the step before the current one, and away from the end of a step.
	if left := 30 - time.Now().Unix()%30; left <= 2 {
		time.Sleep(time.Duration(left) * time.Second)
	}
	code0 := testTOTPCodeAt(t, secretB32, time.Now().Add(-30*time.Second))
	confirmRec := api.do("POST", "/api/account/two-factor/enable", map[string]string{"code": code0})
	if confirmRec.Code != 200 {
		t.Fatalf("2fa enable: %d %s", confirmRec.Code, confirmRec.Body)
	}

	// The commands below need a later step than the one just used.
	now = time.Now().UTC()

	// Unlinked sender flood is silently ignored and counted, never audited.
	res := oob.HandleMessage(ctx, "999999", "status hub-a 3 123456")
	if !res.Ignored || oob.UnlinkedDropped() != 1 {
		t.Fatalf("expected unlinked drop, got %+v", res)
	}

	// Link account.
	linkCode, _, err := oob.StartLink(adminUser)
	if err != nil {
		t.Fatal(err)
	}
	linkRes := oob.HandleMessage(ctx, "424242", "/link "+linkCode)
	if !linkRes.Linked {
		t.Fatalf("expected linked, got %+v", linkRes)
	}

	// Wrong term is refused.
	c1 := testTOTPCodeAt(t, secretB32, now)
	wrongTerm := oob.HandleMessage(ctx, "424242", "status hub-a 2 "+c1)
	if wrongTerm.Accepted || wrongTerm.RefusalReason == "" {
		t.Fatalf("expected wrong term refusal, got %+v", wrongTerm)
	}

	// Valid status command succeeds (consumes cur step).
	okRes := oob.HandleMessage(ctx, "424242", "status hub-a 3 "+c1)
	if !okRes.Accepted {
		t.Fatalf("expected status accepted, got %+v", okRes)
	}

	// Replayed TOTP code is refused.
	repRes := oob.HandleMessage(ctx, "424242", "status hub-a 3 "+c1)
	if repRes.Accepted {
		t.Fatal("expected replayed TOTP to be refused")
	}

	// Override requires second confirmation with a new TOTP step (cur+1).
	c2 := testTOTPCodeAt(t, secretB32, now.Add(30*time.Second))
	ov1 := oob.HandleMessage(ctx, "424242", "override hub-a 3 "+c2)
	if !ov1.NeedsConfirm || ov1.Accepted {
		t.Fatalf("expected NeedsConfirm, got %+v", ov1)
	}
	// Repeating with the same step is refused (needs a newer step).
	ovSame := oob.HandleMessage(ctx, "424242", "override hub-a 3 "+c2)
	if ovSame.Accepted {
		t.Fatal("expected same-step confirmation to be refused")
	}
	c3 := c2

	// Unlink (lost phone) revokes sessions and blocks further commands.
	if err := oob.Unlink(ctx, adminUser, true); err != nil {
		t.Fatal(err)
	}
	afterUnlink := oob.HandleMessage(ctx, "424242", "status hub-a 3 "+c3)
	if !afterUnlink.Ignored {
		t.Fatalf("expected ignored after unlink, got %+v", afterUnlink)
	}

	// Audit never contains TOTP codes.
	for _, a := range audited {
		if strings.Contains(a, c1) || strings.Contains(a, c2) || strings.Contains(a, c3) {
			t.Fatalf("audit leaked TOTP code: %s", a)
		}
	}
	if len(executed) != 1 {
		t.Fatalf("executed = %v, want 1 command", executed)
	}
}

// Without a transport and command execution wired, nothing is linked or kept.
func TestOOBUnavailableFailsClosed(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	api := newAPI(t, h, auth.RoleAdmin)
	// The manager the hub itself builds is wired: GET returns 200, state changes ask for step-up.
	api.handler = NewHandler(Deps{UI: fstest.MapFS{}, Log: quiet(), Auth: h.auth, OOB: h.oob})
	for _, m := range []string{"GET", "POST", "DELETE"} {
		var body any
		if m != "GET" {
			body = map[string]any{}
		}
		rec := api.do(m, "/api/account/oob/link", body)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", m, rec.Code, rec.Body)
		}
	}

	oob := NewOOBManager(OOBHooks{})
	if _, _, err := oob.StartLink(auth.User{ID: 1, Username: "admin"}); !errors.Is(err, ErrOOBUnavailable) {
		t.Fatalf("StartLink err = %v", err)
	}
	res := oob.HandleMessage(context.Background(), "424242", "/link CODE")
	if res.Linked || res.Accepted || res.RefusalReason == "" {
		t.Fatalf("HandleMessage = %+v", res)
	}
}
