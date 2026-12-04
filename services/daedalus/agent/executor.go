package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	anvilllm "github.com/amaan-ur-raheman/anvil/llm"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/memory"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/store"
)

// recallLimit is how many past memories are added to each step's prompt.
const recallLimit = 3

// EventPublisher is called by the executor to publish events.
type EventPublisher func(taskID, eventType string, payload interface{})

// Executor runs a plan by dispatching steps to agents.
type Executor struct {
	store    *store.Store
	llm      anvilllm.Provider
	model    string
	publish  EventPublisher
	logger   *slog.Logger
	cancel   map[string]context.CancelFunc
	mu       sync.RWMutex
	memory   *memory.Store // optional; nil disables recall and remember
}

// WithMemory lets steps recall relevant results from earlier tasks and stores
// each step's output for future tasks.
func (e *Executor) WithMemory(m *memory.Store) *Executor {
	e.memory = m
	return e
}

// recall returns up to recallLimit memories relevant to query from other tasks.
func (e *Executor) recall(taskID, query string) []memory.Entry {
	if e.memory == nil {
		return nil
	}
	// Over-fetch: this task's own steps are already in the prompt as "Previous work".
	hits, err := e.memory.Search(query, recallLimit*4)
	if err != nil {
		e.logger.Warn("memory recall failed", "task_id", taskID, "error", err)
		return nil
	}
	var out []memory.Entry
	for _, h := range hits {
		if h.TaskID.Valid && h.TaskID.String == taskID {
			continue
		}
		if out = append(out, h); len(out) == recallLimit {
			break
		}
	}
	return out
}

// NewExecutor creates an Executor.
func NewExecutor(
	st *store.Store,
	llm anvilllm.Provider,
	model string,
	publish EventPublisher,
	logger *slog.Logger,
) *Executor {
	return &Executor{
		store:   st,
		llm:     llm,
		model:   model,
		publish: publish,
		logger:  logger,
		cancel:  make(map[string]context.CancelFunc),
	}
}

// Run executes a task: decomposes goal into plan, runs each step.
func (e *Executor) Run(ctx context.Context, taskID string) error {
	ctx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.cancel[taskID] = cancel
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.cancel, taskID)
		e.mu.Unlock()
	}()
	task, err := e.store.GetTask(taskID)
	if err != nil {
		return fmt.Errorf("get task: %w", err)
	}

	// Mark as planning
	e.store.UpdateTaskStatus(taskID, "planning")
	e.publish(taskID, "status", map[string]string{"status": "planning"})

	// Create planner and decompose
	planner := NewPlanner(e.llm, e.model, e.logger)
	plan, err := planner.Plan(ctx, task.Goal)
	if err != nil {
		e.store.UpdateTaskError(taskID, fmt.Sprintf("planning failed: %v", err))
		e.publish(taskID, "error", map[string]string{"error": err.Error()})
		return fmt.Errorf("plan failed: %w", err)
	}

	// Validate plan
	if err := ValidatePlan(plan); err != nil {
		e.store.UpdateTaskError(taskID, fmt.Sprintf("invalid plan: %v", err))
		return fmt.Errorf("invalid plan: %w", err)
	}

	// Store plan
	planJSON, _ := json.Marshal(plan)
	e.publish(taskID, "plan", json.RawMessage(planJSON))

	// Mark as running
	e.store.UpdateTaskStatus(taskID, "running")
	e.publish(taskID, "status", map[string]string{"status": "running"})

	// Execute steps sequentially (parallel in v0.2)
	completed := make(map[string]bool)
	stepOutputs := make(map[string]string)

	for {
		// Find next step whose dependencies are all completed
		var next *PlanStep
		for i := range plan.Steps {
			s := &plan.Steps[i]
			if completed[s.ID] {
				continue
			}
			allDepsDone := true
			for _, dep := range s.DependsOn {
				if !completed[dep] {
					allDepsDone = false
					break
				}
			}
			if allDepsDone {
				next = s
				break
			}
		}

		if next == nil {
			break // all done
		}

		e.store.UpdateAgentState(next.Agent, "processing")
		e.publish(taskID, "step_start", map[string]string{
			"step":        next.ID,
			"agent":       next.Agent,
			"description": next.Description,
		})

		// Build prompt with context from previous steps
		prompt := fmt.Sprintf("You are %s. Task: %s", next.Agent, next.Description)
		if len(stepOutputs) > 0 {
			prompt += "\n\nPrevious work:\n"
			for id, out := range stepOutputs {
				prompt += fmt.Sprintf("\n[%s]\n%s\n", id, out)
			}
		}
		if mems := e.recall(taskID, next.Description); len(mems) > 0 {
			prompt += "\n\nRelevant memory from earlier tasks:\n"
			for _, m := range mems {
				prompt += fmt.Sprintf("\n[%s] %s\n", m.Key, m.Value)
			}
			e.publish(taskID, "memory_recall", map[string]int{"count": len(mems)})
		}

		// Call LLM
		resp, err := e.llm.Complete(ctx, anvilllm.CompletionRequest{
			Messages: []anvilllm.Message{
				{Role: "user", Content: prompt},
			},
			Config: anvilllm.Config{
				Model:       e.model,
				Temperature: 0.3,
				MaxTokens:   2048,
			},
		})
		if err != nil {
			e.store.UpdateTaskError(taskID, fmt.Sprintf("step %s failed: %v", next.ID, err))
			e.store.UpdateAgentState(next.Agent, "error")
			return fmt.Errorf("step %s failed: %w", next.ID, err)
		}

		// Extract response
		output := ""
		switch c := resp.Message.Content.(type) {
		case string:
			output = c
		case []anvilllm.ContentBlock:
			for _, b := range c {
				if b.Type == "text" {
					output += b.Text
				}
			}
		}

		stepOutputs[next.ID] = output
		completed[next.ID] = true
		if e.memory != nil {
			// A memory write failure should not fail the task.
			if _, err := e.memory.Add("session", next.Description, output, &taskID); err != nil {
				e.logger.Warn("memory remember failed", "task_id", taskID, "error", err)
			}
		}

		e.publish(taskID, "step_done", map[string]string{
			"step":  next.ID,
			"agent": next.Agent,
			"output": output,
		})
		e.store.UpdateAgentState(next.Agent, "idle")
	}

	// Mark done
	e.store.UpdateTaskStatus(taskID, "done")
	e.publish(taskID, "status", map[string]string{"status": "done"})

	e.logger.Info("task completed", "task_id", taskID, "steps", len(plan.Steps))
	return nil
}

// Cancel cancels a running task.
func (e *Executor) Cancel(taskID string) bool {
	e.mu.RLock()
	cancel, ok := e.cancel[taskID]
	e.mu.RUnlock()
	if ok {
		cancel()
		return true
	}
	return false
}
