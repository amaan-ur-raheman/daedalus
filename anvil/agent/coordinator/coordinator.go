package coordinator

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/amaan-ur-raheman/anvil/agent"
)

var (
	ErrCycleDetected    = errors.New("dependency cycle detected")
	ErrAgentNotFound    = errors.New("agent not found for task type")
	ErrDispatchTimeout  = errors.New("dispatch timeout: agent inbox full")
	ErrCollectTimeout   = errors.New("collect timeout: no result received")
	ErrAgentNotRunning  = errors.New("agent is not running")
)

// AgentEntry holds a registered agent and its task type specialization.
type AgentEntry struct {
	Agent  *agent.Agent
	Types  []string // task types this agent handles
}

// Coordinator manages a pool of agents and dispatches tasks.
type Coordinator struct {
	mu     sync.RWMutex
	agents map[string]*AgentEntry // agent name → entry
	results chan agent.Result

	// DAG edges: task type → depends-on task types
	dag map[string][]string
}

// New creates a Coordinator with a results channel of the given buffer size.
func New(resultsBufferSize int) *Coordinator {
	return &Coordinator{
		agents:  make(map[string]*AgentEntry),
		results: make(chan agent.Result, resultsBufferSize),
		dag:     make(map[string][]string),
	}
}

// Register adds an agent to the pool with the task types it handles.
func (c *Coordinator) Register(a *agent.Agent, taskTypes ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agents[a.Name] = &AgentEntry{Agent: a, Types: taskTypes}
}

// Unregister removes an agent from the pool.
func (c *Coordinator) Unregister(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.agents, name)
}

// AddDependency declares that taskType depends on dependencyType.
// Returns ErrCycleDetected if adding this edge would create a cycle.
func (c *Coordinator) AddDependency(taskType, dependencyType string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.dag[taskType] = append(c.dag[taskType], dependencyType)

	if c.hasCycle() {
		// remove the edge
		edges := c.dag[taskType]
		c.dag[taskType] = edges[:len(edges)-1]
		if len(c.dag[taskType]) == 0 {
			delete(c.dag, taskType)
		}
		return ErrCycleDetected
	}
	return nil
}

// hasCycle detects cycles using DFS. Must be called with c.mu held.
func (c *Coordinator) hasCycle() bool {
	const (
		white = 0 // unvisited
		gray  = 1 // in progress
		black = 2 // done
	)

	color := make(map[string]int)
	for node := range c.dag {
		color[node] = white
	}

	var dfs func(string) bool
	dfs = func(node string) bool {
		color[node] = gray
		for _, dep := range c.dag[node] {
			if color[dep] == gray {
				return true
			}
			if color[dep] == white {
				if dfs(dep) {
					return true
				}
			}
		}
		color[node] = black
		return false
	}

	for node := range c.dag {
		if color[node] == white {
			if dfs(node) {
				return true
			}
		}
	}
	return false
}

// Dispatch sends a task to the appropriate agent's inbox.
// The task's ReplyTo channel is set automatically to receive the result.
// A goroutine bridges ReplyTo to the shared results channel.
func (c *Coordinator) Dispatch(ctx context.Context, task agent.Task) error {
	c.mu.RLock()
	defer c.mu.RUnlock()

	// find agent for this task type
	var entry *AgentEntry
	for _, e := range c.agents {
		for _, t := range e.Types {
			if t == task.Type {
				entry = e
				break
			}
		}
		if entry != nil {
			break
		}
	}

	if entry == nil {
		return fmt.Errorf("%w: %s", ErrAgentNotFound, task.Type)
	}

	// fail fast on cancelled context
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	// ensure ReplyTo channel exists
	if task.ReplyTo == nil {
		task.ReplyTo = make(chan agent.Result, 1)
	}

	// bridge ReplyTo → shared results channel
	replyTo := task.ReplyTo
	go func() {
		select {
		case result := <-replyTo:
			c.results <- result
		case <-ctx.Done():
		}
	}()

	// dispatch with context timeout
	select {
	case entry.Agent.Inbox <- task:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Collect waits for a result matching taskID, or returns timeout/error.
func (c *Coordinator) Collect(ctx context.Context, taskID string) (agent.Result, error) {
	for {
		select {
		case result := <-c.results:
			if result.TaskID == taskID {
				return result, nil
			}
			// not ours, put it back and keep looking
			// (simplified: in production you'd use a map of pending tasks)
			continue
		case <-ctx.Done():
			return agent.Result{}, fmt.Errorf("%w: %s", ErrCollectTimeout, ctx.Err())
		}
	}
}

// Results returns the shared results channel for external consumers.
func (c *Coordinator) Results() <-chan agent.Result {
	return c.results
}

// AgentStates returns the current state of all registered agents.
func (c *Coordinator) AgentStates() map[string]agent.AgentState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	states := make(map[string]agent.AgentState, len(c.agents))
	for name, entry := range c.agents {
		states[name] = entry.Agent.GetState()
	}
	return states
}

// GetAgent returns the agent entry by name, or nil if not found.
func (c *Coordinator) GetAgent(name string) *AgentEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.agents[name]
}

// Agents returns all registered agent names.
func (c *Coordinator) Agents() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	names := make([]string, 0, len(c.agents))
	for name := range c.agents {
		names = append(names, name)
	}
	return names
}
