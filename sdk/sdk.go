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
	"strconv"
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

// Serve serves the contract on the socket passed by systemd socket activation
// (LISTEN_FDS / LISTEN_PID, falling back to REGULUS_PLUGIN_SOCKET) until ctx
// ends or the process gets SIGTERM or SIGINT, which the host sends to stop it.
// register, if not nil, adds the plugin's own services to the same server.
func Serve(ctx context.Context, p Plugin, register func(*grpc.Server)) error {
	ln, err := listenFromEnv()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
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

// listenFromEnv returns the listener passed by systemd socket activation
// (LISTEN_FDS >= 1, LISTEN_PID unset or matching this process, FD 3) or
// falls back to listening on REGULUS_PLUGIN_SOCKET.
func listenFromEnv() (net.Listener, error) {
	if fdsStr := os.Getenv("LISTEN_FDS"); fdsStr != "" {
		pidStr := os.Getenv("LISTEN_PID")
		pidMatch := pidStr == ""
		if !pidMatch {
			if pid, err := strconv.Atoi(pidStr); err == nil && pid == os.Getpid() {
				pidMatch = true
			}
		}
		if pidMatch {
			if n, err := strconv.Atoi(fdsStr); err == nil && n >= 1 {
				// Systemd passes activated sockets starting at FD 3.
				const listenFDStart = 3
				f := os.NewFile(uintptr(listenFDStart), "systemd-socket")
				if f == nil {
					return nil, fmt.Errorf("LISTEN_FDS=%d but fd %d is unavailable", n, listenFDStart)
				}
				ln, err := net.FileListener(f)
				_ = f.Close()
				if err != nil {
					return nil, fmt.Errorf("systemd socket activation fd %d: %w", listenFDStart, err)
				}
				return ln, nil
			}
		}
	}

	socket := os.Getenv(EnvSocket)
	if socket == "" {
		return nil, fmt.Errorf("%s is not set: a plugin is started by Regulus, not by hand", EnvSocket)
	}
	return net.Listen("unix", socket)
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
