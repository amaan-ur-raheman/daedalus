package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/agent"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/config"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/store"
)

// Server is the Daedalus HTTP server.
type Server struct {
	cfg      *config.Config
	store    *store.Store
	executor *agent.Executor
	eventBus *EventBus
	router   *chi.Mux
	logger   *slog.Logger
}

// New creates a new Daedalus server.
func New(cfg *config.Config, st *store.Store, executor *agent.Executor, eventBus *EventBus, logger *slog.Logger) *Server {
	s := &Server{
		cfg:      cfg,
		store:    st,
		executor: executor,
		eventBus: eventBus,
		router:   chi.NewRouter(),
		logger:   logger,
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
	// Middleware stack
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)
	s.router.Use(AuthMiddleware(s.cfg.Server.APIKey))

	// Health (always accessible)
	s.router.Get("/health", s.handleHealth)

	// API v1
	s.router.Route("/v1", func(r chi.Router) {
		r.Get("/status", s.handleStatus)
		// Task endpoints
		r.Post("/tasks", s.handleSubmitTask)
		r.Get("/tasks", s.handleListTasks)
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

	// Create task in database
	taskID := fmt.Sprintf("task-%d", time.Now().UnixNano())
	task, err := s.store.CreateTask(taskID, req.Goal)
	if err != nil {
		s.logger.Error("failed to create task", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create task"})
		return
	}

	// Dispatch to executor in background
	go func() {
		if err := s.executor.Run(context.Background(), task.ID); err != nil {
			s.logger.Error("task execution failed", "task_id", task.ID, "error", err)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]string{
		"task_id": task.ID,
		"status":  task.Status,
		"goal":    task.Goal,
	})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.store.ListTasks(50)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list tasks"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"tasks": tasks})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")
	task, err := s.store.GetTask(taskID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")
	
	// Check task exists
	task, err := s.store.GetTask(taskID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
		return
	}
	
	if task.Status != "running" && task.Status != "planning" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "task is not running"})
		return
	}
	
	if s.executor.Cancel(taskID) {
		s.store.UpdateTaskStatus(taskID, "cancelled")
		s.store.UpdateAgentState(task.AgentName.String, "idle")
		writeJSON(w, http.StatusOK, map[string]string{"task_id": taskID, "status": "cancelled"})
	} else {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no active execution found"})
	}
}

// --- Agents ---

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	agents, err := s.store.ListAgents()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list agents"})
		return
	}
	// If no agents yet, return the default roster
	if len(agents) == 0 {
		defaults := []map[string]string{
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
		writeJSON(w, http.StatusOK, map[string]interface{}{"agents": defaults})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"agents": agents})
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "agentName")
	a, err := s.store.GetAgent(name)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"name": name, "state": "idle"})
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
