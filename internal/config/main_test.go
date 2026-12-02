package config

import (
	"os"
	"testing"
)

// The tests do not depend on the memory of the machine they run on: with the
// size unknown, the default of metrics_budget is DefaultMetricsBudget.
func TestMain(m *testing.M) {
	totalMemory = func() uint64 { return 0 }
	os.Exit(m.Run())
}
