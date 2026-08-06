# ADR-0004: Tool Interface and Registry

**Status:** Accepted
**Date:** 2026-08-06
**Decision:** Tool Interface and Registry Design

## Context

Agents invoke tools to interact with the real world (files, git, docker, APIs). Tools need a consistent interface for discovery, execution, and result handling. The design must support dynamic registration (hot-loading plugins) and align with the gRPC ToolService from ADR-0003.

## Decision

### Tool Interface

Minimal — four methods. Everything else is optional decoration.

```go
package tool

type Tool interface {
    Name() string
    Description() string
    Schema() []byte          // JSON Schema for parameters
    Execute(ctx context.Context, args json.RawMessage) ([]byte, error)
}
```

- **Name** — unique identifier (e.g. "read_file", "git_commit")
- **Description** — human/LLM-readable description of what the tool does
- **Schema** — JSON Schema defining expected arguments
- **Execute** — runs the tool, returns JSON result or error

### Tool Result

JSON bytes. The agent converts to a `tool_result` message for the LLM.

```go
type Result struct {
    Data []byte
}

type Error struct {
    Code    string `json:"code"`
    Message string `json:"message"`
}
```

Errors returned from `Execute` are wrapped into `tool_result` messages with `is_error: true`. The agent doesn't crash — it reports the error to the LLM and continues.

### Timeouts

Tool-managed with a registry safety net:

1. **Tool declares its timeout** via an optional `Timeout()` method (default: 30s)
2. **Registry wraps execution** with a safety timeout (2× tool timeout or 5min max)
3. **Caller can override** via `context.WithTimeout` — the tighter timeout wins

```go
type ToolWithTimeout interface {
    Tool
    Timeout() time.Duration
}
```

### Registry

Dynamic — tools register and deregister at runtime. Supports hot-loading plugins.

```go
type Registry struct {
    mu    sync.RWMutex
    tools map[string]Tool
    watch map[string]func(Tool) // change listeners
}

func NewRegistry() *Registry

// Register adds or replaces a tool
func (r *Registry) Register(t Tool)

// Deregister removes a tool
func (r *Registry) Deregister(name string)

// Get returns a tool by name
func (r *Registry) Get(name string) (Tool, bool)

// List returns all registered tools
func (r *Registry) List() []Tool

// Watch registers a callback for tool changes (for live UI updates)
func (r *Registry) Watch(name string, fn func(Tool))

// Snapshot returns a copy of the current tool list (safe for concurrent use)
func (r *Registry) Snapshot() []Tool
```

### Agent-Tool Interaction

The agent discovers tools via the registry and executes them through a wrapper that handles timeouts, logging, and error mapping:

```go
func (r *Registry) Execute(ctx context.Context, name string, args json.RawMessage) ([]byte, error) {
    t, ok := r.Get(name)
    if !ok {
        return nil, fmt.Errorf("tool not found: %s", name)
    }
    
    // Apply tool timeout
    if tt, ok := t.(ToolWithTimeout); ok {
        var cancel context.CancelFunc
        ctx, cancel = context.WithTimeout(ctx, tt.Timeout())
        defer cancel()
    }
    
    // Execute
    result, err := t.Execute(ctx, args)
    if err != nil {
        // Wrap as tool error
        errJSON, _ := json.Marshal(Error{Code: "TOOL_ERROR", Message: err.Error()})
        return errJSON, nil // returns as tool_result with is_error
    }
    
    return result, nil
}
```

### Mapping to gRPC

The gRPC ToolService (ADR-0003) wraps the Registry:

```protobuf
service ToolService {
  rpc Execute(ToolExecuteRequest) returns (ToolExecuteResponse);
  rpc List(ListRequest) returns (ListResponse);
  rpc Stream(ToolExecuteRequest) returns (stream ToolEvent);
}
```

- `Execute` → `registry.Execute(ctx, name, args)`
- `List` → `registry.Snapshot()` → serialized to `ToolInfo` messages
- `Stream` → wraps `Execute` with progress events for long-running tools

### Example Tool

```go
type ReadFileTool struct{}

func (t *ReadFileTool) Name() string        { return "read_file" }
func (t *ReadFileTool) Description() string { return "Read file contents" }
func (t *ReadFileTool) Schema() []byte      { return []byte(`{"type":"object","properties":{"path":{"type":"string"}}}`) }
func (t *ReadFileTool) Timeout() time.Duration { return 5 * time.Second }

func (t *ReadFileTool) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
    var params struct {
        Path string `json:"path"`
    }
    if err := json.Unmarshal(args, &params); err != nil {
        return nil, fmt.Errorf("invalid args: %w", err)
    }
    
    data, err := os.ReadFile(params.Path)
    if err != nil {
        return nil, err
    }
    
    return json.Marshal(map[string]string{"content": string(data)})
}
```

## Consequences

- Minimal interface = low barrier to writing new tools
- JSON Schema is the lingua franca for LLM function calling and gRPC ToolInfo
- Dynamic registry supports plugins without restarts
- Tool-managed timeouts with safety net = flexible but bounded
- Registry wrapper handles cross-cutting concerns (timeout, error mapping) so individual tools stay simple
