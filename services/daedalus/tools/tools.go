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

// Base provides shared helpers for tools.
type Base struct {
	toolName    string
	description string
	schema      []byte
	timeout     time.Duration
}

func (b Base) Name() string        { return b.toolName }
func (b Base) Description() string { return b.description }
func (b Base) Schema() []byte      { return b.schema }
func (b Base) Timeout() time.Duration { return b.timeout }

// --- ReadFile ---

type readFileArgs struct {
	Path string `json:"path"`
}

var readFileSchema = []byte(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "File path relative to project root"}
  },
  "required": ["path"]
}`)

// ReadFile reads a file's contents.
type ReadFile struct{ Base }

func NewReadFile() *ReadFile {
	return &ReadFile{Base{
		toolName:    "read_file",
		description: "Read the contents of a file at the given path",
		schema:      readFileSchema,
		timeout:     10 * time.Second,
	}}
}

func (t *ReadFile) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a readFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Path == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "path is required"}
	}

	// Prevent path traversal
	if strings.Contains(a.Path, "..") {
		return nil, &ToolError{Code: "forbidden", Message: "path traversal not allowed"}
	}

	data, err := os.ReadFile(a.Path)
	if err != nil {
		return nil, &ToolError{Code: "read_error", Message: err.Error()}
	}

	result, _ := json.Marshal(map[string]string{
		"path":    a.Path,
		"content": string(data),
	})
	return result, nil
}

// --- WriteFile ---

type writeFileArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

var writeFileSchema = []byte(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "File path relative to project root"},
    "content": {"type": "string", "description": "Content to write"}
  },
  "required": ["path", "content"]
}`)

// WriteFile writes content to a file, creating directories as needed.
type WriteFile struct{ Base }

func NewWriteFile() *WriteFile {
	return &WriteFile{Base{
		toolName:    "write_file",
		description: "Write content to a file, creating parent directories if needed",
		schema:      writeFileSchema,
		timeout:     10 * time.Second,
	}}
}

func (t *WriteFile) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a writeFileArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Path == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "path is required"}
	}
	if strings.Contains(a.Path, "..") {
		return nil, &ToolError{Code: "forbidden", Message: "path traversal not allowed"}
	}

	dir := filepath.Dir(a.Path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, &ToolError{Code: "mkdir_error", Message: err.Error()}
	}

	if err := os.WriteFile(a.Path, []byte(a.Content), 0644); err != nil {
		return nil, &ToolError{Code: "write_error", Message: err.Error()}
	}

	result, _ := json.Marshal(map[string]interface{}{
		"path":   a.Path,
		"bytes":  len(a.Content),
		"status": "written",
	})
	return result, nil
}

// --- RunCommand ---

type runCommandArgs struct {
	Command string `json:"command"`
	Dir     string `json:"dir,omitempty"`
}

var runCommandSchema = []byte(`{
  "type": "object",
  "properties": {
    "command": {"type": "string", "description": "Shell command to execute"},
    "dir": {"type": "string", "description": "Working directory (optional)"}
  },
  "required": ["command"]
}`)

// RunCommand executes a shell command.
type RunCommand struct{ Base }

func NewRunCommand() *RunCommand {
	return &RunCommand{Base{
		toolName:    "run_command",
		description: "Execute a shell command and return stdout/stderr",
		schema:      runCommandSchema,
		timeout:     60 * time.Second,
	}}
}

func (t *RunCommand) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a runCommandArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Command == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "command is required"}
	}

	// Block dangerous commands
	dangerous := []string{"rm -rf /", "mkfs", "> /dev/sda", "dd if=", "format c:"}
	for _, d := range dangerous {
		if strings.Contains(a.Command, d) {
			return nil, &ToolError{Code: "forbidden", Message: fmt.Sprintf("dangerous command blocked: %s", d)}
		}
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", a.Command)
	if a.Dir != "" {
		cmd.Dir = a.Dir
	}

	stdout, err := cmd.Output()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
	}

	result, _ := json.Marshal(map[string]interface{}{
		"command":   a.Command,
		"stdout":    string(stdout),
		"exit_code": exitCode,
	})
	return result, nil
}

// ToolError is a typed error for tool execution.
type ToolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}
