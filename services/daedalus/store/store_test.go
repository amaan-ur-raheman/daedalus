package store

import (
	"os"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	path := t.TempDir() + "/test.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateAndGetTask(t *testing.T) {
	s := newTestStore(t)

	task, err := s.CreateTask("t1", "build a REST API")
	if err != nil {
		t.Fatal(err)
	}
	if task.ID != "t1" {
		t.Fatalf("expected t1, got %s", task.ID)
	}
	if task.Goal != "build a REST API" {
		t.Fatalf("expected goal, got %s", task.Goal)
	}
	if task.Status != "pending" {
		t.Fatalf("expected pending, got %s", task.Status)
	}

	got, err := s.GetTask("t1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Goal != task.Goal {
		t.Fatalf("mismatch: %s vs %s", got.Goal, task.Goal)
	}
}

func TestUpdateTaskStatus(t *testing.T) {
	s := newTestStore(t)
	s.CreateTask("t1", "test")

	if err := s.UpdateTaskStatus("t1", "running"); err != nil {
		t.Fatal(err)
	}
	task, _ := s.GetTask("t1")
	if task.Status != "running" {
		t.Fatalf("expected running, got %s", task.Status)
	}
}

func TestUpdateTaskResult(t *testing.T) {
	s := newTestStore(t)
	s.CreateTask("t1", "test")

	if err := s.UpdateTaskResult("t1", "done!"); err != nil {
		t.Fatal(err)
	}
	task, _ := s.GetTask("t1")
	if task.Status != "done" {
		t.Fatalf("expected done, got %s", task.Status)
	}
	if task.Result.String != "done!" {
		t.Fatalf("expected done!, got %s", task.Result.String)
	}
}

func TestUpdateTaskError(t *testing.T) {
	s := newTestStore(t)
	s.CreateTask("t1", "test")

	if err := s.UpdateTaskError("t1", "something broke"); err != nil {
		t.Fatal(err)
	}
	task, _ := s.GetTask("t1")
	if task.Status != "failed" {
		t.Fatalf("expected failed, got %s", task.Status)
	}
	if task.Error.String != "something broke" {
		t.Fatalf("expected error msg, got %s", task.Error.String)
	}
}

func TestListTasks(t *testing.T) {
	s := newTestStore(t)
	s.CreateTask("t1", "first")
	time.Sleep(10 * time.Millisecond)
	s.CreateTask("t2", "second")

	tasks, err := s.ListTasks(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2, got %d", len(tasks))
	}
	// Most recent first
	if tasks[0].ID != "t2" {
		t.Fatalf("expected t2 first, got %s", tasks[0].ID)
	}
}

func TestListTasks_Limit(t *testing.T) {
	s := newTestStore(t)
	s.CreateTask("t1", "a")
	s.CreateTask("t2", "b")
	s.CreateTask("t3", "c")

	tasks, _ := s.ListTasks(2)
	if len(tasks) != 2 {
		t.Fatalf("expected 2, got %d", len(tasks))
	}
}

func TestUpsertAgent(t *testing.T) {
	s := newTestStore(t)

	if err := s.UpsertAgent("planner", "idle"); err != nil {
		t.Fatal(err)
	}
	a, err := s.GetAgent("planner")
	if err != nil {
		t.Fatal(err)
	}
	if a.State != "idle" {
		t.Fatalf("expected idle, got %s", a.State)
	}

	// Update state
	s.UpsertAgent("planner", "processing")
	a, _ = s.GetAgent("planner")
	if a.State != "processing" {
		t.Fatalf("expected processing, got %s", a.State)
	}
}

func TestListAgents(t *testing.T) {
	s := newTestStore(t)
	s.UpsertAgent("planner", "idle")
	s.UpsertAgent("architect", "idle")

	agents, err := s.ListAgents()
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 2 {
		t.Fatalf("expected 2, got %d", len(agents))
	}
}

func TestAddAndGetEvents(t *testing.T) {
	s := newTestStore(t)
	s.CreateTask("t1", "test")

	s.AddEvent("t1", "token", map[string]string{"content": "Hello"})
	s.AddEvent("t1", "token", map[string]string{"content": " world"})
	s.AddEvent("t1", "done", map[string]string{"result": "ok"})

	events, err := s.GetEvents("t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3, got %d", len(events))
	}
	if events[0].Type != "token" {
		t.Fatalf("expected token, got %s", events[0].Type)
	}
	if events[2].Type != "done" {
		t.Fatalf("expected done, got %s", events[2].Type)
	}
}

func TestOpen_createsFile(t *testing.T) {
	path := t.TempDir() + "/new.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatal("database file was not created")
	}
}
