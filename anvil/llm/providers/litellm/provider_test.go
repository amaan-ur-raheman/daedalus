package litellm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/amaan-ur-raheman/anvil/llm"
)

func TestComplete_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}

		var req openaiRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "gpt-4" {
			t.Errorf("unexpected model: %s", req.Model)
		}
		if req.Stream {
			t.Error("stream should be false for Complete")
		}

		resp := openaiResponse{
			ID: "cmpl-123",
			Choices: []openaiChoice{{
				Index: 0,
				Message: openaiMessage{
					Role:    "assistant",
					Content: "Hello world",
				},
				FinishReason: "stop",
			}},
			Usage: openaiUsage{
				PromptTokens:     10,
				CompletionTokens: 5,
				TotalTokens:      15,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL, APIKey: "test-key"})
	ctx := context.Background()

	resp, err := p.Complete(ctx, llm.CompletionRequest{
		Messages: []llm.Message{
			{Role: "user", Content: "Hi"},
		},
		Config: llm.Config{
			Model:       "gpt-4",
			Temperature: 0.7,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Message.Role != "assistant" {
		t.Errorf("unexpected role: %s", resp.Message.Role)
	}
	if resp.Message.Content != "Hello world" {
		t.Errorf("unexpected content: %v", resp.Message.Content)
	}
	if resp.FinishReason != "stop" {
		t.Errorf("unexpected finish reason: %s", resp.FinishReason)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Errorf("unexpected total tokens: %d", resp.Usage.TotalTokens)
	}
}

func TestComplete_ErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err == nil {
		t.Fatal("expected error for 500 status")
	}
}

func TestComplete_ContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Simulate slow response
		select {
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Complete(ctx, llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

func TestStream_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openaiRequest
		json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			t.Error("stream should be true for Stream")
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		chunks := []string{"Hello", " ", "world"}
		for _, chunk := range chunks {
			sChunk := openaiStreamChunk{
				ID: "cmpl-123",
				Choices: []openaiStreamChoice{{
					Index: 0,
					Delta: openaiDelta{Content: chunk},
				}},
			}
			data, _ := json.Marshal(sChunk)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}

		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	ctx := context.Background()

	ch, err := p.Stream(ctx, llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var tokens []string
	for event := range ch {
		switch event.Type {
		case llm.StreamEventToken:
			tokens = append(tokens, event.Token)
		case llm.StreamEventDone:
			// done
		case llm.StreamEventError:
			t.Fatalf("unexpected error event: %v", event.Error)
		}
	}

	result := ""
	for _, tok := range tokens {
		result += tok
	}
	if result != "Hello world" {
		t.Errorf("unexpected streamed content: %s", result)
	}
}

func TestStream_ErrorChunk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		fmt.Fprintf(w, "data: {invalid json\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	ch, err := p.Stream(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for event := range ch {
		if event.Type == llm.StreamEventError {
			// Expected
			return
		}
	}
	t.Fatal("expected error event for invalid JSON")
}

func TestStream_ContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		// Send a chunk then block
		sChunk := openaiStreamChunk{
			ID: "cmpl-123",
			Choices: []openaiStreamChoice{{
				Index: 0,
				Delta: openaiDelta{Content: "Hello"},
			}},
		}
		data, _ := json.Marshal(sChunk)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()

		select {
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	p := New(Config{ProxyURL: server.URL})
	ch, err := p.Stream(ctx, llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Read until channel closes or error
	for event := range ch {
		if event.Type == llm.StreamEventError {
			// Expected when context is cancelled
			return
		}
	}
}

func TestEmbed_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		var req openaiEmbedRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "text-embedding-ada-002" {
			t.Errorf("unexpected model: %s", req.Model)
		}

		resp := openaiEmbedResponse{
			Data: []openaiEmbedding{
				{Embedding: []float32{0.1, 0.2, 0.3}, Index: 0},
				{Embedding: []float32{0.4, 0.5, 0.6}, Index: 1},
			},
			Usage: openaiUsage{
				PromptTokens:     8,
				CompletionTokens: 0,
				TotalTokens:      8,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	ctx := context.Background()

	resp, err := p.Embed(ctx, llm.EmbedRequest{
		Input: []string{"hello", "world"},
		Model: "text-embedding-ada-002",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Embeddings) != 2 {
		t.Fatalf("expected 2 embeddings, got %d", len(resp.Embeddings))
	}
	if len(resp.Embeddings[0]) != 3 {
		t.Errorf("expected 3 dimensions, got %d", len(resp.Embeddings[0]))
	}
	if resp.Usage.TotalTokens != 8 {
		t.Errorf("unexpected total tokens: %d", resp.Usage.TotalTokens)
	}
}

func TestEmbed_SingleString(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openaiEmbedRequest
		json.NewDecoder(r.Body).Decode(&req)

		// Input should be a string
		inputStr, ok := req.Input.(string)
		if !ok {
			t.Errorf("expected string input, got %T", req.Input)
		}
		if inputStr != "hello" {
			t.Errorf("unexpected input: %s", inputStr)
		}

		resp := openaiEmbedResponse{
			Data: []openaiEmbedding{
				{Embedding: []float32{0.1, 0.2}, Index: 0},
			},
			Usage: openaiUsage{TotalTokens: 2},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	resp, err := p.Embed(context.Background(), llm.EmbedRequest{
		Input: "hello",
		Model: "text-embedding-ada-002",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Embeddings) != 1 {
		t.Fatalf("expected 1 embedding, got %d", len(resp.Embeddings))
	}
}

func TestEmbed_ErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("bad request"))
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Embed(context.Background(), llm.EmbedRequest{
		Input: "hello",
		Model: "text-embedding-ada-002",
	})
	if err == nil {
		t.Fatal("expected error for 400 status")
	}
}

func TestStream_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("server error"))
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Stream(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err == nil {
		t.Fatal("expected error for 500 status")
	}
}

func TestComplete_WithSystemPrompt(t *testing.T) {
	var receivedMessages []openaiMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openaiRequest
		json.NewDecoder(r.Body).Decode(&req)
		receivedMessages = req.Messages

		resp := openaiResponse{
			Choices: []openaiChoice{{
				Index:        0,
				Message:      openaiMessage{Role: "assistant", Content: "ok"},
				FinishReason: "stop",
			}},
			Usage: openaiUsage{TotalTokens: 10},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{
			{Role: "user", Content: "Hi"},
		},
		Config: llm.Config{
			Model:        "gpt-4",
			SystemPrompt: "You are helpful",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(receivedMessages) != 2 {
		t.Fatalf("expected 2 messages (system + user), got %d", len(receivedMessages))
	}
	if receivedMessages[0].Role != "system" {
		t.Errorf("expected system message first, got %s", receivedMessages[0].Role)
	}
	if receivedMessages[0].Content != "You are helpful" {
		t.Errorf("unexpected system content: %v", receivedMessages[0].Content)
	}
}

func TestComplete_NoChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := openaiResponse{
			Choices: []openaiChoice{},
			Usage:   openaiUsage{},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err == nil {
		t.Fatal("expected error for empty choices")
	}
}

func TestStream_NoAuthHeader(t *testing.T) {
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	_, err := p.Stream(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if authHeader != "" {
		t.Errorf("expected no auth header, got: %s", authHeader)
	}
}

func TestComplete_WithToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := openaiResponse{
			Choices: []openaiChoice{{
				Index: 0,
				Message: openaiMessage{
					Role:    "assistant",
					Content: "",
					ToolCalls: []openaiToolCall{{
						ID:   "call_123",
						Type: "function",
						Function: openaiFunction{
							Name:      "get_weather",
							Arguments: `{"city":"London"}`,
						},
					}},
				},
				FinishReason: "tool_calls",
			}},
			Usage: openaiUsage{TotalTokens: 20},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	resp, err := p.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Weather in London?"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.FinishReason != "tool_calls" {
		t.Errorf("unexpected finish reason: %s", resp.FinishReason)
	}
}

func TestProvider_InterfaceSatisfaction(t *testing.T) {
	// Compile-time check that *Provider implements llm.Provider
	var _ llm.Provider = (*Provider)(nil)
}

func TestStream_MultipleChunksWithUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)

		// Chunk with usage
		sChunk := openaiStreamChunk{
			ID: "cmpl-123",
			Choices: []openaiStreamChoice{{
				Index: 0,
				Delta: openaiDelta{Content: "Hi"},
			}},
			Usage: &openaiUsage{
				PromptTokens:     5,
				CompletionTokens: 1,
				TotalTokens:      6,
			},
		}
		data, _ := json.Marshal(sChunk)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()

		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})
	ch, err := p.Stream(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var events []llm.StreamEvent
	for event := range ch {
		events = append(events, event)
	}

	// Should have token, done with usage, and done
	if len(events) < 2 {
		t.Fatalf("expected at least 2 events, got %d", len(events))
	}

	// First event should be token
	if events[0].Type != llm.StreamEventToken {
		t.Errorf("expected first event to be token, got %d", events[0].Type)
	}

	// Last event should be done
	foundDone := false
	for _, e := range events {
		if e.Type == llm.StreamEventDone {
			foundDone = true
			break
		}
	}
	if !foundDone {
		t.Error("expected done event")
	}
}

func TestComplete_BrandHeader(t *testing.T) {
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		resp := openaiResponse{
			Choices: []openaiChoice{{
				Index:        0,
				Message:      openaiMessage{Role: "assistant", Content: "ok"},
				FinishReason: "stop",
			}},
			Usage: openaiUsage{TotalTokens: 5},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL, APIKey: "my-secret-key"})
	_, err := p.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{{Role: "user", Content: "Hi"}},
		Config:   llm.Config{Model: "gpt-4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if authHeader != "Bearer my-secret-key" {
		t.Errorf("unexpected auth header: %s", authHeader)
	}
}

// TestConcurrentRequests verifies the provider handles concurrent requests safely.
func TestConcurrentRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := openaiResponse{
			Choices: []openaiChoice{{
				Index:        0,
				Message:      openaiMessage{Role: "assistant", Content: "ok"},
				FinishReason: "stop",
			}},
			Usage: openaiUsage{TotalTokens: 5},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New(Config{ProxyURL: server.URL})

	var wg sync.WaitGroup
	errs := make(chan error, 10)

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Complete(context.Background(), llm.CompletionRequest{
				Messages: []llm.Message{{Role: "user", Content: "Hi"}},
				Config:   llm.Config{Model: "gpt-4"},
			})
			if err != nil {
				errs <- err
			}
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent request error: %v", err)
	}
}
