package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
)

type metricsTestVerifier struct{ id apps.AppIdentity }

func (v metricsTestVerifier) Verify(_ context.Context, bearer string) (apps.AppIdentity, bool) {
	return v.id, bearer == "tok-1"
}

func TestAppCardMetricsHealthAndAppsOverview(t *testing.T) {
	st := newAppAPIState()
	id := apps.AppIdentity{NodeID: BuiltinAgentID, AppID: "adguard"}
	verifier := metricsTestVerifier{id: id}
	h := newAppAPIHandler(verifier, st, nil, func(*http.Request) bool { return true })

	body := map[string]any{
		"status":  "ok",
		"message": "running",
		"metrics": []apps.CardMetric{
			{Key: "queries", LabelEN: "Queries", LabelIT: "Query", Value: "18.4k"},
			{Key: "blocked", LabelEN: "Block", LabelIT: "Bloccate", Value: "22", Unit: "%"},
			{Key: "m3", LabelEN: "3", LabelIT: "3", Value: "3"},
			{Key: "m4", LabelEN: "4", LabelIT: "4", Value: "4"},
			{Key: "m5", LabelEN: "5", LabelIT: "5", Value: "5"},
			{Key: "m6", LabelEN: "6", LabelIT: "6", Value: "6"},
			{Key: "m7", LabelEN: "7", LabelIT: "7", Value: "7"}, // exceeds appMaxCardMetrics (6)
		},
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/app/v1/health", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer tok-1")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var rep AppHealthReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Truncated || len(rep.Metrics) != appMaxCardMetrics {
		t.Fatalf("expected truncated metrics capped at %d, got truncated=%v len=%d", appMaxCardMetrics, rep.Truncated, len(rep.Metrics))
	}

	// Verify GET /api/apps enriches AppStatus with HealthStatus and Metrics.
	fa := &fakeApps{ov: &apps.Overview{Apps: []apps.AppStatus{{State: apps.State{ID: "adguard"}, Status: "running"}}}}
	a := appsAPI(t, auth.RoleAdmin, fa)
	a.handler = appsHandler(fa, nil, nil, st)
	req2 := httptest.NewRequest(http.MethodGet, "/api/apps", nil)
	rec2 := httptest.NewRecorder()
	a.handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /api/apps = %d: %s", rec2.Code, rec2.Body.String())
	}
	var ov apps.Overview
	if err := json.Unmarshal(rec2.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if len(ov.Apps) != 1 || ov.Apps[0].HealthStatus != "ok" || len(ov.Apps[0].Metrics) != appMaxCardMetrics {
		t.Fatalf("expected enriched metrics on app, got %+v", ov.Apps)
	}
}
