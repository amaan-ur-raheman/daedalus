package memory

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/jmoiron/sqlx"
)

// Entry is a memory entry stored in the database.
type Entry struct {
	ID        int64          `db:"id" json:"id"`
	TaskID    sql.NullString `db:"task_id" json:"task_id,omitempty"`
	Type      string         `db:"type" json:"type"` // project, preference, session, correction
	Key       string         `db:"key" json:"key"`
	Value     string         `db:"value" json:"value"`
	Embedding []byte         `db:"embedding" json:"-"` // JSON-encoded float64 vector
	CreatedAt time.Time      `db:"created_at" json:"created_at"`
}

// Store manages memory entries in SQLite.
type Store struct {
	db *sqlx.DB
}

// Open opens the memory store.
func Open(db *sqlx.DB) *Store {
	s := &Store{db: db}
	s.migrate()
	return s
}

func (s *Store) migrate() {
	schema := `
	CREATE TABLE IF NOT EXISTS memory (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id TEXT,
		type TEXT NOT NULL DEFAULT 'session',
		key TEXT NOT NULL,
		value TEXT NOT NULL,
		embedding BLOB,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_memory_type ON memory(type);
	CREATE INDEX IF NOT EXISTS idx_memory_key ON memory(key);
	CREATE INDEX IF NOT EXISTS idx_memory_task_id ON memory(task_id);
	`
	s.db.Exec(schema)
}

// Add stores a memory entry.
func (s *Store) Add(entryType, key, value string, taskID *string) (*Entry, error) {
	var tid sql.NullString
	if taskID != nil {
		tid = sql.NullString{String: *taskID, Valid: true}
	}

	// Compute embedding
	embedding := ComputeEmbedding(value)

	embJSON, _ := json.Marshal(embedding)

	result, err := s.db.Exec(
		`INSERT INTO memory (task_id, type, key, value, embedding, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		tid, entryType, key, value, embJSON, time.Now(),
	)
	if err != nil {
		return nil, err
	}

	id, _ := result.LastInsertId()
	return &Entry{
		ID:        id,
		TaskID:    tid,
		Type:      entryType,
		Key:       key,
		Value:     value,
		Embedding: embJSON,
		CreatedAt: time.Now(),
	}, nil
}

// Search finds memory entries by cosine similarity.
func (s *Store) Search(query string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 10
	}

	queryEmb := ComputeEmbedding(query)

	var entries []Entry
	err := s.db.Select(&entries, `SELECT * FROM memory ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}

	// Score by cosine similarity
	type scored struct {
		entry Entry
		score float64
	}
	var scored_entries []scored

	for _, e := range entries {
		if len(e.Embedding) == 0 {
			continue
		}
		var emb []float64
		json.Unmarshal(e.Embedding, &emb)
		score := CosineSimilarity(queryEmb, emb)
		scored_entries = append(scored_entries, scored{entry: e, score: score})
	}

	// Sort by score descending (simple bubble sort for small N)
	for i := 0; i < len(scored_entries); i++ {
		for j := i + 1; j < len(scored_entries); j++ {
			if scored_entries[j].score > scored_entries[i].score {
				scored_entries[i], scored_entries[j] = scored_entries[j], scored_entries[i]
			}
		}
	}

	// Return top N
	if limit > len(scored_entries) {
		limit = len(scored_entries)
	}
	result := make([]Entry, limit)
	for i := 0; i < limit; i++ {
		result[i] = scored_entries[i].entry
	}
	return result, nil
}

// SearchByType finds memory entries of a specific type.
func (s *Store) SearchByType(entryType, query string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 10
	}

	var entries []Entry
	err := s.db.Select(&entries, `SELECT * FROM memory WHERE type = ? ORDER BY created_at DESC`, entryType)
	if err != nil {
		return nil, err
	}

	if query == "" {
		if limit > len(entries) {
			limit = len(entries)
		}
		return entries[:limit], nil
	}

	// Score by cosine similarity
	queryEmb := ComputeEmbedding(query)
	type scored struct {
		entry Entry
		score float64
	}
	var scored_entries []scored

	for _, e := range entries {
		if len(e.Embedding) == 0 {
			continue
		}
		var emb []float64
		json.Unmarshal(e.Embedding, &emb)
		score := CosineSimilarity(queryEmb, emb)
		scored_entries = append(scored_entries, scored{entry: e, score: score})
	}

	for i := 0; i < len(scored_entries); i++ {
		for j := i + 1; j < len(scored_entries); j++ {
			if scored_entries[j].score > scored_entries[i].score {
				scored_entries[i], scored_entries[j] = scored_entries[j], scored_entries[i]
			}
		}
	}

	if limit > len(scored_entries) {
		limit = len(scored_entries)
	}
	result := make([]Entry, limit)
	for i := 0; i < limit; i++ {
		result[i] = scored_entries[i].entry
	}
	return result, nil
}

// GetRecent returns the most recent N entries.
func (s *Store) GetRecent(limit int) ([]Entry, error) {
	var entries []Entry
	err := s.db.Select(&entries, `SELECT * FROM memory ORDER BY created_at DESC LIMIT ?`, limit)
	return entries, err
}

// GetByTaskID returns all entries for a task.
func (s *Store) GetByTaskID(taskID string) ([]Entry, error) {
	var entries []Entry
	err := s.db.Select(&entries, `SELECT * FROM memory WHERE task_id = ? ORDER BY created_at`, taskID)
	return entries, err
}
