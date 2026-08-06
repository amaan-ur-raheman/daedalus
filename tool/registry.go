package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

const maxSafetyTimeout = 5 * time.Minute

// Registry is a dynamic, thread-safe tool registry.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
	watch map[string][]func(Tool)
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]Tool),
		watch: make(map[string][]func(Tool)),
	}
}

// Register adds or replaces a tool and notifies watchers.
func (r *Registry) Register(t Tool) {
	name := t.Name()
	r.mu.Lock()
	r.tools[name] = t
	callbacks := append([]func(Tool){}, r.watch[name]...)
	r.mu.Unlock()

	for _, fn := range callbacks {
		fn(t)
	}
}

// Deregister removes a tool and notifies watchers with nil.
func (r *Registry) Deregister(name string) {
	r.mu.Lock()
	delete(r.tools, name)
	callbacks := append([]func(Tool){}, r.watch[name]...)
	r.mu.Unlock()

	for _, fn := range callbacks {
		fn(nil)
	}
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	t, ok := r.tools[name]
	r.mu.RUnlock()
	return t, ok
}

// List returns all registered tools.
func (r *Registry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	return out
}

// Snapshot returns a copy of the current tool list (safe for concurrent use).
func (r *Registry) Snapshot() []Tool {
	return r.List()
}

// Watch registers a callback that fires on Register/Deregister for the named tool.
func (r *Registry) Watch(name string, fn func(Tool)) {
	r.mu.Lock()
	r.watch[name] = append(r.watch[name], fn)
	r.mu.Unlock()
}

// Execute runs a tool by name with timeout enforcement and error mapping.
func (r *Registry) Execute(ctx context.Context, name string, args json.RawMessage) ([]byte, error) {
	t, ok := r.Get(name)
	if !ok {
		return nil, fmt.Errorf("tool not found: %s", name)
	}

	// Apply tool timeout
	toolTimeout := DefaultTimeout
	if tt, ok := t.(ToolWithTimeout); ok {
		toolTimeout = tt.Timeout()
	}

	// Safety timeout: 2× tool timeout or 5min max
	safetyTimeout := toolTimeout * 2
	if safetyTimeout > maxSafetyTimeout {
		safetyTimeout = maxSafetyTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, safetyTimeout)
	defer cancel()

	result, err := t.Execute(ctx, args)
	if err != nil {
		errJSON, _ := json.Marshal(Error{Code: "TOOL_ERROR", Message: err.Error()})
		return errJSON, nil
	}

	return result, nil
}
