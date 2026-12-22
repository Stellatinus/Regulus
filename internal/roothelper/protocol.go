package roothelper

import (
	"context"
	"encoding/json"
	"fmt"
)

// DefaultSocketPath is the local Unix domain socket path for the unified root
// helper, activated by regulus-helper.socket.
const DefaultSocketPath = "/run/regulus/helper.sock"

// maxRequestBytes bounds the size of a single request read from a peer (ENG-6).
const maxRequestBytes = 64 << 10

// ProtocolVersion is the current wire protocol version. Readers ignore unknown
// fields so the protocol grows add-only (UPD-4).
const ProtocolVersion = 1

// Level classifies the privilege and impact of a named helper operation (ARCH-4).
type Level int

const (
	LevelRead        Level = 1
	LevelOperate     Level = 2
	LevelAdmin       Level = 3
	LevelDestructive Level = 4
)

func (l Level) String() string {
	switch l {
	case LevelRead:
		return "read"
	case LevelOperate:
		return "operate"
	case LevelAdmin:
		return "admin"
	case LevelDestructive:
		return "destructive"
	default:
		return fmt.Sprintf("level(%d)", int(l))
	}
}

// Stable response error codes (UX-1, UPD-4).
const (
	CodePermissionDenied = "helper_permission_denied"
	CodeUnknownOperation = "helper_unknown_operation"
	CodeInvalidRequest   = "helper_invalid_request"
	CodeOperationFailed  = "helper_operation_failed"
	CodeBusy             = "helper_busy"
	CodeRefused          = "helper_refused"
)

// Request is a single privileged operation request sent over the Unix socket.
// It names an operation and an optional target ID, never a command or path.
type Request struct {
	Version int             `json:"version,omitempty"`
	Op      string          `json:"op"`
	ID      string          `json:"id,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// Response is the JSON answer returned by the root helper.
type Response struct {
	OK      bool            `json:"ok"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
	Args    []string        `json:"args,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// HandlerFunc executes a single registered operation.
type HandlerFunc func(ctx context.Context, req Request) Response

// OpSpec defines one closed operation in the root helper's registry.
type OpSpec struct {
	Name    string
	Level   Level
	Handler HandlerFunc
}

// ErrorResponse builds a failure Response with a stable code and message.
func ErrorResponse(code, msg string, args ...string) Response {
	return Response{
		OK:      false,
		Code:    code,
		Message: msg,
		Args:    args,
	}
}

// OKResponse builds a success Response with an optional JSON payload.
func OKResponse(data any) Response {
	if data == nil {
		return Response{OK: true}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return ErrorResponse(CodeOperationFailed, fmt.Sprintf("marshal response: %v", err))
	}
	return Response{OK: true, Data: raw}
}
