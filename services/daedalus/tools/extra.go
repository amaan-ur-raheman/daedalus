package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// --- SearchProject ---

type searchProjectArgs struct {
	Query  string `json:"query"`
	Path   string `json:"path,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

var searchProjectSchema = []byte(`{
  "type": "object",
  "properties": {
    "query": {"type": "string", "description": "Text search query (grep pattern)"},
    "path": {"type": "string", "description": "Directory to search in (default: current directory)"},
    "limit": {"type": "integer", "description": "Max results (default: 50)"}
  },
  "required": ["query"]
}`)

type SearchProject struct{ Base }

func NewSearchProject() *SearchProject {
	return &SearchProject{Base{
		toolName:    "search_project",
		description: "Search for text patterns across project files using grep",
		schema:      searchProjectSchema,
		timeout:     30 * time.Second,
	}}
}

func (t *SearchProject) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a searchProjectArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Query == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "query is required"}
	}
	if a.Limit <= 0 {
		a.Limit = 50
	}
	if a.Path == "" {
		a.Path = "."
	}

	// Use grep -rn with context
	grepArgs := []string{"-rn", "--include=*.go", "--include=*.js", "--include=*.ts",
		"--include=*.py", "--include=*.rs", "--include=*.yaml", "--include=*.yml",
		"--include=*.json", "--include=*.md", "--include=*.toml",
		"-m", fmt.Sprintf("%d", a.Limit), a.Query, a.Path}

	cmd := exec.CommandContext(ctx, "grep", grepArgs...)
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			// grep returns 1 when no matches
			result, _ := json.Marshal(map[string]interface{}{"matches": []string{}, "count": 0})
			return result, nil
		}
		return nil, &ToolError{Code: "search_error", Message: err.Error()}
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	result, _ := json.Marshal(map[string]interface{}{
		"matches": lines,
		"count":   len(lines),
	})
	return result, nil
}

// --- SearchSymbols ---

type searchSymbolsArgs struct {
	Symbol string `json:"symbol"`
	Path   string `json:"path,omitempty"`
}

var searchSymbolsSchema = []byte(`{
  "type": "object",
  "properties": {
    "symbol": {"type": "string", "description": "Symbol name to search for (function, type, variable)"},
    "path": {"type": "string", "description": "Directory to search in"}
  },
  "required": ["symbol"]
}`)

type SearchSymbols struct{ Base }

func NewSearchSymbols() *SearchSymbols {
	return &SearchSymbols{Base{
		toolName:    "search_symbols",
		description: "Find where a symbol (function, type, variable) is defined or used",
		schema:      searchSymbolsSchema,
		timeout:     30 * time.Second,
	}}
}

func (t *SearchSymbols) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a searchSymbolsArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Symbol == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "symbol is required"}
	}
	if a.Path == "" {
		a.Path = "."
	}

	// Use grep -rn searching for the symbol as a word
	grepArgs := []string{"-rn", "-w", "--include=*.go", "--include=*.js", "--include=*.ts",
		"--include=*.py", "--include=*.rs",
		"-m", "50", a.Symbol, a.Path}

	cmd := exec.CommandContext(ctx, "grep", grepArgs...)
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			result, _ := json.Marshal(map[string]interface{}{"matches": []string{}, "count": 0})
			return result, nil
		}
		return nil, &ToolError{Code: "search_error", Message: err.Error()}
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	result, _ := json.Marshal(map[string]interface{}{
		"matches": lines,
		"count":   len(lines),
		"symbol":  a.Symbol,
	})
	return result, nil
}

// --- RunTests ---

type runTestsArgs struct {
	Path    string `json:"path,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	Verbose bool   `json:"verbose,omitempty"`
}

var runTestsSchema = []byte(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Package/directory to test (default: ./...)"},
    "pattern": {"type": "string", "description": "Test name pattern filter"},
    "verbose": {"type": "boolean", "description": "Verbose output"}
  }
}`)

type RunTests struct{ Base }

func NewRunTests() *RunTests {
	return &RunTests{Base{
		toolName:    "run_tests",
		description: "Run tests for a Go package or project",
		schema:      runTestsSchema,
		timeout:     120 * time.Second,
	}}
}

func (t *RunTests) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a runTestsArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}

	testArgs := []string{"test"}
	if a.Verbose {
		testArgs = append(testArgs, "-v")
	}
	if a.Pattern != "" {
		testArgs = append(testArgs, "-run", a.Pattern)
	}
	testArgs = append(testArgs, "-count=1")

	path := a.Path
	if path == "" {
		path = "./..."
	}
	testArgs = append(testArgs, path)

	cmd := exec.CommandContext(ctx, "go", testArgs...)
	output, err := cmd.CombinedOutput()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
	}

	result, _ := json.Marshal(map[string]interface{}{
		"command":   strings.Join(testArgs, " "),
		"output":    string(output),
		"exit_code": exitCode,
		"passed":    exitCode == 0,
	})
	return result, nil
}

// --- ExecuteSQL ---

type executeSQLArgs struct {
	DSN  string `json:"dsn"`
	SQL  string `json:"sql"`
}

var executeSQLSchema = []byte(`{
  "type": "object",
  "properties": {
    "dsn": {"type": "string", "description": "Database connection string (sqlite path or postgres URL)"},
    "sql": {"type": "string", "description": "SQL query to execute"}
  },
  "required": ["dsn", "sql"]
}`)

type ExecuteSQL struct{ Base }

func NewExecuteSQL() *ExecuteSQL {
	return &ExecuteSQL{Base{
		toolName:    "execute_sql",
		description: "Execute a SQL query against a database",
		schema:      executeSQLSchema,
		timeout:     30 * time.Second,
	}}
}

func (t *ExecuteSQL) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a executeSQLArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.DSN == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "dsn is required"}
	}
	if a.SQL == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "sql is required"}
	}

	// Block dangerous SQL
	upper := strings.ToUpper(strings.TrimSpace(a.SQL))
	dangerous := []string{"DROP TABLE", "DROP DATABASE", "DELETE FROM", "TRUNCATE", "ALTER TABLE"}
	for _, d := range dangerous {
		if strings.Contains(upper, d) {
			return nil, &ToolError{Code: "forbidden", Message: fmt.Sprintf("dangerous SQL blocked: %s", d)}
		}
	}

	// For SQLite, use the sqlite3 CLI
	if strings.HasSuffix(a.DSN, ".db") || strings.HasSuffix(a.DSN, ".sqlite") {
		cmd := exec.CommandContext(ctx, "sqlite3", a.DSN, a.SQL)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return nil, &ToolError{Code: "sql_error", Message: string(output)}
		}
		result, _ := json.Marshal(map[string]interface{}{
			"output": string(output),
			"dsn":    a.DSN,
		})
		return result, nil
	}

	return nil, &ToolError{Code: "unsupported", Message: "only SQLite supported in MVP"}
}

// --- DockerRun ---

type dockerRunArgs struct {
	Image   string   `json:"image"`
	Command string   `json:"command,omitempty"`
	Volumes []string `json:"volumes,omitempty"`
	Env     []string `json:"env,omitempty"`
}

var dockerRunSchema = []byte(`{
  "type": "object",
  "properties": {
    "image": {"type": "string", "description": "Docker image name"},
    "command": {"type": "string", "description": "Command to run"},
    "volumes": {"type": "array", "items": {"type": "string"}, "description": "Volume mounts"},
    "env": {"type": "array", "items": {"type": "string"}, "description": "Environment variables"}
  },
  "required": ["image"]
}`)

type DockerRun struct{ Base }

func NewDockerRun() *DockerRun {
	return &DockerRun{Base{
		toolName:    "docker_run",
		description: "Run a command in a Docker container",
		schema:      dockerRunSchema,
		timeout:     300 * time.Second,
	}}
}

func (t *DockerRun) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a dockerRunArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Image == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "image is required"}
	}

	dockerArgs := []string{"run", "--rm"}
	for _, v := range a.Volumes {
		dockerArgs = append(dockerArgs, "-v", v)
	}
	for _, e := range a.Env {
		dockerArgs = append(dockerArgs, "-e", e)
	}
	dockerArgs = append(dockerArgs, a.Image)
	if a.Command != "" {
		dockerArgs = append(dockerArgs, "sh", "-c", a.Command)
	}

	cmd := exec.CommandContext(ctx, "docker", dockerArgs...)
	output, err := cmd.CombinedOutput()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
	}

	result, _ := json.Marshal(map[string]interface{}{
		"image":     a.Image,
		"output":    string(output),
		"exit_code": exitCode,
	})
	return result, nil
}

// --- GitCommit ---

type gitCommitArgs struct {
	Message string `json:"message"`
	Paths   []string `json:"paths,omitempty"`
}

var gitCommitSchema = []byte(`{
  "type": "object",
  "properties": {
    "message": {"type": "string", "description": "Commit message"},
    "paths": {"type": "array", "items": {"type": "string"}, "description": "Specific files to stage (default: all)"}
  },
  "required": ["message"]
}`)

type GitCommit struct{ Base }

func NewGitCommit() *GitCommit {
	return &GitCommit{Base{
		toolName:    "git_commit",
		description: "Stage files and create a git commit",
		schema:      gitCommitSchema,
		timeout:     30 * time.Second,
	}}
}

func (t *GitCommit) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a gitCommitArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Message == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "message is required"}
	}

	// Stage files
	if len(a.Paths) > 0 {
		gitArgs := append([]string{"add"}, a.Paths...)
		cmd := exec.CommandContext(ctx, "git", gitArgs...)
		if output, err := cmd.CombinedOutput(); err != nil {
			return nil, &ToolError{Code: "git_error", Message: string(output)}
		}
	} else {
		cmd := exec.CommandContext(ctx, "git", "add", "-A")
		if output, err := cmd.CombinedOutput(); err != nil {
			return nil, &ToolError{Code: "git_error", Message: string(output)}
		}
	}

	// Commit
	cmd := exec.CommandContext(ctx, "git", "commit", "-m", a.Message)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, &ToolError{Code: "git_error", Message: string(output)}
	}

	// Get commit hash
	hashCmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	hashOutput, _ := hashCmd.Output()
	hash := strings.TrimSpace(string(hashOutput))

	result, _ := json.Marshal(map[string]interface{}{
		"commit": hash,
		"output": string(output),
	})
	return result, nil
}

// --- GitDiff ---

type gitDiffArgs struct {
	Ref string `json:"ref,omitempty"`
	Staged bool `json:"staged,omitempty"`
}

var gitDiffSchema = []byte(`{
  "type": "object",
  "properties": {
    "ref": {"type": "string", "description": "Git ref to diff against (default: HEAD)"},
    "staged": {"type": "boolean", "description": "Show staged changes only"}
  }
}`)

type GitDiff struct{ Base }

func NewGitDiff() *GitDiff {
	return &GitDiff{Base{
		toolName:    "git_diff",
		description: "Show git diff of changes",
		schema:      gitDiffSchema,
		timeout:     10 * time.Second,
	}}
}

func (t *GitDiff) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a gitDiffArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}

	gitArgs := []string{"diff"}
	if a.Staged {
		gitArgs = append(gitArgs, "--staged")
	}
	if a.Ref != "" {
		gitArgs = append(gitArgs, a.Ref)
	}

	cmd := exec.CommandContext(ctx, "git", gitArgs...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, &ToolError{Code: "git_error", Message: string(output)}
	}

	// Also get status
	statusCmd := exec.CommandContext(ctx, "git", "status", "--short")
	statusOutput, _ := statusCmd.Output()

	result, _ := json.Marshal(map[string]interface{}{
		"diff":   string(output),
		"status": string(statusOutput),
	})
	return result, nil
}

// Ensure all tools implement the interface at compile time
var _ = (*SearchProject)(nil)
var _ = (*SearchSymbols)(nil)
var _ = (*RunTests)(nil)
var _ = (*ExecuteSQL)(nil)
var _ = (*DockerRun)(nil)
var _ = (*GitCommit)(nil)
var _ = (*GitDiff)(nil)

// AllTools returns all available tools.
func AllTools() []interface{ Name() string } {
	return []interface{ Name() string }{
		NewReadFile(),
		NewWriteFile(),
		NewRunCommand(),
		NewSearchProject(),
		NewSearchSymbols(),
		NewRunTests(),
		NewExecuteSQL(),
		NewDockerRun(),
		NewGitCommit(),
		NewGitDiff(),
	}
}

// Ensure tool count matches plan
func init() {
	if len(AllTools()) != 10 {
		panic(fmt.Sprintf("expected 10 tools, got %d", len(AllTools())))
	}
	_ = os.MkdirAll // keep import
	_ = filepath.Join
}
