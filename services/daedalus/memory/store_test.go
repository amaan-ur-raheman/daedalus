package memory

import (
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/jmoiron/sqlx"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := sqlx.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return Open(db)
}

func TestAddAndGet(t *testing.T) {
	s := newTestStore(t)

	entry, err := s.Add("project", "tech_stack", "Go, chi, SQLite", nil)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if entry.Type != "project" {
		t.Fatalf("expected project, got %s", entry.Type)
	}
}

func TestSearch(t *testing.T) {
	s := newTestStore(t)

	s.Add("project", "tech_stack", "Go chi SQLite", nil)
	s.Add("preference", "style", "use short variable names", nil)
	s.Add("session", "task_1", "built a REST API", nil)

	results, err := s.Search("Go programming", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected results")
	}
	// The tech_stack entry should rank highest for "Go programming"
	if results[0].Key != "tech_stack" {
		t.Fatalf("expected tech_stack first, got %s", results[0].Key)
	}
}

func TestSearchByType(t *testing.T) {
	s := newTestStore(t)

	s.Add("project", "stack", "Go", nil)
	s.Add("preference", "style", "short names", nil)
	s.Add("project", "db", "SQLite", nil)

	results, err := s.SearchByType("project", "database", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2, got %d", len(results))
	}
}

func TestGetRecent(t *testing.T) {
	s := newTestStore(t)

	s.Add("session", "a", "first", nil)
	s.Add("session", "b", "second", nil)
	s.Add("session", "c", "third", nil)

	entries, err := s.GetRecent(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2, got %d", len(entries))
	}
	// Most recent first
	if entries[0].Key != "c" {
		t.Fatalf("expected c first, got %s", entries[0].Key)
	}
}

func TestGetByTaskID(t *testing.T) {
	s := newTestStore(t)

	taskID := "task-1"
	s.Add("session", "a", "for task 1", &taskID)
	s.Add("session", "b", "for task 2", nil)

	entries, err := s.GetByTaskID("task-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1, got %d", len(entries))
	}
}

func TestEmbedding(t *testing.T) {
	emb1 := ComputeEmbedding("Go programming language")
	emb2 := ComputeEmbedding("Go coding language")
	emb3 := ComputeEmbedding("Python machine learning")

	sim12 := CosineSimilarity(emb1, emb2)
	sim13 := CosineSimilarity(emb1, emb3)

	if sim12 <= sim13 {
		t.Fatalf("expected Go-Go similarity (%f) > Go-Python similarity (%f)", sim12, sim13)
	}
}

func TestTokenize(t *testing.T) {
	tokens := tokenize("Hello, World! 123")
	if len(tokens) != 3 {
		t.Fatalf("expected 3 tokens, got %d: %v", len(tokens), tokens)
	}
	if tokens[0] != "hello" {
		t.Fatalf("expected hello, got %s", tokens[0])
	}
}
