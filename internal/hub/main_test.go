package hub

import (
	"os"
	"testing"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestMain(m *testing.M) {
	restoreAuth := auth.SetHashCostForTesting(64, 1)
	storage.SetSyncOffForTesting(true)
	code := m.Run()
	storage.SetSyncOffForTesting(false)
	restoreAuth()
	os.Exit(code)
}
