package tool

import (
	"context"
	"encoding/json"
	"time"
)

// Tool is the minimal interface every tool implements.
type Tool interface {
	Name() string
	Description() string
	Schema() []byte
	Execute(ctx context.Context, args json.RawMessage) ([]byte, error)
}

// ToolWithTimeout is an optional interface for tools that declare their own timeout.
type ToolWithTimeout interface {
	Tool
	Timeout() time.Duration
}

// Error is a JSON-serializable tool error.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// DefaultTimeout is the fallback timeout for tools that don't declare one.
const DefaultTimeout = 30 * time.Second
