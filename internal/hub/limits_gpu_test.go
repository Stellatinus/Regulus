package hub

import (
	"encoding/json"
	"math"
	"testing"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// What a peer says about its GPUs is bounded, and a value that is not a number
// never reaches the API (it cannot be written in JSON).
func TestSanitizeReportBoundsGPUs(t *testing.T) {
	t.Parallel()
	r := &agentv1.MetricsReport{Gpus: []*agentv1.GpuMetrics{{UsagePercent: math.NaN()}, {UsagePercent: math.Inf(1)}, {UsagePercent: 250}}}
	if !sanitizeReport(r) || len(r.Gpus) != 1 || r.Gpus[0].GetUsagePercent() != 100 {
		t.Fatalf("got %v", r.Gpus)
	}
	if _, err := json.Marshal(toPoint(MetricsSample{Report: r}, nil)); err != nil {
		t.Fatal(err)
	}
	many := &agentv1.MetricsReport{}
	for range maxGPUsPerAgent + 1 {
		many.Gpus = append(many.Gpus, &agentv1.GpuMetrics{})
	}
	if !sanitizeReport(many) || len(many.Gpus) != maxGPUsPerAgent {
		t.Fatalf("got %d GPUs", len(many.Gpus))
	}
}
