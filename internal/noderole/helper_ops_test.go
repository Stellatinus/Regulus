package noderole

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

func TestRegisterHelperOpsInstallHubComponents(t *testing.T) {
	srv := roothelper.NewServer(roothelper.Options{})
	dir := filepath.Join(t.TempDir(), "hub-data")
	RegisterHelperOps(srv, HelperConfig{HubDataDir: dir})

	var op *roothelper.OpSpec
	for _, spec := range srv.Operations() {
		if spec.Name == OpInstallHubComponents {
			s := spec
			op = &s
			break
		}
	}
	if op == nil {
		t.Fatalf("expected %s to be registered", OpInstallHubComponents)
	}
	if op.Level != roothelper.LevelAdmin {
		t.Fatalf("level = %v, want LevelAdmin", op.Level)
	}
	resp := op.Handler(context.Background(), roothelper.Request{Op: OpInstallHubComponents})
	if !resp.OK {
		t.Fatalf("handler failed: %+v", resp)
	}
}
