package agent

import (
	"context"
	"sync"
	"time"

	"github.com/amaan-ur-raheman/anvil/llm"
)

// AgentState represents the current state of an agent.
type AgentState int

const (
	AgentIdle       AgentState = iota
	AgentProcessing            // agent is processing a task
	AgentStreaming             // agent is streaming partial results
	AgentError                 // agent encountered an error
	AgentDone                  // agent completed the current task
)

// Task is a unit of work sent to an agent.
type Task struct {
	ID      string
	Type    string            // task type identifier
	Payload []byte            // serialized task data
	ReplyTo chan Result        // synchronous result channel
	Stream  chan<- llm.StreamEvent // streaming partial results
	Timeout time.Duration
}

// Result is the outcome of a task processed by an agent.
type Result struct {
	TaskID   string
	Data     []byte
	Error    error
	Metadata map[string]string
}

// Handler processes a task and returns a result. It receives a snapshot of the
// shared context and may stream events via the Stream channel on the Task.
type Handler func(ctx ContextSnapshot, task Task) Result

// Agent is a goroutine that processes tasks from its inbox channel.
type Agent struct {
	Name    string
	State   AgentState
	Inbox   chan Task
	Handler Handler

	mu      sync.RWMutex
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

// NewAgent creates a new agent with the given name and handler. The inbox
// channel is created with a buffer of 1.
func NewAgent(name string, handler Handler) *Agent {
	return &Agent{
		Name:    name,
		State:   AgentIdle,
		Inbox:   make(chan Task, 1),
		Handler: handler,
		stopCh:  make(chan struct{}),
	}
}

// Run starts the agent goroutine. It reads tasks from Inbox, executes the
// handler, and sends results back via ReplyTo. The goroutine exits when ctx
// is cancelled.
func (a *Agent) Run(ctx context.Context) {
	a.wg.Add(1)
	defer a.wg.Done()

	for {
		select {
		case <-ctx.Done():
			a.setState(AgentDone)
			return
		case <-a.stopCh:
			a.setState(AgentDone)
			return
		case task := <-a.Inbox:
			a.processTask(ctx, task)
		}
	}
}

// Stop signals the agent to stop after processing its current task.
func (a *Agent) Stop() {
	select {
	case <-a.stopCh:
		// already closed
	default:
		close(a.stopCh)
	}
}

// Wait blocks until the agent goroutine exits.
func (a *Agent) Wait() {
	a.wg.Wait()
}

// GetState returns the current agent state (thread-safe).
func (a *Agent) GetState() AgentState {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.State
}

func (a *Agent) processTask(ctx context.Context, task Task) {
	a.setState(AgentProcessing)

	// Apply task timeout if set
	if task.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, task.Timeout)
		defer cancel()
	}

	// Build a context snapshot for the handler
	snap := ContextSnapshot{}

	// Execute the handler
	result := a.Handler(snap, task)
	result.TaskID = task.ID

	// Send result back
	if task.ReplyTo != nil {
		select {
		case task.ReplyTo <- result:
		case <-ctx.Done():
		}
	}

	if result.Error != nil {
		a.setState(AgentError)
	} else {
		a.setState(AgentDone)
	}
}

func (a *Agent) setState(state AgentState) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.State = state
}
