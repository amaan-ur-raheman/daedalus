package coordinator

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/amaan-ur-raheman/anvil/agent"
)

func noopHandler(_ agent.ContextSnapshot, task agent.Task) agent.Result {
	return agent.Result{TaskID: task.ID, Data: []byte("ok")}
}

func slowHandler(_ agent.ContextSnapshot, task agent.Task) agent.Result {
	time.Sleep(200 * time.Millisecond)
	return agent.Result{TaskID: task.ID, Data: []byte("done")}
}

func newAgent(name string, handler agent.Handler) *agent.Agent {
	if handler == nil {
		handler = noopHandler
	}
	return agent.NewAgent(name, handler)
}

func startAgent(t *testing.T, a *agent.Agent, ctx context.Context) {
	t.Helper()
	go a.Run(ctx)
}

// --- Register / Unregister ---

func TestRegisterAndGetAgent(t *testing.T) {
	c := New(10)
	a := newAgent("coder", nil)
	c.Register(a, "code")

	entry := c.GetAgent("coder")
	if entry == nil {
		t.Fatal("expected agent to be registered")
	}
	if entry.Agent != a {
		t.Fatal("registered agent mismatch")
	}
	if len(entry.Types) != 1 || entry.Types[0] != "code" {
		t.Fatalf("expected types [code], got %v", entry.Types)
	}
}

func TestUnregisterAgent(t *testing.T) {
	c := New(10)
	a := newAgent("coder", nil)
	c.Register(a, "code")
	c.Unregister("coder")

	if entry := c.GetAgent("coder"); entry != nil {
		t.Fatal("expected agent to be unregistered")
	}
}

func TestAgents(t *testing.T) {
	c := New(10)
	c.Register(newAgent("a", nil), "x")
	c.Register(newAgent("b", nil), "y")

	names := c.Agents()
	if len(names) != 2 {
		t.Fatalf("expected 2 agents, got %d", len(names))
	}
}

// --- Dispatch ---

func TestDispatchToCorrectAgent(t *testing.T) {
	c := New(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a := newAgent("coder", nil)
	startAgent(t, a, ctx)
	c.Register(a, "code")

	task := agent.Task{ID: "t1", Type: "code", Payload: []byte("hello")}
	err := c.Dispatch(context.Background(), task)
	if err != nil {
		t.Fatalf("dispatch failed: %v", err)
	}

	// collect result
	select {
	case result := <-c.Results():
		if result.TaskID != "t1" {
			t.Fatalf("expected task t1, got %s", result.TaskID)
		}
		if string(result.Data) != "ok" {
			t.Fatalf("expected data 'ok', got '%s'", result.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for result")
	}
}

func TestDispatchNotFound(t *testing.T) {
	c := New(10)
	task := agent.Task{ID: "t1", Type: "unknown"}
	err := c.Dispatch(context.Background(), task)
	if err == nil {
		t.Fatal("expected error for unknown task type")
	}
}

func TestDispatchTimeoutFullInbox(t *testing.T) {
	c := New(1) // tiny buffer

	// agent NOT started — inbox stays full after first dispatch
	a := newAgent("stuck", nil)
	c.Register(a, "work")

	// fill the inbox (agent not reading, buffer=1 fills up)
	c.Dispatch(context.Background(), agent.Task{ID: "fill", Type: "work"})

	// this should timeout because inbox is full
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	err := c.Dispatch(ctx2, agent.Task{ID: "blocked", Type: "work"})
	if err == nil {
		t.Fatal("expected timeout error on full inbox")
	}
}

// --- Collect ---

func TestCollectByTaskID(t *testing.T) {
	c := New(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a := newAgent("worker", nil)
	startAgent(t, a, ctx)
	c.Register(a, "work")

	task := agent.Task{ID: "t42", Type: "work"}
	c.Dispatch(context.Background(), task)

	result, err := c.Collect(context.Background(), "t42")
	if err != nil {
		t.Fatalf("collect failed: %v", err)
	}
	if result.TaskID != "t42" {
		t.Fatalf("expected t42, got %s", result.TaskID)
	}
}

// --- DAG / Cycle Detection ---

func TestNoCycleDependencies(t *testing.T) {
	c := New(10)
	if err := c.AddDependency("review", "code"); err != nil {
		t.Fatalf("unexpected cycle: %v", err)
	}
	if err := c.AddDependency("deploy", "review"); err != nil {
		t.Fatalf("unexpected cycle: %v", err)
	}
}

func TestCycleDetection(t *testing.T) {
	c := New(10)
	c.AddDependency("b", "a")
	c.AddDependency("c", "b")

	err := c.AddDependency("a", "c") // a→c→b→a = cycle
	if err != ErrCycleDetected {
		t.Fatalf("expected ErrCycleDetected, got %v", err)
	}
}

func TestSelfCycle(t *testing.T) {
	c := New(10)
	err := c.AddDependency("a", "a")
	if err != ErrCycleDetected {
		t.Fatalf("expected ErrCycleDetected for self-cycle, got %v", err)
	}
}

// --- Timeout ---

func TestDispatchContextCancellation(t *testing.T) {
	c := New(10)

	a := newAgent("slow", slowHandler)
	c.Register(a, "work")

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	err := c.Dispatch(ctx, agent.Task{ID: "t1", Type: "work"})
	if err == nil {
		t.Fatal("expected error from cancelled context")
	}
}

// --- Agent State Tracking ---

func TestAgentStates(t *testing.T) {
	c := New(10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a := newAgent("worker", nil)
	startAgent(t, a, ctx)
	c.Register(a, "work")

	states := c.AgentStates()
	if len(states) != 1 {
		t.Fatalf("expected 1 state, got %d", len(states))
	}
	// agent should be idle after processing
	time.Sleep(50 * time.Millisecond) // let it start
	states = c.AgentStates()
	if _, ok := states["worker"]; !ok {
		t.Fatal("expected worker state")
	}
}

// --- Concurrent Dispatch ---

func TestConcurrentDispatch(t *testing.T) {
	c := New(100)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a := newAgent("worker", nil)
	startAgent(t, a, ctx)
	c.Register(a, "work")

	var wg sync.WaitGroup
	n := 20
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			task := agent.Task{
				ID:      fmt.Sprintf("t%d", id),
				Type:    "work",
				Payload: []byte(fmt.Sprintf("payload-%d", id)),
			}
			if err := c.Dispatch(context.Background(), task); err != nil {
				t.Errorf("dispatch %d failed: %v", id, err)
			}
		}(i)
	}
	wg.Wait()

	// collect all results
	received := 0
	timeout := time.After(5 * time.Second)
	for received < n {
		select {
		case <-c.Results():
			received++
		case <-timeout:
			t.Fatalf("timeout: received %d/%d results", received, n)
		}
	}
}
