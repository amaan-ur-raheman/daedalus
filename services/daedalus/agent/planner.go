package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	anvilllm "github.com/amaan-ur-raheman/anvil/llm"
)

const plannerSystemPrompt = `You are the Planner agent in Daedalus, an autonomous engineering platform.

Your job: receive a user's goal and decompose it into a concrete execution plan.

Each step in the plan must specify:
- Which agent should execute it (use only these names: architect, backend_engineer, frontend_engineer, database_engineer, security_engineer, testing_engineer, documentation_engineer, deployment_engineer, monitoring_engineer)
- What that agent should do (clear, specific description)
- What steps it depends on (by step ID)

Rules:
- Start with architect for system design
- Engineers work in parallel when possible
- Testing comes after implementation
- Documentation comes after testing
- Security review can run alongside testing
- Keep the plan minimal — don't add steps that aren't needed
- Use simple step IDs like "design", "implement-backend", "test", "docs"

Respond with ONLY a JSON object in this exact format:
{
  "steps": [
    {"id": "design", "agent": "architect", "description": "...", "depends_on": []},
    {"id": "implement", "agent": "backend_engineer", "description": "...", "depends_on": ["design"]},
    ...
  ]
}`

// Planner uses an LLM to decompose goals into execution plans.
type Planner struct {
	llm    anvilllm.Provider
	model  string
	logger *slog.Logger
}

// NewPlanner creates a Planner with the given LLM provider.
func NewPlanner(llm anvilllm.Provider, model string, logger *slog.Logger) *Planner {
	return &Planner{llm: llm, model: model, logger: logger}
}

// Plan decomposes a user goal into an execution plan.
func (p *Planner) Plan(ctx context.Context, goal string) (*Plan, error) {
	messages := []anvilllm.Message{
		{Role: "system", Content: plannerSystemPrompt},
		{Role: "user", Content: goal},
	}

	resp, err := p.llm.Complete(ctx, anvilllm.CompletionRequest{
		Messages: messages,
		Config: anvilllm.Config{
			Model:       p.model,
			Temperature: 0.3,
			MaxTokens:   2048,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("LLM complete failed: %w", err)
	}

	// Extract content as string
	content := ""
	switch c := resp.Message.Content.(type) {
	case string:
		content = c
	case []anvilllm.ContentBlock:
		for _, b := range c {
			if b.Type == "text" {
				content += b.Text
			}
		}
	}

	// Parse JSON from response
	var plan Plan
	if err := json.Unmarshal([]byte(content), &plan); err != nil {
		// Try to find JSON in the response
		start := -1
		for i, ch := range content {
			if ch == '{' {
				start = i
				break
			}
		}
		if start >= 0 {
			if err := json.Unmarshal([]byte(content[start:]), &plan); err != nil {
				return nil, fmt.Errorf("failed to parse plan JSON: %w (content: %s)", err, content)
			}
		} else {
			return nil, fmt.Errorf("no JSON found in response: %s", content)
		}
	}

	if len(plan.Steps) == 0 {
		return nil, fmt.Errorf("plan has no steps")
	}

	p.logger.Info("plan created", "steps", len(plan.Steps), "goal", goal)
	return &plan, nil
}

// ValidatePlan checks a plan for common issues.
func ValidatePlan(plan *Plan) error {
	if len(plan.Steps) == 0 {
		return fmt.Errorf("plan has no steps")
	}

	// Check all agents are valid
	validAgents := make(map[string]bool)
	for _, a := range Roster() {
		validAgents[a.Name] = true
	}

	stepIDs := make(map[string]bool)
	for _, s := range plan.Steps {
		if s.ID == "" {
			return fmt.Errorf("step has no ID")
		}
		if stepIDs[s.ID] {
			return fmt.Errorf("duplicate step ID: %s", s.ID)
		}
		stepIDs[s.ID] = true

		if !validAgents[s.Agent] {
			return fmt.Errorf("step %q references unknown agent %q", s.ID, s.Agent)
		}
	}

	// Check dependencies reference valid steps
	for _, s := range plan.Steps {
		for _, dep := range s.DependsOn {
			if !stepIDs[dep] {
				return fmt.Errorf("step %q depends on unknown step %q", s.ID, dep)
			}
		}
	}

	return nil
}
