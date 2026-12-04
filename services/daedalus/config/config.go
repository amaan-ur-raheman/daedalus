package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Config is the top-level Daedalus configuration.
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	LLM      LLMConfig      `yaml:"llm"`
	Database DatabaseConfig `yaml:"database"`
	Agents   AgentsConfig   `yaml:"agents"`
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Host   string `yaml:"host"`
	Port   int    `yaml:"port"`
	APIKey string `yaml:"api_key,omitempty"`
}

// LLMConfig holds LLM provider settings.
type LLMConfig struct {
	ProxyURL string         `yaml:"proxy_url"`
	APIKey   string         `yaml:"api_key,omitempty"` // prefer env var
	Models   map[string]string `yaml:"models"` // agent name → model ID
}

// DatabaseConfig holds database settings.
type DatabaseConfig struct {
	Path string `yaml:"path"` // SQLite file path
}

// AgentsConfig holds agent-specific settings.
type AgentsConfig struct {
	MaxConcurrent int            `yaml:"max_concurrent"`
	Timeout       string         `yaml:"timeout"` // duration string
	Tools         ToolsConfig    `yaml:"tools"`
}

// ToolsConfig holds tool permissions.
type ToolsConfig struct {
	Allowed []string `yaml:"allowed"` // tool names allowed globally
	Sandbox bool     `yaml:"sandbox"` // run commands in Docker
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Host: "127.0.0.1",
			Port: 8377,
		},
		LLM: LLMConfig{
			ProxyURL: "http://127.0.0.1:4000",
			Models: map[string]string{
				"planner":    "claude-sonnet-4-20250514",
				"architect":  "claude-sonnet-4-20250514",
				"coder":      "gpt-4o",
				"tester":     "gpt-4o",
				"reviewer":   "claude-sonnet-4-20250514",
				"embedding":  "text-embedding-3-small", // memory search; empty = offline hashed vectors
			},
		},
		Database: DatabaseConfig{
			Path: filepath.Join(defaultDataDir(), "daedalus.db"),
		},
		Agents: AgentsConfig{
			MaxConcurrent: 5,
			Timeout:       "5m",
			Tools: ToolsConfig{
				Allowed: []string{
					"read_file", "write_file", "search_project",
					"search_symbols", "run_command", "run_tests",
					"execute_sql", "docker_run", "git_commit", "git_diff",
				},
				Sandbox: false,
			},
		},
	}
}

// Load reads a YAML config file, falling back to defaults.
func Load(path string) (*Config, error) {
	cfg := DefaultConfig()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, applyEnv(cfg) // use defaults
		}
		return nil, err
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	return cfg, applyEnv(cfg)
}

// applyEnv lets environment variables override the file and defaults,
// which is how the Docker image configures itself.
func applyEnv(cfg *Config) error {
	if v := os.Getenv("DAEDALUS_HOST"); v != "" {
		cfg.Server.Host = v
	}
	if v := os.Getenv("DAEDALUS_PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("DAEDALUS_PORT: %w", err)
		}
		cfg.Server.Port = port
	}
	if v := os.Getenv("DAEDALUS_API_KEY"); v != "" {
		cfg.Server.APIKey = v
	}
	if v := os.Getenv("DAEDALUS_DB_PATH"); v != "" {
		cfg.Database.Path = v
	}
	if v, ok := os.LookupEnv("DAEDALUS_LLM_PROXY_URL"); ok { // empty = no proxy
		cfg.LLM.ProxyURL = v
	}
	return nil
}

// Save writes the config to a YAML file.
func Save(path string, cfg *Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// AgentModelMap returns the agent→model mapping.
func (c *Config) AgentModelMap() map[string]string {
	return c.LLM.Models
}

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".daedalus"
	}
	return filepath.Join(home, ".daedalus")
}
