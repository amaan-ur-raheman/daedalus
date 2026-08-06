package agent

import (
	"encoding/json"
	"fmt"
	"time"
)

// Role represents an agent's role in the system.
type Role string

const (
	RoleOrchestrator Role = "orchestrator"
	RoleDesigner     Role = "designer"
	RoleImplementer  Role = "implementer"
	RoleSpecialist   Role = "specialist"
	RoleReviewer     Role = "reviewer"
	RoleValidator    Role = "validator"
	RoleWriter       Role = "writer"
	RoleOperator     Role = "operator"
	RoleObserver     Role = "observer"
)

// Agent defines an agent's identity and capabilities.
type Agent struct {
	Name  string `json:"name"`
	Role  Role   `json:"role"`
	Tools []string `json:"tools"`
}

// PlannerInput is what the Planner receives.
type PlannerInput struct {
	Goal string `json:"goal"`
}

// PlanStep is a single step in the execution plan.
type PlanStep struct {
	ID          string   `json:"id"`
	Agent       string   `json:"agent"`
	Description string   `json:"description"`
	DependsOn   []string `json:"depends_on,omitempty"`
}

// Plan is the output of the Planner.
type Plan struct {
	Steps []PlanStep `json:"steps"`
}

// StepResult is the result of executing a plan step.
type StepResult struct {
	StepID  string          `json:"step_id"`
	Status  string          `json:"status"` // running, done, failed
	Output  json.RawMessage `json:"output,omitempty"`
	Error   string          `json:"error,omitempty"`
	StartedAt time.Time     `json:"started_at"`
	EndedAt   *time.Time    `json:"ended_at,omitempty"`
}

// Roster returns the full agent roster.
func Roster() []Agent {
	return []Agent{
		{Name: "planner", Role: RoleOrchestrator, Tools: nil},
		{Name: "architect", Role: RoleDesigner, Tools: []string{"read_file", "search_project", "search_symbols"}},
		{Name: "frontend_engineer", Role: RoleImplementer, Tools: []string{"read_file", "write_file", "search_project", "run_command"}},
		{Name: "backend_engineer", Role: RoleImplementer, Tools: []string{"read_file", "write_file", "search_project", "search_symbols", "run_command"}},
		{Name: "database_engineer", Role: RoleSpecialist, Tools: []string{"read_file", "write_file", "execute_sql", "run_command"}},
		{Name: "security_engineer", Role: RoleReviewer, Tools: []string{"read_file", "search_project", "search_symbols"}},
		{Name: "testing_engineer", Role: RoleValidator, Tools: []string{"read_file", "write_file", "run_command", "run_tests"}},
		{Name: "documentation_engineer", Role: RoleWriter, Tools: []string{"read_file", "write_file"}},
		{Name: "deployment_engineer", Role: RoleOperator, Tools: []string{"read_file", "write_file", "run_command", "docker_run"}},
		{Name: "monitoring_engineer", Role: RoleObserver, Tools: []string{"read_file", "write_file", "run_command"}},
	}
}

// GetAgent returns an agent by name.
func GetAgent(name string) (*Agent, error) {
	for _, a := range Roster() {
		if a.Name == name {
			return &a, nil
		}
	}
	return nil, fmt.Errorf("unknown agent: %s", name)
}

// CanUseTool checks if an agent is allowed to use a tool.
func CanUseTool(agentName, toolName string) bool {
	a, err := GetAgent(agentName)
	if err != nil {
		return false
	}
	if a.Tools == nil {
		return false // planner has no tools
	}
	for _, t := range a.Tools {
		if t == toolName {
			return true
		}
	}
	return false
}
