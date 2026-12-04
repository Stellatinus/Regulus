package sdk_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/Stellatinus/Regulus/sdk"
	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

// Serve answers the two calls of the contract on the socket the host names, and
// stops when its context ends.
func TestServeAnswersDescribeAndHealth(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "p.sock")
	t.Setenv(sdk.EnvSocket, socket)
	healthy := true
	p := sdk.Plugin{ID: "t", Version: "1.2.3", APIVersion: 1, Health: func(context.Context) error {
		if healthy {
			return nil
		}
		return errors.New("broken")
	}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- sdk.Serve(ctx, p, nil) }()

	conn, err := grpc.NewClient("unix:"+socket, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	c := pluginv1.NewPluginServiceClient(conn)
	call := func() context.Context {
		cctx, cc := context.WithTimeout(context.Background(), 5*time.Second)
		t.Cleanup(cc)
		return cctx
	}

	d, err := c.Describe(call(), &pluginv1.DescribeRequest{}, grpc.WaitForReady(true))
	if err != nil {
		t.Fatal(err)
	}
	if d.Id != "t" || d.Version != "1.2.3" || d.ApiVersion != 1 {
		t.Errorf("Describe = %v", d)
	}
	h, err := c.Health(call(), &pluginv1.HealthRequest{})
	if err != nil || h.Status != pluginv1.HealthResponse_STATUS_SERVING {
		t.Errorf("Health = %v, %v", h, err)
	}
	healthy = false
	h, err = c.Health(call(), &pluginv1.HealthRequest{})
	if err != nil || h.Status != pluginv1.HealthResponse_STATUS_NOT_SERVING || h.Message != "broken" {
		t.Errorf("Health of a broken plugin = %v, %v", h, err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not stop when its context ended")
	}
}

func TestServeNeedsTheSocketFromTheHost(t *testing.T) {
	t.Setenv(sdk.EnvSocket, "")
	if err := sdk.Serve(context.Background(), sdk.Plugin{ID: "t"}, nil); err == nil {
		t.Error("Serve started without REGULUS_PLUGIN_SOCKET")
	}
}
