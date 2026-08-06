package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/memory"
)

type searchMemoryArgs struct {
	Query string `json:"query"`
	Type  string `json:"type,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

var searchMemorySchema = []byte(`{
  "type": "object",
  "properties": {
    "query": {"type": "string", "description": "What to search for in memory"},
    "type": {"type": "string", "description": "Filter by type: project, preference, session, correction"},
    "limit": {"type": "integer", "description": "Max results (default: 5)"}
  },
  "required": ["query"]
}`)

// SearchMemory searches the memory store for relevant context.
type SearchMemory struct {
	Base
	store *memory.Store
}

func NewSearchMemory(store *memory.Store) *SearchMemory {
	return &SearchMemory{
		Base: Base{
			toolName:    "search_memory",
			description: "Search past sessions, project context, and user preferences",
			schema:      searchMemorySchema,
		},
		store: store,
	}
}

func (t *SearchMemory) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a searchMemoryArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Query == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "query is required"}
	}
	if a.Limit <= 0 {
		a.Limit = 5
	}

	var entries []memory.Entry
	var err error

	if a.Type != "" {
		entries, err = t.store.SearchByType(a.Type, a.Query, a.Limit)
	} else {
		entries, err = t.store.Search(a.Query, a.Limit)
	}
	if err != nil {
		return nil, &ToolError{Code: "search_error", Message: err.Error()}
	}

	// Format results
	results := make([]map[string]string, len(entries))
	for i, e := range entries {
		results[i] = map[string]string{
			"type":  e.Type,
			"key":   e.Key,
			"value": e.Value,
		}
	}

	result, _ := json.Marshal(map[string]interface{}{
		"results": results,
		"count":   len(results),
	})
	return result, nil
}

// Remember stores a memory entry.
type Remember struct {
	Base
	store *memory.Store
}

func NewRemember(store *memory.Store) *Remember {
	return &Remember{
		Base: Base{
			toolName:    "remember",
			description: "Store a piece of information for future sessions",
			schema: []byte(`{
  "type": "object",
  "properties": {
    "type": {"type": "string", "description": "Type: project, preference, session, correction"},
    "key": {"type": "string", "description": "Short label for this memory"},
    "value": {"type": "string", "description": "What to remember"}
  },
  "required": ["type", "key", "value"]
}`),
		},
		store: store,
	}
}

func (t *Remember) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	var a struct {
		Type  string `json:"type"`
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &ToolError{Code: "invalid_args", Message: err.Error()}
	}
	if a.Type == "" || a.Key == "" || a.Value == "" {
		return nil, &ToolError{Code: "invalid_args", Message: "type, key, and value are required"}
	}

	entry, err := t.store.Add(a.Type, a.Key, a.Value, nil)
	if err != nil {
		return nil, &ToolError{Code: "store_error", Message: err.Error()}
	}

	result, _ := json.Marshal(map[string]interface{}{
		"id":   entry.ID,
		"type": entry.Type,
		"key":  entry.Key,
		"status": "stored",
	})
	return result, nil
}

// Ensure interfaces
var _ = (*SearchMemory)(nil)
var _ = (*Remember)(nil)

func init() {
	_ = fmt.Sprintf // keep import
}
