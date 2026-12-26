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
	// MaxResponseBytes bounds the answer read (ENG-6); zero is the size of a
	// request, which an operation that returns data may exceed.
	MaxResponseBytes int64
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

	limit := c.MaxResponseBytes
	if limit <= 0 {
		limit = maxRequestBytes
	}
	return exchangeUpTo(conn, payload, limit)
}

// exchange is exchangeUpTo with the default bound on the answer.
func exchange(conn io.ReadWriter, payload []byte) (Response, error) {
	return exchangeUpTo(conn, payload, maxRequestBytes)
}

// exchangeUpTo writes the request and reads the answer. The helper refuses an
// unauthorised peer without reading its request and closes, so the write can
// fail although the refusal is already waiting to be read: the answer wins over
// the write error.
func exchangeUpTo(conn io.ReadWriter, payload []byte, limit int64) (Response, error) {
	_, writeErr := conn.Write(payload)
	line, err := bufio.NewReader(io.LimitReader(conn, limit)).ReadBytes('\n')
	var resp Response
	if err == nil || len(line) > 0 {
		if err = json.Unmarshal(line, &resp); err == nil {
			return resp, nil
		}
		err = fmt.Errorf("decode response: %w", err)
	} else {
		err = fmt.Errorf("read response: %w", err)
	}
	if writeErr != nil {
		return Response{}, fmt.Errorf("write request: %w", writeErr)
	}
	return Response{}, err
}
