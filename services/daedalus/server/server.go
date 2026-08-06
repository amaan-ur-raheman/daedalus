package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/config"
)

// Server is the Daedalus HTTP server.
type Server struct {
	cfg    *config.Config
	router *chi.Mux
	logger *slog.Logger
}

// New creates a new Daedalus server.
func New(cfg *config.Config, logger *slog.Logger) *Server {
	s := &Server{
		cfg:    cfg,
		router: chi.NewRouter(),
		logger: logger,
	}
	s.routes()
	return s
}

// Handler returns the http.Handler for use with http.ListenAndServe.
func (s *Server) Handler() http.Handler {
	return s.router
}

// routes sets up all route groups.
func (s *Server) routes() {
	// Middleware
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)

	// Health
	s.router.Get("/health", s.handleHealth)

	// API v1
	s.router.Route("/v1", func(r chi.Router) {
		r.Get("/status", s.handleStatus)
		r.Post("/tasks", s.handleSubmitTask)
		r.Get("/tasks/{taskID}", s.handleGetTask)
		r.Post("/tasks/{taskID}/cancel", s.handleCancelTask)

		// Agent endpoints
		r.Get("/agents", s.handleListAgents)
		r.Get("/agents/{agentName}", s.handleGetAgent)

		// SSE streaming
		r.Get("/stream/{taskID}", s.handleStream)
	})
}

// --- Health & Status ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"version": "0.1.0",
		"server":  "daedalus",
		"agents":  len(s.cfg.AgentModelMap()),
	})
}

// --- Tasks ---

func (s *Server) handleSubmitTask(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Goal    string `json:"goal"`
		Timeout int    `json:"timeout,omitempty"` // seconds
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if req.Goal == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "goal is required"})
		return
	}

	// TODO: create task, dispatch to Planner agent
	writeJSON(w, http.StatusAccepted, map[string]string{
		"task_id": "pending",
		"status":  "accepted",
		"message": "task accepted — implementation pending",
	})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")
	// TODO: look up task in database
	writeJSON(w, http.StatusOK, map[string]string{
		"task_id": taskID,
		"status":  "not_found",
	})
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")
	// TODO: cancel running task
	writeJSON(w, http.StatusOK, map[string]string{
		"task_id": taskID,
		"status":  "cancel_pending",
	})
}

// --- Agents ---

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	agents := []map[string]string{
		{"name": "planner", "role": "orchestrator"},
		{"name": "architect", "role": "designer"},
		{"name": "frontend_engineer", "role": "implementer"},
		{"name": "backend_engineer", "role": "implementer"},
		{"name": "database_engineer", "role": "specialist"},
		{"name": "security_engineer", "role": "reviewer"},
		{"name": "testing_engineer", "role": "validator"},
		{"name": "documentation_engineer", "role": "writer"},
		{"name": "deployment_engineer", "role": "operator"},
		{"name": "monitoring_engineer", "role": "observer"},
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"agents": agents})
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "agentName")
	writeJSON(w, http.StatusOK, map[string]string{
		"name":  name,
		"state": "idle",
	})
}

// --- SSE Streaming ---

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

	// TODO: subscribe to task event channel
	// For now, send a hello event
	fmt.Fprintf(w, "data: {\"type\":\"connected\",\"task_id\":\"%s\"}\n\n", taskID)
	flusher.Flush()

	// Block until client disconnects
	<-r.Context().Done()
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
