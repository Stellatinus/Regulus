package sdk

import (
	"context"
	"fmt"
	"net"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

// EnvHostSocket is the Unix domain socket path where the Regulus host serves
// PluginHostService for host calls such as Notify (#717).
const EnvHostSocket = "REGULUS_HOST_SOCKET"

// NotifyRequest is a notification a plugin asks the host to relay (#717).
type NotifyRequest struct {
	Title    string
	Body     string
	Severity string // "info", "warning", "critical"
	Category string
}

// NotifyResult reports whether the host relay accepted or dropped the request.
type NotifyResult struct {
	Accepted  bool
	Reason    string
	Truncated bool
}

// Notify sends a notification request to the Regulus host over REGULUS_HOST_SOCKET (#717).
//
// No Regulus host sets REGULUS_HOST_SOCKET yet, so Notify returns an error:
// nothing is delivered.
func Notify(ctx context.Context, req NotifyRequest) (NotifyResult, error) {
	sock := os.Getenv(EnvHostSocket)
	if sock == "" {
		return NotifyResult{}, fmt.Errorf("%s is not set: the host does not deliver plugin notifications yet", EnvHostSocket)
	}
	return NotifyOnSocket(ctx, sock, req)
}

// NotifyOnSocket sends a notification request to the host socket at sockPath.
func NotifyOnSocket(ctx context.Context, sockPath string, req NotifyRequest) (NotifyResult, error) {
	conn, err := grpc.NewClient(
		"unix://"+sockPath,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		}),
	)
	if err != nil {
		return NotifyResult{}, err
	}
	defer func() { _ = conn.Close() }()
	resp, err := pluginv1.NewPluginHostServiceClient(conn).Notify(ctx, &pluginv1.HostNotifyRequest{
		Title:    req.Title,
		Body:     req.Body,
		Severity: req.Severity,
		Category: req.Category,
	})
	if err != nil {
		return NotifyResult{}, err
	}
	return NotifyResult{
		Accepted:  resp.GetAccepted(),
		Reason:    resp.GetReason(),
		Truncated: resp.GetTruncated(),
	}, nil
}
