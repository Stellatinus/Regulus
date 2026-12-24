package roothelper

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// Client calls the unified root helper over its local Unix domain socket.
type Client struct {
	SocketPath string
	Timeout    time.Duration
}

// NewClient returns a Client targeting socketPath (or DefaultSocketPath if empty).
func NewClient(socketPath string) *Client {
	if socketPath == "" {
		socketPath = DefaultSocketPath
	}
	return &Client{
		SocketPath: socketPath,
		Timeout:    30 * time.Second,
	}
}

// Available reports whether the root helper Unix socket exists on disk.
func Available(socketPath string) bool {
	if socketPath == "" {
		socketPath = DefaultSocketPath
	}
	info, err := os.Stat(socketPath)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSocket != 0
}

// Call sends a single operation request to the root helper and decodes the response.
func (c *Client) Call(ctx context.Context, op, id string, args any) (Response, error) {
	var rawArgs json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return Response{}, fmt.Errorf("marshal args: %w", err)
		}
		rawArgs = b
	}
	req := Request{
		Version: ProtocolVersion,
		Op:      op,
		ID:      id,
		Args:    rawArgs,
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return Response{}, fmt.Errorf("marshal request: %w", err)
	}
	payload = append(payload, '\n')

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "unix", c.SocketPath)
	if err != nil {
		return Response{}, fmt.Errorf("dial root helper %s: %w", c.SocketPath, err)
	}
	defer func() { _ = conn.Close() }()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}

	_, writeErr := conn.Write(payload)
	// The helper refuses a peer and closes without reading the request, so the
	// write can fail with the refusal already waiting: read it anyway.
	line, err := bufio.NewReader(io.LimitReader(conn, maxRequestBytes)).ReadBytes('\n')
	if writeErr != nil {
		var refusal Response
		if json.Unmarshal(line, &refusal) == nil && !refusal.OK && refusal.Code != "" {
			return refusal, nil
		}
		return Response{}, fmt.Errorf("write request: %w", writeErr)
	}
	if err != nil && len(line) == 0 {
		return Response{}, fmt.Errorf("read response: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("decode response: %w", err)
	}
	return resp, nil
}
