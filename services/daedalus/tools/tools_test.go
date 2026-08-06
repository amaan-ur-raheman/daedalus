package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReadFile(t *testing.T) {
	tool := NewReadFile()

	if tool.Name() != "read_file" {
		t.Fatalf("expected read_file, got %s", tool.Name())
	}

	// Create a test file
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("hello world"), 0644)

	args, _ := json.Marshal(map[string]string{"path": path})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]string
	json.Unmarshal(result, &body)
	if body["content"] != "hello world" {
		t.Fatalf("expected hello world, got %s", body["content"])
	}
}

func TestReadFile_NotFound(t *testing.T) {
	tool := NewReadFile()
	args, _ := json.Marshal(map[string]string{"path": "/nonexistent/file.txt"})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReadFile_PathTraversal(t *testing.T) {
	tool := NewReadFile()
	args, _ := json.Marshal(map[string]string{"path": "../etc/passwd"})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestWriteFile(t *testing.T) {
	tool := NewWriteFile()

	if tool.Name() != "write_file" {
		t.Fatalf("expected write_file, got %s", tool.Name())
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "test.txt")

	args, _ := json.Marshal(map[string]string{"path": path, "content": "new file"})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	if body["status"] != "written" {
		t.Fatalf("expected written, got %s", body["status"])
	}

	data, _ := os.ReadFile(path)
	if string(data) != "new file" {
		t.Fatalf("expected new file, got %s", string(data))
	}
}

func TestWriteFile_PathTraversal(t *testing.T) {
	tool := NewWriteFile()
	args, _ := json.Marshal(map[string]string{"path": "../../etc/evil", "content": "bad"})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestRunCommand(t *testing.T) {
	tool := NewRunCommand()

	if tool.Name() != "run_command" {
		t.Fatalf("expected run_command, got %s", tool.Name())
	}

	args, _ := json.Marshal(map[string]string{"command": "echo hello"})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	if body["exit_code"] != float64(0) {
		t.Fatalf("expected exit 0, got %v", body["exit_code"])
	}
	stdout := body["stdout"].(string)
	if stdout != "hello\n" {
		t.Fatalf("expected hello\\n, got %s", stdout)
	}
}

func TestRunCommand_Dangerous(t *testing.T) {
	tool := NewRunCommand()
	args, _ := json.Marshal(map[string]string{"command": "rm -rf /"})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected error for dangerous command")
	}
}

func TestRunCommand_WithDir(t *testing.T) {
	tool := NewRunCommand()
	args, _ := json.Marshal(map[string]string{"command": "pwd", "dir": "/tmp"})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}

	var body map[string]interface{}
	json.Unmarshal(result, &body)
	stdout := body["stdout"].(string)
	if stdout != "/tmp\n" {
		t.Fatalf("expected /tmp\\n, got %s", stdout)
	}
}

func TestToolError(t *testing.T) {
	err := &ToolError{Code: "test", Message: "oops"}
	if err.Error() != "test: oops" {
		t.Fatalf("expected test: oops, got %s", err.Error())
	}
}
