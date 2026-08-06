package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/agent"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/config"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/store"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/tools"
)

func newTestConfig() *config.Config {
	cfg := config.DefaultConfig()
	cfg.Server.APIKey = ""
	return cfg
}

func newTestServerWithConfig(t *testing.T, cfg *config.Config) *Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	path := t.TempDir() + "/test.db"
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	eventBus := NewEventBus(logger)
	publishFn := func(taskID, eventType string, payload interface{}) {
		st.AddEvent(taskID, eventType, payload)
		eventBus.Publish(taskID, eventType, payload)
	}
	noopLLM := &tools.NoopProvider{}
	executor := agent.NewExecutor(st, noopLLM, "test", publishFn, logger)
	return New(cfg, st, executor, eventBus, logger)
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	return newTestServerWithConfig(t, newTestConfig())
}

func TestHealth(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if body["status"] != "ok" {
		t.Fatalf("expected ok, got %s", body["status"])
	}
}

func TestStatus(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/status", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]interface{}
	json.NewDecoder(w.Body).Decode(&body)
	if body["version"] != "0.1.0" {
		t.Fatalf("expected 0.1.0, got %s", body["version"])
	}
}

func TestListAgents(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/agents", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]interface{}
	json.NewDecoder(w.Body).Decode(&body)
	agents := body["agents"].([]interface{})
	if len(agents) != 10 {
		t.Fatalf("expected 10 agents, got %d", len(agents))
	}
}

func TestGetAgent(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/agents/planner", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if body["name"] != "planner" {
		t.Fatalf("expected planner, got %s", body["name"])
	}
}

func TestSubmitTask_InvalidBody(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/tasks", strings.NewReader("not json"))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestSubmitTask_EmptyGoal(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/tasks", strings.NewReader(`{"goal":""}`))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestSubmitTask_Success(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/tasks", strings.NewReader(`{"goal":"build me a REST API"}`))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", w.Code)
	}
}

func TestStream(t *testing.T) {
	srv := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req := httptest.NewRequest("GET", "/v1/stream/test-123", nil).WithContext(ctx)
	w := httptest.NewRecorder()

	// Cancel after a short delay so the handler returns
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	srv.Handler().ServeHTTP(w, req)

	// Should return SSE content type
	if !strings.Contains(w.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected SSE content type, got %s", w.Header().Get("Content-Type"))
	}
}
