package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/agent"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/hub"
)

func runPromote(args []string) int {
	return promoteMain(context.Background(), args, os.Stdout, os.Stderr)
}

func promoteMain(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stderr, "Usage: regulus promote <request|status|cancel|approve|demote> [flags]\n")
		return 0
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "request":
		return runPromoteRequest(ctx, rest, stdout, stderr)
	case "status":
		return runPromoteStatus(ctx, rest, stdout, stderr)
	case "cancel":
		return runPromoteCancel(ctx, rest, stdout, stderr)
	case "approve":
		return runPromoteApprove(ctx, rest, stdout, stderr)
	case "demote":
		return runPromoteDemote(ctx, rest, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "regulus promote: unknown subcommand %q\n", sub)
		return 2
	}
}

func runPromoteRequest(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("promote request", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hubAddr := fs.String("hub", "", "hub agent listener address (host:port)")
	dataDir := fs.String("data-dir", "/var/lib/regulus-agent", "agent data directory")
	ttl := fs.Duration("ttl", hub.MaxPromotionTTL, "promotion token lifetime (max 6h)")
	jsonOut := fs.Bool("json", false, "output JSON")
	plainOut := fs.Bool("plain", false, "output plain text")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *ttl <= 0 || *ttl > hub.MaxPromotionTTL {
		*ttl = hub.MaxPromotionTTL
	}
	raw, hashHex, err := hub.NewPromotionToken()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote request: %v\n", err)
		return 1
	}
	exp := time.Now().Add(*ttl)
	if *hubAddr != "" {
		creds, err := agent.LoadCredentials(*dataDir)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus promote request: %v\n", err)
			return 1
		}
		conn, err := creds.Dial(*hubAddr)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus promote request: %v\n", err)
			return 1
		}
		defer func() { _ = conn.Close() }()
		resp, err := agentv1.NewAgentServiceClient(conn).RequestPromotion(ctx, &agentv1.RequestPromotionRequest{
			TokenHash: hashHex,
			ExpiresAt: timestamppb.New(exp),
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus promote request: %v\n", err)
			return 1
		}
		if !resp.GetAccepted() {
			_, _ = fmt.Fprintf(stderr, "regulus promote request: refused: %s\n", resp.GetReason())
			return 1
		}
		if resp.GetExpiresAt().IsValid() {
			exp = resp.GetExpiresAt().AsTime()
		}
	}
	if *jsonOut {
		_ = json.NewEncoder(stdout).Encode(map[string]any{
			"token":      raw,
			"expires_at": exp.UTC().Format(time.RFC3339),
		})
		return 0
	}
	if *plainOut {
		_, _ = fmt.Fprintf(stdout, "%s\t%s\n", raw, exp.UTC().Format(time.RFC3339))
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Promotion token (shown once): %s\nExpires at: %s\n", raw, exp.UTC().Format(time.RFC3339))
	return 0
}

func runPromoteStatus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("promote status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "http://127.0.0.1:8080", "hub URL")
	token := fs.String("api-token", "", "hub API token or session cookie")
	jsonOut := fs.Bool("json", false, "output JSON")
	plainOut := fs.Bool("plain", false, "output plain text")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(*url, "/")+"/api/redundancy/promote", nil)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote status: %v\n", err)
		return 1
	}
	if *token != "" {
		req.Header.Set("Authorization", "Bearer "+*token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote status: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		_, _ = fmt.Fprintf(stderr, "regulus promote status: %s: %s\n", resp.Status, strings.TrimSpace(string(body)))
		return 1
	}
	if *jsonOut {
		_, _ = stdout.Write(body)
		return 0
	}
	var st hub.PromotionStatus
	if err := json.Unmarshal(body, &st); err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote status: %v\n", err)
		return 1
	}
	if st.Pending == nil {
		if *plainOut {
			_, _ = fmt.Fprintln(stdout, "none")
		} else {
			_, _ = fmt.Fprintln(stdout, "No pending promotion request.")
		}
		return 0
	}
	if *plainOut {
		_, _ = fmt.Fprintf(stdout, "%s\t%s\t%s\n", st.Pending.AgentID, st.Pending.AgentName, st.Pending.ExpiresAt.UTC().Format(time.RFC3339))
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Pending promotion: %s (%s), expires %s (autonomous=%t)\n", st.Pending.AgentName, st.Pending.AgentID, st.Pending.ExpiresAt.UTC().Format(time.RFC3339), st.Pending.Autonomous)
	return 0
}

func runPromoteCancel(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("promote cancel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "", "hub URL (when cancelling from hub)")
	apiToken := fs.String("api-token", "", "hub API token")
	agentID := fs.String("node", "", "node id to cancel")
	hubAddr := fs.String("hub", "", "hub agent listener address (when cancelling from candidate)")
	dataDir := fs.String("data-dir", "/var/lib/regulus-agent", "agent data directory")
	jsonOut := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *hubAddr != "" {
		creds, err := agent.LoadCredentials(*dataDir)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus promote cancel: %v\n", err)
			return 1
		}
		conn, err := creds.Dial(*hubAddr)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus promote cancel: %v\n", err)
			return 1
		}
		defer func() { _ = conn.Close() }()
		resp, err := agentv1.NewAgentServiceClient(conn).CancelPromotion(ctx, &agentv1.CancelPromotionRequest{})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus promote cancel: %v\n", err)
			return 1
		}
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]bool{"cancelled": resp.GetCancelled()})
		} else {
			_, _ = fmt.Fprintf(stdout, "Cancelled: %t\n", resp.GetCancelled())
		}
		return 0
	}
	if *url == "" {
		*url = "http://127.0.0.1:8080"
	}
	payload, _ := json.Marshal(map[string]string{"agent_id": *agentID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(*url, "/")+"/api/redundancy/promote/cancel", bytes.NewReader(payload))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote cancel: %v\n", err)
		return 1
	}
	req.Header.Set("Content-Type", "application/json")
	if *apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+*apiToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote cancel: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		_, _ = fmt.Fprintf(stderr, "regulus promote cancel: %s: %s\n", resp.Status, strings.TrimSpace(string(body)))
		return 1
	}
	_, _ = stdout.Write(body)
	return 0
}

func runPromoteApprove(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("promote approve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "http://127.0.0.1:8080", "hub URL")
	apiToken := fs.String("api-token", "", "hub API token (session cookie required for step-up)")
	node := fs.String("node", "", "candidate node id")
	token := fs.String("token", "", "one-time promotion token")
	target := fs.String("target", hub.PromoteTargetRedundant, "target role (hub-redundant or hub)")
	clean := fs.Bool("clean", false, "start clean instead of transferring data when target is hub")
	oldHubRole := fs.String("old-hub-role", hub.OldHubRoleRedundant, "previous hub role when target is hub (hub-redundant or agent)")
	confirm := fs.String("confirm", "", "typed node name confirmation")
	noInput := fs.Bool("no-input", false, "never prompt")
	_ = noInput
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *node == "" || *confirm == "" {
		_, _ = fmt.Fprintln(stderr, "regulus promote approve: --node and --confirm are required")
		return 2
	}
	transfer := !*clean
	payload, _ := json.Marshal(hub.PromoteApproveRequest{
		AgentID:      *node,
		Token:        *token,
		Target:       *target,
		TransferData: &transfer,
		OldHubRole:   *oldHubRole,
		ConfirmName:  *confirm,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(*url, "/")+"/api/redundancy/promote/approve", bytes.NewReader(payload))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote approve: %v\n", err)
		return 1
	}
	req.Header.Set("Content-Type", "application/json")
	if *apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+*apiToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote approve: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		_, _ = fmt.Fprintf(stderr, "regulus promote approve: %s: %s\n", resp.Status, strings.TrimSpace(string(body)))
		return 1
	}
	_, _ = stdout.Write(body)
	return 0
}

func runPromoteDemote(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("promote demote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "http://127.0.0.1:8080", "hub URL")
	apiToken := fs.String("api-token", "", "hub API token")
	node := fs.String("node", "", "node id to demote")
	confirm := fs.String("confirm", "", "typed node name confirmation")
	noInput := fs.Bool("no-input", false, "never prompt")
	_ = noInput
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *node == "" || *confirm == "" {
		_, _ = fmt.Fprintln(stderr, "regulus promote demote: --node and --confirm are required")
		return 2
	}
	payload, _ := json.Marshal(hub.DemoteRequest{
		AgentID:     *node,
		ConfirmName: *confirm,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(*url, "/")+"/api/redundancy/demote", bytes.NewReader(payload))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote demote: %v\n", err)
		return 1
	}
	req.Header.Set("Content-Type", "application/json")
	if *apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+*apiToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus promote demote: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		_, _ = fmt.Fprintf(stderr, "regulus promote demote: %s: %s\n", resp.Status, strings.TrimSpace(string(body)))
		return 1
	}
	_, _ = stdout.Write(body)
	return 0
}
