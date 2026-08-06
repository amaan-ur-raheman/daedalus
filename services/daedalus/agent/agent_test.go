package agent

import (
	"testing"
)

func TestRoster(t *testing.T) {
	agents := Roster()
	if len(agents) != 10 {
		t.Fatalf("expected 10 agents, got %d", len(agents))
	}
}

func TestGetAgent(t *testing.T) {
	a, err := GetAgent("planner")
	if err != nil {
		t.Fatal(err)
	}
	if a.Role != RoleOrchestrator {
		t.Fatalf("expected orchestrator, got %s", a.Role)
	}
}

func TestGetAgent_NotFound(t *testing.T) {
	_, err := GetAgent("nonexistent")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestCanUseTool(t *testing.T) {
	tests := []struct {
		agent string
		tool  string
		want  bool
	}{
		{"backend_engineer", "read_file", true},
		{"backend_engineer", "write_file", true},
		{"backend_engineer", "run_tests", false},
		{"testing_engineer", "run_tests", true},
		{"testing_engineer", "execute_sql", false},
		{"planner", "read_file", false},
		{"architect", "search_project", true},
		{"architect", "write_file", false},
		{"documentation_engineer", "write_file", true},
		{"deployment_engineer", "docker_run", true},
	}

	for _, tt := range tests {
		got := CanUseTool(tt.agent, tt.tool)
		if got != tt.want {
			t.Errorf("CanUseTool(%q, %q) = %v, want %v", tt.agent, tt.tool, got, tt.want)
		}
	}
}

func TestValidatePlan_Good(t *testing.T) {
	plan := &Plan{
		Steps: []PlanStep{
			{ID: "design", Agent: "architect", Description: "design system"},
			{ID: "build", Agent: "backend_engineer", Description: "build API", DependsOn: []string{"design"}},
		},
	}
	if err := ValidatePlan(plan); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePlan_Empty(t *testing.T) {
	plan := &Plan{Steps: []PlanStep{}}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("expected error for empty plan")
	}
}

func TestValidatePlan_BadAgent(t *testing.T) {
	plan := &Plan{
		Steps: []PlanStep{
			{ID: "x", Agent: "fake_agent", Description: "do stuff"},
		},
	}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("expected error for bad agent")
	}
}

func TestValidatePlan_BadDependency(t *testing.T) {
	plan := &Plan{
		Steps: []PlanStep{
			{ID: "a", Agent: "architect", Description: "design"},
			{ID: "b", Agent: "backend_engineer", Description: "build", DependsOn: []string{"nonexistent"}},
		},
	}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("expected error for bad dependency")
	}
}

func TestValidatePlan_DuplicateID(t *testing.T) {
	plan := &Plan{
		Steps: []PlanStep{
			{ID: "a", Agent: "architect", Description: "design"},
			{ID: "a", Agent: "backend_engineer", Description: "build"},
		},
	}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("expected error for duplicate ID")
	}
}
