package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amaan-ur-raheman/anvil/llm"
)

func TestAgent_ReceivesTaskAndReturnsResult(t *testing.T) {
	handler := func(ctx ContextSnapshot, task Task) Result {
		return Result{
			Data:     []byte("done"),
			Metadata: map[string]string{"processed": "true"},
		}
	}

	a := NewAgent("test-agent", handler)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go a.Run(ctx)

	reply := make(chan Result, 1)
	task := Task{
		ID:      "task-1",
		Type:    "test",
		Payload: []byte("hello"),
		ReplyTo: reply,
		Timeout: 5 * time.Second,
	}

	a.Inbox <- task

	select {
	case result := <-reply:
		if result.TaskID != "task-1" {
			t.Errorf("expected TaskID task-1, got %s", result.TaskID)
		}
		if string(result.Data) != "done" {
			t.Errorf("expected data 'done', got %s", string(result.Data))
		}
		if result.Metadata["processed"] != "true" {
			t.Errorf("expected metadata processed=true, got %v", result.Metadata)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for result")
	}

	a.Stop()
	a.Wait()
}

func TestAgent_HandlerError(t *testing.T) {
	handler := func(ctx ContextSnapshot, task Task) Result {
		return Result{
			Error: errors.New("something went wrong"),
		}
	}

	a := NewAgent("error-agent", handler)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go a.Run(ctx)

	reply := make(chan Result, 1)
	task := Task{
		ID:      "task-err",
		Type:    "test",
		ReplyTo: reply,
		Timeout: 5 * time.Second,
	}

	a.Inbox <- task

	select {
	case result := <-reply:
		if result.Error == nil {
			t.Fatal("expected error, got nil")
		}
		if result.Error.Error() != "something went wrong" {
			t.Errorf("expected error message 'something went wrong', got %s", result.Error.Error())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for result")
	}

	// Check state is Error
	state := a.GetState()
	if state != AgentError {
		t.Errorf("expected state AgentError, got %d", state)
	}

	a.Stop()
	a.Wait()
}

func TestAgent_StreamsEvents(t *testing.T) {
	handler := func(ctx ContextSnapshot, task Task) Result {
		// Stream some tokens
		task.Stream <- llm.StreamEvent{Type: llm.StreamEventToken, Token: "hello"}
		task.Stream <- llm.StreamEvent{Type: llm.StreamEventToken, Token: " world"}
		return Result{Data: []byte("complete")}
	}

	a := NewAgent("stream-agent", handler)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go a.Run(ctx)

	stream := make(chan llm.StreamEvent, 10)
	reply := make(chan Result, 1)
	task := Task{
		ID:      "task-stream",
		Type:    "test",
		ReplyTo: reply,
		Stream:  stream,
		Timeout: 5 * time.Second,
	}

	a.Inbox <- task

	// Read stream events
	var tokens []string
	for i := 0; i < 2; i++ {
		select {
		case event := <-stream:
			if event.Type != llm.StreamEventToken {
				t.Errorf("expected Token event, got %d", event.Type)
			}
			tokens = append(tokens, event.Token)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for stream event")
		}
	}

	if len(tokens) != 2 || tokens[0] != "hello" || tokens[1] != " world" {
		t.Errorf("expected tokens [hello, world], got %v", tokens)
	}

	// Wait for result
	select {
	case result := <-reply:
		if string(result.Data) != "complete" {
			t.Errorf("expected data 'complete', got %s", string(result.Data))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for result")
	}

	a.Stop()
	a.Wait()
}

func TestAgent_ContextCancellation(t *testing.T) {
	handler := func(ctx ContextSnapshot, task Task) Result {
		// Block until context is done
		<-task.ReplyTo // will never receive because we cancel
		return Result{}
	}

	a := NewAgent("cancel-agent", handler)
	ctx, cancel := context.WithCancel(context.Background())

	go a.Run(ctx)

	// Cancel context
	cancel()

	// Agent should exit within a reasonable time
	done := make(chan struct{})
	go func() {
		a.Wait()
		close(done)
	}()

	select {
	case <-done:
		// success
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not stop after context cancellation")
	}
}

func TestAgent_StateTransitions(t *testing.T) {
	// Track state transitions via a channel read during processing
	processed := make(chan struct{}, 1)
	handler := func(ctx ContextSnapshot, task Task) Result {
		processed <- struct{}{}
		return Result{Data: []byte("ok")}
	}

	a := NewAgent("state-agent", handler)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go a.Run(ctx)

	// Initial state
	if a.GetState() != AgentIdle {
		t.Errorf("expected initial state AgentIdle, got %d", a.GetState())
	}

	reply := make(chan Result, 1)
	task := Task{
		ID:      "task-state",
		Type:    "test",
		ReplyTo: reply,
		Timeout: 5 * time.Second,
	}

	a.Inbox <- task

	// Wait for result
	select {
	case <-reply:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out")
	}

	// After completion, state should be Done
	if a.GetState() != AgentDone {
		t.Errorf("expected final state AgentDone, got %d", a.GetState())
	}

	// Handler was invoked (processed signal received)
	select {
	case <-processed:
	default:
		t.Fatal("handler was not invoked")
	}

	a.Stop()
	a.Wait()
}

func TestAgent_Stop(t *testing.T) {
	handler := func(ctx ContextSnapshot, task Task) Result {
		return Result{Data: []byte("ok")}
	}

	a := NewAgent("stop-agent", handler)
	ctx := context.Background()

	go a.Run(ctx)

	// Send a task to wake the agent
	reply := make(chan Result, 1)
	a.Inbox <- Task{ID: "warmup", ReplyTo: reply, Timeout: 5 * time.Second}
	<-reply

	// Now stop
	a.Stop()

	done := make(chan struct{})
	go func() {
		a.Wait()
		close(done)
	}()

	select {
	case <-done:
		// success
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not stop")
	}
}

// Context tests

func TestContext_Snapshot(t *testing.T) {
	c := &Context{
		Project: ProjectState{Name: "test-project", RootDir: "/tmp"},
		Memory:  MemorySnapshot{Entries: map[string]string{"key": "value"}},
		Decisions: []ADR{
			{ID: "001", Title: "Use Go", Status: "accepted"},
		},
	}

	snap := c.Snapshot()

	// Verify snapshot is independent
	if snap.Project.Name != "test-project" {
		t.Errorf("expected project name 'test-project', got %s", snap.Project.Name)
	}
	if snap.Memory.Entries["key"] != "value" {
		t.Errorf("expected memory key=value, got %v", snap.Memory.Entries)
	}
	if len(snap.Decisions) != 1 || snap.Decisions[0].ID != "001" {
		t.Errorf("expected 1 decision with ID 001, got %v", snap.Decisions)
	}

	// Mutating snapshot should not affect original
	snap.Project.Name = "modified"
	snap.Memory.Entries["key"] = "modified"

	if c.Project.Name != "test-project" {
		t.Errorf("original context was mutated")
	}
	if c.Memory.Entries["key"] != "value" {
		t.Errorf("original memory was mutated")
	}
}

func TestContext_Setters(t *testing.T) {
	c := &Context{}

	c.SetProject(ProjectState{Name: "proj"})
	c.SetMemory(MemorySnapshot{Entries: map[string]string{"a": "b"}})
	c.AddDecision(ADR{ID: "1", Title: "Test"})

	snap := c.Snapshot()
	if snap.Project.Name != "proj" {
		t.Errorf("expected project name 'proj', got %s", snap.Project.Name)
	}
	if snap.Memory.Entries["a"] != "b" {
		t.Errorf("expected memory a=b, got %v", snap.Memory.Entries)
	}
	if len(snap.Decisions) != 1 {
		t.Errorf("expected 1 decision, got %d", len(snap.Decisions))
	}
}
