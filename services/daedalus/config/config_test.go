package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Server.Port != 8377 {
		t.Fatalf("expected port 8377, got %d", cfg.Server.Port)
	}
	if cfg.Server.Host != "127.0.0.1" {
		t.Fatalf("expected host 127.0.0.1, got %s", cfg.Server.Host)
	}
	if cfg.LLM.ProxyURL != "http://127.0.0.1:4000" {
		t.Fatalf("expected proxy URL, got %s", cfg.LLM.ProxyURL)
	}
	if cfg.Database.Path == "" {
		t.Fatal("expected database path")
	}
}

func TestLoad_MissingFile(t *testing.T) {
	cfg, err := Load("/nonexistent/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Should return defaults
	if cfg.Server.Port != 8377 {
		t.Fatalf("expected default port, got %d", cfg.Server.Port)
	}
}

func TestLoad_ValidFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	content := `server:
  host: "0.0.0.0"
  port: 9000
llm:
  proxy_url: "http://llm-proxy:4000"
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Port != 9000 {
		t.Fatalf("expected 9000, got %d", cfg.Server.Port)
	}
	if cfg.Server.Host != "0.0.0.0" {
		t.Fatalf("expected 0.0.0.0, got %s", cfg.Server.Host)
	}
	if cfg.LLM.ProxyURL != "http://llm-proxy:4000" {
		t.Fatalf("expected proxy URL, got %s", cfg.LLM.ProxyURL)
	}
}

func TestAgentModelMap(t *testing.T) {
	cfg := DefaultConfig()
	m := cfg.AgentModelMap()
	if len(m) == 0 {
		t.Fatal("expected models")
	}
	if m["planner"] == "" {
		t.Fatal("expected planner model")
	}
}

func TestSave_Load_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	cfg := DefaultConfig()
	cfg.Server.Port = 1234

	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Server.Port != 1234 {
		t.Fatalf("expected 1234, got %d", loaded.Server.Port)
	}
}
