package client

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Client talks to the Daedalus server.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// New creates a Client pointed at the server.
func New(baseURL string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{},
	}
}

// Task is a task returned by the server.
type Task struct {
	ID     string `json:"id"`
	Goal   string `json:"goal"`
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// SubmitTask sends a goal to the server and returns the task.
func (c *Client) SubmitTask(goal string) (*Task, error) {
	body, _ := json.Marshal(map[string]string{"goal": goal})
	resp, err := c.httpClient.Post(c.baseURL+"/v1/tasks", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("submit task: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("server returned %d: %s", resp.StatusCode, string(b))
	}

	var task Task
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &task, nil
}

// ListTasks returns recent tasks.
func (c *Client) ListTasks() ([]Task, error) {
	resp, err := c.httpClient.Get(c.baseURL + "/v1/tasks")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var body struct {
		Tasks []Task `json:"tasks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Tasks, nil
}

// GetTask fetches a task by ID.
func (c *Client) GetTask(id string) (*Task, error) {
	resp, err := c.httpClient.Get(c.baseURL + "/v1/tasks/" + id)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("task not found: %s", id)
	}

	var task Task
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		return nil, err
	}
	return &task, nil
}

// CancelTask cancels a running task.
func (c *Client) CancelTask(id string) error {
	resp, err := c.httpClient.Post(c.baseURL+"/v1/tasks/"+id+"/cancel", "application/json", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// Event is a streaming event from the SSE endpoint.
type Event struct {
	Type    string
	Payload json.RawMessage
}

// Stream opens an SSE connection and sends events to the channel.
func (c *Client) Stream(taskID string, events chan<- Event) error {
	resp, err := http.Get(c.baseURL + "/v1/stream/" + taskID)
	if err != nil {
		return fmt.Errorf("connect to stream: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stream returned %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")
			var evt Event
			evt.Type = "unknown"

			var raw map[string]json.RawMessage
			if err := json.Unmarshal([]byte(data), &raw); err == nil {
				if t, ok := raw["type"]; ok {
					json.Unmarshal(t, &evt.Type)
				}
				evt.Payload = []byte(data)
			}

			events <- evt
		}
	}
	return scanner.Err()
}

// Health checks server health.
func (c *Client) Health() error {
	resp, err := c.httpClient.Get(c.baseURL + "/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check failed: %d", resp.StatusCode)
	}
	return nil
}
