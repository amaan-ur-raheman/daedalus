package tool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/amaan-ur-raheman/anvil/tool"
)

// mockTool is a simple tool for testing.
type mockTool struct {
	name        string
	description string
	schema      []byte
	timeout     time.Duration
	execFn      func(ctx context.Context, args json.RawMessage) ([]byte, error)
}

func (m *mockTool) Name() string        { return m.name }
func (m *mockTool) Description() string { return m.description }
func (m *mockTool) Schema() []byte      { return m.schema }
func (m *mockTool) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	if m.execFn != nil {
		return m.execFn(ctx, args)
	}
	return []byte(`{"ok":true}`), nil
}
func (m *mockTool) Timeout() time.Duration { return m.timeout }

func newMock(name string) *mockTool {
	return &mockTool{
		name:        name,
		description: "mock tool " + name,
		schema:      []byte(`{"type":"object"}`),
	}
}

func TestRegistry_RegisterAndGet(t *testing.T) {
	r := tool.NewRegistry()
	tool1 := newMock("alpha")

	r.Register(tool1)

	got, ok := r.Get("alpha")
	if !ok {
		t.Fatal("expected tool to be found")
	}
	if got.Name() != "alpha" {
		t.Fatalf("expected name alpha, got %s", got.Name())
	}
}

func TestRegistry_GetNotFound(t *testing.T) {
	r := tool.NewRegistry()

	_, ok := r.Get("nonexistent")
	if ok {
		t.Fatal("expected tool not found")
	}
}

func TestRegistry_Deregister(t *testing.T) {
	r := tool.NewRegistry()
	r.Register(newMock("alpha"))

	r.Deregister("alpha")

	_, ok := r.Get("alpha")
	if ok {
		t.Fatal("expected tool to be deregistered")
	}
}

func TestRegistry_List(t *testing.T) {
	r := tool.NewRegistry()
	r.Register(newMock("alpha"))
	r.Register(newMock("beta"))

	tools := r.List()
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}
}

func TestRegistry_Snapshot(t *testing.T) {
	r := tool.NewRegistry()
	r.Register(newMock("alpha"))

	snap := r.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 tool in snapshot, got %d", len(snap))
	}

	// Mutating snapshot shouldn't affect registry
	r.Register(newMock("beta"))
	if len(snap) != 1 {
		t.Fatal("snapshot was mutated by registry change")
	}
}

func TestRegistry_Replace(t *testing.T) {
	r := tool.NewRegistry()
	r.Register(newMock("alpha"))

	// Replace with different description
	tool2 := newMock("alpha")
	tool2.description = "replaced"
	r.Register(tool2)

	got, _ := r.Get("alpha")
	if got.Description() != "replaced" {
		t.Fatalf("expected replaced description, got %s", got.Description())
	}
}

func TestRegistry_Watch(t *testing.T) {
	r := tool.NewRegistry()

	var received []tool.Tool
	r.Watch("alpha", func(t tool.Tool) {
		received = append(received, t)
	})

	r.Register(newMock("alpha"))
	r.Register(newMock("beta")) // different name, shouldn't trigger
	r.Deregister("alpha")

	if len(received) != 2 {
		t.Fatalf("expected 2 watch callbacks, got %d", len(received))
	}
	if received[0] == nil {
		t.Fatal("first callback should be the registered tool")
	}
	if received[1] != nil {
		t.Fatal("second callback should be nil (deregister)")
	}
}

func TestRegistry_ConcurrentAccess(t *testing.T) {
	r := tool.NewRegistry()
	var wg sync.WaitGroup

	// Concurrent registers
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			r.Register(newMock(fmt.Sprintf("tool-%d", n)))
		}(i)
	}

	// Concurrent reads
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			r.Get(fmt.Sprintf("tool-%d", n))
			r.List()
			r.Snapshot()
		}(i)
	}

	wg.Wait()

	tools := r.List()
	if len(tools) != 100 {
		t.Fatalf("expected 100 tools, got %d", len(tools))
	}
}

func TestRegistry_Execute(t *testing.T) {
	r := tool.NewRegistry()
	r.Register(newMock("alpha"))

	result, err := r.Execute(context.Background(), "alpha", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var out map[string]bool
	json.Unmarshal(result, &out)
	if !out["ok"] {
		t.Fatal("expected ok:true in result")
	}
}

func TestRegistry_ExecuteNotFound(t *testing.T) {
	r := tool.NewRegistry()

	_, err := r.Execute(context.Background(), "nonexistent", json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("expected error for nonexistent tool")
	}
}

func TestRegistry_ExecuteErrorMapping(t *testing.T) {
	r := tool.NewRegistry()

	failTool := newMock("fail")
	failTool.execFn = func(ctx context.Context, args json.RawMessage) ([]byte, error) {
		return nil, fmt.Errorf("something broke")
	}
	r.Register(failTool)

	result, err := r.Execute(context.Background(), "fail", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("expected no error (errors are wrapped), got: %v", err)
	}

	var toolErr tool.Error
	json.Unmarshal(result, &toolErr)
	if toolErr.Code != "TOOL_ERROR" {
		t.Fatalf("expected code TOOL_ERROR, got %s", toolErr.Code)
	}
	if toolErr.Message != "something broke" {
		t.Fatalf("expected message 'something broke', got %s", toolErr.Message)
	}
}

func TestRegistry_ExecuteTimeout(t *testing.T) {
	r := tool.NewRegistry()

	slowTool := newMock("slow")
	slowTool.timeout = 10 * time.Millisecond
	slowTool.execFn = func(ctx context.Context, args json.RawMessage) ([]byte, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return []byte(`{"done":true}`), nil
		}
	}
	r.Register(slowTool)

	result, err := r.Execute(context.Background(), "slow", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should get a TOOL_ERROR with deadline exceeded
	var toolErr tool.Error
	json.Unmarshal(result, &toolErr)
	if toolErr.Code != "TOOL_ERROR" {
		t.Fatalf("expected TOOL_ERROR, got %s", toolErr.Code)
	}
}

func TestRegistry_ExecuteSafetyTimeout(t *testing.T) {
	r := tool.NewRegistry()

	// Tool declares 3min timeout — safety net = min(6min, 5min) = 5min
	// Verify safety timeout is applied by checking ctx deadline is set
	bigTool := newMock("big")
	bigTool.timeout = 3 * time.Minute
	bigTool.execFn = func(ctx context.Context, args json.RawMessage) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			return nil, fmt.Errorf("no deadline set")
		}
		remaining := time.Until(deadline)
		// Safety timeout = min(2*3min, 5min) = 5min
		// So deadline should be ~5min from now
		if remaining > 5*time.Minute+time.Second {
			return nil, fmt.Errorf("safety timeout too large: %v", remaining)
		}
		return []byte(`{"ok":true}`), nil
	}
	r.Register(bigTool)

	result, err := r.Execute(context.Background(), "big", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var out map[string]bool
	json.Unmarshal(result, &out)
	if !out["ok"] {
		t.Fatal("expected ok:true")
	}
}
