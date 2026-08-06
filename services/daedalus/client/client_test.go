package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"status":"ok"}`)
	}))
	defer srv.Close()

	c := New(srv.URL)
	if err := c.Health(); err != nil {
		t.Fatal(err)
	}
}

func TestSubmitTask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Fatalf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/v1/tasks" {
			t.Fatalf("expected /v1/tasks, got %s", r.URL.Path)
		}

		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["goal"] != "build API" {
			t.Fatalf("expected build API, got %s", body["goal"])
		}

		w.WriteHeader(http.StatusAccepted)
		fmt.Fprintf(w, `{"id":"t1","goal":"build API","status":"pending"}`)
	}))
	defer srv.Close()

	c := New(srv.URL)
	task, err := c.SubmitTask("build API")
	if err != nil {
		t.Fatal(err)
	}
	if task.ID != "t1" {
		t.Fatalf("expected t1, got %s", task.ID)
	}
	if task.Status != "pending" {
		t.Fatalf("expected pending, got %s", task.Status)
	}
}

func TestGetTask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tasks/t1" {
			t.Fatalf("expected /v1/tasks/t1, got %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"id":"t1","goal":"test","status":"done","result":"ok"}`)
	}))
	defer srv.Close()

	c := New(srv.URL)
	task, err := c.GetTask("t1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Result != "ok" {
		t.Fatalf("expected ok, got %s", task.Result)
	}
}

func TestGetTask_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := New(srv.URL)
	_, err := c.GetTask("nonexistent")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestCancelTask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Fatalf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/v1/tasks/t1/cancel" {
			t.Fatalf("expected /v1/tasks/t1/cancel, got %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL)
	if err := c.CancelTask("t1"); err != nil {
		t.Fatal(err)
	}
}

func TestStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"type\":\"connected\"}\n\n")
		fmt.Fprintf(w, "data: {\"type\":\"token\",\"content\":\"hello\"}\n\n")
		fmt.Fprintf(w, "data: {\"type\":\"done\"}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL)
	events := make(chan Event, 10)

	go func() {
		c.Stream("t1", events)
		close(events)
	}()

	var received []Event
	for evt := range events {
		received = append(received, evt)
	}

	if len(received) != 3 {
		t.Fatalf("expected 3 events, got %d", len(received))
	}
	if received[0].Type != "connected" {
		t.Fatalf("expected connected, got %s", received[0].Type)
	}
}
