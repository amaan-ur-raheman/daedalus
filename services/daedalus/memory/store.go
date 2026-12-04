package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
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
	db    *sqlx.DB
	embed Embedder
}

// Open opens the memory store with the offline hashed embedder.
func Open(db *sqlx.DB) *Store {
	s := &Store{db: db, embed: HashEmbedder{}}
	s.migrate()
	return s
}

// WithEmbedder swaps in a different embedder (e.g. LLMEmbedder for semantic search).
// Entries embedded by a different model have a different vector length and are skipped.
func (s *Store) WithEmbedder(e Embedder) *Store {
	s.embed = e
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

	// shortcut: no caller passes a ctx yet; thread one through Add/Search if embeds need cancelling.
	embedding, err := s.embed.Embed(context.Background(), value)
	if err != nil {
		return nil, err
	}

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

// Search finds the most similar of the latest 500 memory entries.
func (s *Store) Search(query string, limit int) ([]Entry, error) {
	var entries []Entry
	if err := s.db.Select(&entries, `SELECT * FROM memory ORDER BY created_at DESC LIMIT 500`); err != nil {
		return nil, err
	}
	return s.rank(entries, query, limit)
}

// SearchByType finds memory entries of a specific type.
func (s *Store) SearchByType(entryType, query string, limit int) ([]Entry, error) {
	var entries []Entry
	if err := s.db.Select(&entries, `SELECT * FROM memory WHERE type = ? ORDER BY created_at DESC`, entryType); err != nil {
		return nil, err
	}
	if query == "" {
		if limit <= 0 {
			limit = 10
		}
		return entries[:min(limit, len(entries))], nil
	}
	return s.rank(entries, query, limit)
}

// rank returns the top entries by cosine similarity to query. Entries embedded
// by a different model (different vector length) are skipped.
func (s *Store) rank(entries []Entry, query string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 10
	}
	queryEmb, err := s.embed.Embed(context.Background(), query)
	if err != nil {
		return nil, err
	}

	type scored struct {
		entry Entry
		score float64
	}
	ranked := make([]scored, 0, len(entries))
	for _, e := range entries {
		var emb []float64
		if json.Unmarshal(e.Embedding, &emb) != nil || len(emb) != len(queryEmb) {
			continue
		}
		ranked = append(ranked, scored{e, CosineSimilarity(queryEmb, emb)})
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })

	result := make([]Entry, min(limit, len(ranked)))
	for i := range result {
		result[i] = ranked[i].entry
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
