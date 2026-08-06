package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

// Task represents a unit of work submitted by the user.
type Task struct {
	ID        string         `db:"id" json:"id"`
	Goal      string         `db:"goal" json:"goal"`
	Status    string         `db:"status" json:"status"` // pending, planning, running, done, failed, cancelled
	Result    sql.NullString `db:"result" json:"result,omitempty"`
	Error     sql.NullString `db:"error" json:"error,omitempty"`
	AgentName sql.NullString `db:"agent_name" json:"agent_name,omitempty"`
	CreatedAt time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt time.Time      `db:"updated_at" json:"updated_at"`
}

// AgentRecord tracks agent state across tasks.
type AgentRecord struct {
	Name      string    `db:"name" json:"name"`
	State     string    `db:"state" json:"state"` // idle, processing, streaming, error, done
	TaskCount int       `db:"task_count" json:"task_count"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}

// Event represents a streaming event for a task.
type Event struct {
	ID        int64     `db:"id" json:"id"`
	TaskID    string    `db:"task_id" json:"task_id"`
	Type      string    `db:"type" json:"type"` // token, tool_call, tool_result, error, done
	Payload   []byte    `db:"payload" json:"payload"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// Store is the SQLite storage layer.
type Store struct {
	db *sqlx.DB
}

// Open opens or creates a SQLite database at the given path.
func Open(path string) (*Store, error) {
	db, err := sqlx.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB returns the underlying sqlx.DB for advanced queries.
func (s *Store) DB() *sqlx.DB {
	return s.db
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS tasks (
		id TEXT PRIMARY KEY,
		goal TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		result TEXT,
		error TEXT,
		agent_name TEXT,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS agents (
		name TEXT PRIMARY KEY,
		state TEXT NOT NULL DEFAULT 'idle',
		task_count INTEGER NOT NULL DEFAULT 0,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id TEXT NOT NULL REFERENCES tasks(id),
		type TEXT NOT NULL,
		payload BLOB,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_events_task_id ON events(task_id);
	CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status);
	`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}

	// Recover stale tasks from previous crash
	return s.RecoverStaleTasks()
}

// --- Tasks ---

// CreateTask inserts a new task.
func (s *Store) CreateTask(id, goal string) (*Task, error) {
	now := time.Now()
	_, err := s.db.Exec(
		`INSERT INTO tasks (id, goal, status, created_at, updated_at) VALUES (?, ?, 'pending', ?, ?)`,
		id, goal, now, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetTask(id)
}

// GetTask retrieves a task by ID.
func (s *Store) GetTask(id string) (*Task, error) {
	var t Task
	err := s.db.Get(&t, `SELECT * FROM tasks WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// UpdateTaskStatus updates task status and timestamp.
func (s *Store) UpdateTaskStatus(id, status string) error {
	_, err := s.db.Exec(
		`UPDATE tasks SET status = ?, updated_at = ? WHERE id = ?`,
		status, time.Now(), id,
	)
	return err
}

// UpdateTaskResult updates task result and sets status to done.
func (s *Store) UpdateTaskResult(id, result string) error {
	_, err := s.db.Exec(
		`UPDATE tasks SET status = 'done', result = ?, updated_at = ? WHERE id = ?`,
		result, time.Now(), id,
	)
	return err
}

// UpdateTaskError updates task error and sets status to failed.
func (s *Store) UpdateTaskError(id, errMsg string) error {
	_, err := s.db.Exec(
		`UPDATE tasks SET status = 'failed', error = ?, updated_at = ? WHERE id = ?`,
		errMsg, time.Now(), id,
	)
	return err
}

// ListTasks returns tasks, most recent first.
func (s *Store) ListTasks(limit int) ([]Task, error) {
	var tasks []Task
	err := s.db.Select(&tasks, `SELECT * FROM tasks ORDER BY created_at DESC LIMIT ?`, limit)
	return tasks, err
}

// RecoverStaleTasks resets tasks stuck in running/planning state.
func (s *Store) RecoverStaleTasks() error {
	_, err := s.db.Exec(
		`UPDATE tasks SET status = 'failed', error = 'server restarted', updated_at = ?
		WHERE status IN ('running', 'planning')`,
		time.Now(),
	)
	if err != nil {
		return err
	}

	// Reset all agents to idle
	_, err = s.db.Exec(`UPDATE agents SET state = 'idle', updated_at = ?`, time.Now())
	return err
}

// --- Agents ---

// UpsertAgent creates or updates an agent record.
func (s *Store) UpsertAgent(name, state string) error {
	now := time.Now()
	_, err := s.db.Exec(`
		INSERT INTO agents (name, state, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET state = excluded.state, updated_at = excluded.updated_at
	`, name, state, now)
	return err
}

// GetAgent retrieves an agent by name.
func (s *Store) GetAgent(name string) (*AgentRecord, error) {
	var a AgentRecord
	err := s.db.Get(&a, `SELECT * FROM agents WHERE name = ?`, name)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// ListAgents returns all agents.
func (s *Store) ListAgents() ([]AgentRecord, error) {
	var agents []AgentRecord
	err := s.db.Select(&agents, `SELECT * FROM agents ORDER BY name`)
	return agents, err
}

// UpdateAgentState updates an agent's state.
func (s *Store) UpdateAgentState(name, state string) error {
	now := time.Now()
	_, err := s.db.Exec(
		`INSERT INTO agents (name, state, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET state = excluded.state, updated_at = excluded.updated_at`,
		name, state, now,
	)
	return err
}

// --- Events ---

// AddEvent inserts a streaming event.
func (s *Store) AddEvent(taskID, eventType string, payload interface{}) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO events (task_id, type, payload, created_at) VALUES (?, ?, ?, ?)`,
		taskID, eventType, data, time.Now(),
	)
	return err
}

// GetEvents returns all events for a task.
func (s *Store) GetEvents(taskID string) ([]Event, error) {
	var events []Event
	err := s.db.Select(&events, `SELECT * FROM events WHERE task_id = ? ORDER BY id`, taskID)
	return events, err
}
