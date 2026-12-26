package sdk

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"google.golang.org/grpc"

	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

type fakeHostServer struct {
	pluginv1.UnimplementedPluginHostServiceServer
	last *pluginv1.HostNotifyRequest
}

func (f *fakeHostServer) Notify(_ context.Context, req *pluginv1.HostNotifyRequest) (*pluginv1.HostNotifyResponse, error) {
	f.last = req
	return &pluginv1.HostNotifyResponse{Accepted: true}, nil
}

func TestNotifyOnSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "host.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	fake := &fakeHostServer{}
	pluginv1.RegisterPluginHostServiceServer(srv, fake)
	go func() { _ = srv.Serve(ln) }()
	defer srv.Stop()

	res, err := NotifyOnSocket(context.Background(), sock, NotifyRequest{
		Title:    "Disk warning",
		Body:     "SMART temperature high",
		Severity: "warning",
		Category: "disk.health",
	})
	if err != nil {
		t.Fatalf("NotifyOnSocket: %v", err)
	}
	if !res.Accepted {
		t.Fatalf("expected accepted, got %+v", res)
	}
	if fake.last.GetCategory() != "disk.health" || fake.last.GetTitle() != "Disk warning" {
		t.Fatalf("unexpected request: %+v", fake.last)
	}
}
