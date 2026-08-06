# ADR-0002: Agent-to-Agent Communication

**Status:** Accepted
**Date:** 2026-08-06
**Decision:** Agent-to-Agent Communication Design

## Context

Daedalus agents are specialists (Planner, Architect, Frontend Engineer, etc.) that collaborate like a software engineering organization. They need to communicate via Go channels without deadlocks, while sharing project context.

## Decision

### Agent Model

Each agent is a goroutine with:
- An **inbox channel** (`<-chan Task`) for receiving work
- A **stream channel** (`chan<- StreamEvent`) for streaming partial results (tokens, progress)
- A **reply channel** (per-task `chan Result`) for final results

Agents are registered with a Coordinator. Specialists never call each other directly — all communication flows through the Coordinator.

### Task Struct

```go
type Task struct {
    ID      string
    Type    string           // task type identifier
    Payload []byte           // serialized task data
    ReplyTo chan Result       // synchronous result channel
    Stream  chan<- StreamEvent // streaming partial results
    Timeout time.Duration
}
```

Lean by design — specialists fetch additional context from the shared Context object.

### Result

```go
type Result struct {
    TaskID  string
    Data    []byte
    Error   error
    Metadata map[string]string
}
```

### Shared Context

A single `*Context` struct passed by pointer. The Coordinator owns writes; agents read concurrently.

```go
type Context struct {
    mu      sync.RWMutex
    Project ProjectState
    Memory  MemorySnapshot
    Decisions []ADR
    // ... other shared state
}

func (c *Context) Snapshot() ContextSnapshot // immutable copy for a task
```

Agents receive a `ContextSnapshot` (immutable) per task. Only the Coordinator mutates the live Context.

### Coordinator

The Coordinator manages the agent pool and enforces the DAG:

```go
type Coordinator struct {
    agents   map[string]*AgentRef
    inbox    map[string]chan Task
    results  chan Result
    dag      *DAG // dependency graph
}

type AgentRef struct {
    Name    string
    Inbox   chan Task
    Specialization []string // what task types this agent handles
}
```

### DAG Enforcement

The Coordinator maintains a dependency graph. Before dispatching a task, it checks:
1. All dependencies are satisfied (no cycles)
2. The target agent isn't already processing a task (backpressure)
3. A timeout is set on every channel operation

```go
func (c *Coordinator) Dispatch(ctx context.Context, task Task) error {
    if err := c.dag.Validate(task); err != nil {
        return fmt.Errorf("dependency violation: %w", err)
    }
    
    ctx, cancel := context.WithTimeout(ctx, task.Timeout)
    defer cancel()
    
    select {
    case c.inbox[task.Agent] <- task:
        return nil
    case <-ctx.Done():
        return fmt.Errorf("dispatch timeout: %w", ctx.Err())
    }
}
```

### Deadlock Prevention

Two-layer strategy:
1. **DAG enforcement** — no cycles in the dependency graph. Specialists never call each other; all routing goes through the Coordinator.
2. **Timeouts everywhere** — every channel read/write wrapped in `context.WithTimeout`. Deadlock = timeout error, not a hung process.

### Channel Topology

**Hybrid:**
- **Star** for dispatch — Coordinator fans out to per-agent inbox channels
- **Pipeline** within subgraphs — sequential chains (plan → implement → review) where one agent's output feeds the next

```go
// Star dispatch
for _, agent := range coordinator.Agents() {
    go agent.Run(ctx) // each agent reads from its inbox
}

// Pipeline subgraph
func ReviewPipeline(ctx context.Context, planner, implementer, reviewer *Agent) {
    // planner → implementer → reviewer chain
}
```

### Agent Lifecycle

```go
type AgentState int

const (
    AgentIdle AgentState = iota
    AgentProcessing
    AgentStreaming
    AgentError
    AgentDone
)

type Agent struct {
    Name    string
    State   AgentState
    Inbox   chan Task
    Handler func(ctx ContextSnapshot, task Task) Result
}
```

Agents are stateless goroutines. State is tracked by the Coordinator for monitoring, not by the agent itself.

## Consequences

- Lean tasks keep the channel fast; context lives in one place
- DAG + timeouts prevent deadlocks without complex locking
- Coordinator is the single point of orchestration — if it fails, agents stop getting work (acceptable for v0.1)
- Pipeline subgraphs allow sequential workflows without sacrificing the star topology for dispatch
- Agents are replaceable — swap the Handler function to change behavior
