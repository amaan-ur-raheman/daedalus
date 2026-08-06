package tools

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSearchProject(t *testing.T) {
	tool := NewSearchProject()
	if tool.Name() != "search_project" {
		t.Fatalf("expected search_project, got %s", tool.Name())
	}

	// Create test files
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\nfunc Hello() {}"), 0644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("package main\nfunc World() {}"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"query": "func", "path": dir})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	if body["count"].(float64) != 2 {
		t.Fatalf("expected 2 matches, got %v", body["count"])
	}
}

func TestSearchProject_NoMatches(t *testing.T) {
	tool := NewSearchProject()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"query": "nonexistent", "path": dir})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	if body["count"].(float64) != 0 {
		t.Fatalf("expected 0, got %v", body["count"])
	}
}

func TestSearchSymbols(t *testing.T) {
	tool := NewSearchSymbols()
	if tool.Name() != "search_symbols" {
		t.Fatalf("expected search_symbols, got %s", tool.Name())
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() { Hello() }\nfunc Hello() {}"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"symbol": "Hello", "path": dir})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	if body["count"].(float64) != 2 {
		t.Fatalf("expected 2 matches, got %v", body["count"])
	}
}

func TestRunTests(t *testing.T) {
	tool := NewRunTests()
	if tool.Name() != "run_tests" {
		t.Fatalf("expected run_tests, got %s", tool.Name())
	}

	// Just verify the tool creates correctly and schema is valid
	if tool.Schema() == nil {
		t.Fatal("expected schema")
	}
}

func TestExecuteSQL(t *testing.T) {
	tool := NewExecuteSQL()
	if tool.Name() != "execute_sql" {
		t.Fatalf("expected execute_sql, got %s", tool.Name())
	}

	// Create a test SQLite DB
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	cmd := exec.Command("sqlite3", dbPath, "CREATE TABLE t(id INTEGER PRIMARY KEY, name TEXT); INSERT INTO t VALUES (1, 'hello');")
	cmd.Run()

	args, _ := json.Marshal(map[string]interface{}{"dsn": dbPath, "sql": "SELECT * FROM t;"})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	if body["output"] == nil || body["output"] == "" {
		t.Fatal("expected output")
	}
}

func TestExecuteSQL_Dangerous(t *testing.T) {
	tool := NewExecuteSQL()
	args, _ := json.Marshal(map[string]interface{}{"dsn": "test.db", "sql": "DROP TABLE users;"})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected error for dangerous SQL")
	}
}

func TestGitDiff(t *testing.T) {
	tool := NewGitDiff()
	if tool.Name() != "git_diff" {
		t.Fatalf("expected git_diff, got %s", tool.Name())
	}

	// Run in the daedalus repo
	args, _ := json.Marshal(map[string]interface{}{})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	// Should have status and diff fields
	if _, ok := body["status"]; !ok {
		t.Fatal("expected status field")
	}
}

func TestAllTools(t *testing.T) {
	tools := AllTools()
	if len(tools) != 10 {
		t.Fatalf("expected 10 tools, got %d", len(tools))
	}

	names := make(map[string]bool)
	for _, tool := range tools {
		names[tool.Name()] = true
	}

	expected := []string{"read_file", "write_file", "run_command", "search_project",
		"search_symbols", "run_tests", "execute_sql", "docker_run", "git_commit", "git_diff"}
	for _, name := range expected {
		if !names[name] {
			t.Fatalf("missing tool: %s", name)
		}
	}
}
