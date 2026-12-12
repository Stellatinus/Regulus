// Package sdk is what a plugin written in Go uses to serve the plugin
// contract (proto/regulus/plugin/v1) on the socket the host gives it. It does
// not decide what the plugin does, and a plugin in another language does not
// need it: serving the contract on REGULUS_PLUGIN_SOCKET is enough
// (docs/plugins/writing-a-plugin.md).
package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"

	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

// Environment the host sets for a plugin.
const (
	EnvSocket      = "REGULUS_PLUGIN_SOCKET"
	EnvID          = "REGULUS_PLUGIN_ID"
	EnvRole        = "REGULUS_PLUGIN_ROLE"
	EnvCoreVersion = "REGULUS_CORE_VERSION"
	EnvDataDir     = "REGULUS_PLUGIN_DATA_DIR"
)

// CallError is an error with a machine-readable code returned by a plugin Call handler.
type CallError struct {
	Code    string
	Message string
}

func (e CallError) Error() string { return e.Message }

// Plugin is what the plugin tells the host about itself; it must match its
// plugin.yaml.
type Plugin struct {
	ID         string
	Version    string
	APIVersion uint32
	// Health is asked periodically; nil means always serving. A non-nil error
	// is reported as not serving, with the error as the message.
	Health func(ctx context.Context) error
	// Call, if set, serves operations requested by the plugin's UI module
	// through the hub bridge (PluginCallService).
	Call func(ctx context.Context, op string, params json.RawMessage) (any, error)
}

// Serve serves the contract on the socket named by REGULUS_PLUGIN_SOCKET
// until ctx ends or the process gets SIGTERM or SIGINT, which the host sends
// to stop it. register, if not nil, adds the plugin's own services to the
// same server.
func Serve(ctx context.Context, p Plugin, register func(*grpc.Server)) error {
	socket := os.Getenv(EnvSocket)
	if socket == "" {
		return fmt.Errorf("%s is not set: a plugin is started by Regulus, not by hand", EnvSocket)
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	srv := grpc.NewServer()
	pluginv1.RegisterPluginServiceServer(srv, &service{p: p})
	if p.Call != nil {
		pluginv1.RegisterPluginCallServiceServer(srv, &callService{fn: p.Call})
	}
	if register != nil {
		register(srv)
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

type service struct {
	pluginv1.UnimplementedPluginServiceServer
	p Plugin
}

func (s *service) Describe(context.Context, *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	return &pluginv1.DescribeResponse{Id: s.p.ID, Version: s.p.Version, ApiVersion: s.p.APIVersion}, nil
}

func (s *service) Health(ctx context.Context, _ *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	if s.p.Health != nil {
		if err := s.p.Health(ctx); err != nil {
			return &pluginv1.HealthResponse{Status: pluginv1.HealthResponse_STATUS_NOT_SERVING, Message: err.Error()}, nil
		}
	}
	return &pluginv1.HealthResponse{Status: pluginv1.HealthResponse_STATUS_SERVING}, nil
}

type callService struct {
	pluginv1.UnimplementedPluginCallServiceServer
	fn func(ctx context.Context, op string, params json.RawMessage) (any, error)
}

func (c *callService) Call(ctx context.Context, req *pluginv1.CallRequest) (*pluginv1.CallResponse, error) {
	res, err := c.fn(ctx, req.GetOp(), json.RawMessage(req.GetParamsJson()))
	if err != nil {
		var ce CallError
		if errors.As(err, &ce) {
			return &pluginv1.CallResponse{ErrorCode: ce.Code, ErrorMessage: ce.Message}, nil
		}
		return &pluginv1.CallResponse{ErrorCode: "plugin_call_failed", ErrorMessage: err.Error()}, nil
	}
	b, err := json.Marshal(res)
	if err != nil {
		return &pluginv1.CallResponse{ErrorCode: "plugin_call_failed", ErrorMessage: err.Error()}, nil
	}
	return &pluginv1.CallResponse{DataJson: b}, nil
}
