package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// EventBus broadcasts events to SSE subscribers.
type EventBus struct {
	mu          sync.RWMutex
	subscribers map[string][]chan eventPayload
	logger      *slog.Logger
}

type eventPayload struct {
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// NewEventBus creates a new EventBus.
func NewEventBus(logger *slog.Logger) *EventBus {
	return &EventBus{
		subscribers: make(map[string][]chan eventPayload),
		logger:      logger,
	}
}

// Publish sends an event to all subscribers of a task.
func (eb *EventBus) Publish(taskID, eventType string, payload interface{}) {
	data, _ := json.Marshal(payload)
	evt := eventPayload{
		Type:      eventType,
		Payload:   data,
		CreatedAt: time.Now(),
	}

	eb.mu.RLock()
	subs := eb.subscribers[taskID]
	eb.mu.RUnlock()

	for _, ch := range subs {
		select {
		case ch <- evt:
		default:
			// subscriber too slow, skip
		}
	}
}

// Subscribe returns a channel that receives events for a task.
// The channel is buffered and will drop events if full.
func (eb *EventBus) Subscribe(taskID string) chan eventPayload {
	ch := make(chan eventPayload, 64)
	eb.mu.Lock()
	eb.subscribers[taskID] = append(eb.subscribers[taskID], ch)
	eb.mu.Unlock()
	return ch
}

// Unsubscribe removes a subscriber channel.
func (eb *EventBus) Unsubscribe(taskID string, ch chan eventPayload) {
	eb.mu.Lock()
	defer eb.mu.Unlock()

	subs := eb.subscribers[taskID]
	for i, s := range subs {
		if s == ch {
			eb.subscribers[taskID] = append(subs[:i], subs[i+1:]...)
			break
		}
	}
	close(ch)
}

// handleStream handles SSE connections for task events.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	// Subscribe to events
	ch := s.eventBus.Subscribe(taskID)
	defer s.eventBus.Unsubscribe(taskID, ch)

	// Send connected event
	fmt.Fprintf(w, "data: {\"type\":\"connected\",\"task_id\":\"%s\"}\n\n", taskID)
	flusher.Flush()

	// Check if task already has events (reconnect case)
	events, _ := s.store.GetEvents(taskID)
	for _, evt := range events {
		var payload interface{}
		json.Unmarshal(evt.Payload, &payload)
		data, _ := json.Marshal(map[string]interface{}{
			"type":    evt.Type,
			"payload": payload,
		})
		fmt.Fprintf(w, "data: %s\n\n", string(data))
		flusher.Flush()
	}

	// Stream live events
	for {
		select {
		case <-r.Context().Done():
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			data, _ := json.Marshal(evt)
			fmt.Fprintf(w, "data: %s\n\n", string(data))
			flusher.Flush()

			if evt.Type == "done" || evt.Type == "error" {
				return
			}
		}
	}
}
