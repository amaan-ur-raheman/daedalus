package llm

import (
	"context"
	"errors"
	"testing"
	"time"
)

// mockProvider implements Provider for testing.
type mockProvider struct {
	completeFn func(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
	streamFn   func(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error)
	embedFn    func(ctx context.Context, req EmbedRequest) (*EmbedResponse, error)
}

func (m *mockProvider) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	if m.completeFn != nil {
		return m.completeFn(ctx, req)
	}
	return nil, nil
}

func (m *mockProvider) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
	if m.streamFn != nil {
		return m.streamFn(ctx, req)
	}
	ch := make(chan StreamEvent)
	close(ch)
	return ch, nil
}

func (m *mockProvider) Embed(ctx context.Context, req EmbedRequest) (*EmbedResponse, error) {
	if m.embedFn != nil {
		return m.embedFn(ctx, req)
	}
	return nil, nil
}

func TestClient_Complete_Success(t *testing.T) {
	mock := &mockProvider{
		completeFn: func(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
			return &CompletionResponse{
				Message: Message{
					Role:    "assistant",
					Content: "Hello!",
				},
				Usage: Usage{
					PromptTokens:     10,
					CompletionTokens: 5,
					TotalTokens:      15,
				},
				FinishReason: "stop",
			}, nil
		},
	}

	client := NewClient(mock)
	resp, err := client.Complete(context.Background(), CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Hi"}},
		Config:   Config{Model: "gpt-4"},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Message.Role != "assistant" {
		t.Errorf("expected role assistant, got %s", resp.Message.Role)
	}
	if resp.Message.Content != "Hello!" {
		t.Errorf("expected content Hello!, got %v", resp.Message.Content)
	}
	if resp.FinishReason != "stop" {
		t.Errorf("expected finish reason stop, got %s", resp.FinishReason)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Errorf("expected 15 total tokens, got %d", resp.Usage.TotalTokens)
	}
}

func TestClient_Complete_Error(t *testing.T) {
	expectedErr := errors.New("provider error")
	mock := &mockProvider{
		completeFn: func(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
			return nil, expectedErr
		},
	}

	client := NewClient(mock)
	_, err := client.Complete(context.Background(), CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})

	if !errors.Is(err, expectedErr) {
		t.Errorf("expected error %v, got %v", expectedErr, err)
	}
}

func TestClient_Complete_ContextCancellation(t *testing.T) {
	mock := &mockProvider{
		completeFn: func(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
				return &CompletionResponse{Message: Message{Role: "assistant", Content: "ok"}}, nil
			}
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	client := NewClient(mock)
	_, err := client.Complete(ctx, CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

func TestClient_Stream_Success(t *testing.T) {
	mock := &mockProvider{
		streamFn: func(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
			ch := make(chan StreamEvent, 3)
			go func() {
				defer close(ch)
				ch <- StreamEvent{Type: StreamEventToken, Token: "Hello"}
				ch <- StreamEvent{Type: StreamEventToken, Token: " world"}
				ch <- StreamEvent{Type: StreamEventDone, Usage: Usage{TotalTokens: 10}}
			}()
			return ch, nil
		},
	}

	client := NewClient(mock)
	ch, err := client.Stream(context.Background(), CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Say hello"}},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var tokens []string
	var done bool
	for event := range ch {
		switch event.Type {
		case StreamEventToken:
			tokens = append(tokens, event.Token)
		case StreamEventDone:
			done = true
			if event.Usage.TotalTokens != 10 {
				t.Errorf("expected 10 tokens, got %d", event.Usage.TotalTokens)
			}
		}
	}

	if len(tokens) != 2 {
		t.Fatalf("expected 2 tokens, got %d", len(tokens))
	}
	if tokens[0] != "Hello" || tokens[1] != " world" {
		t.Errorf("unexpected tokens: %v", tokens)
	}
	if !done {
		t.Error("expected Done event")
	}
}

func TestClient_Stream_Error(t *testing.T) {
	expectedErr := errors.New("stream failed")
	mock := &mockProvider{
		streamFn: func(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
			ch := make(chan StreamEvent, 2)
			go func() {
				defer close(ch)
				ch <- StreamEvent{Type: StreamEventToken, Token: "partial"}
				ch <- StreamEvent{Type: StreamEventError, Error: expectedErr}
			}()
			return ch, nil
		},
	}

	client := NewClient(mock)
	ch, err := client.Stream(context.Background(), CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var gotErr error
	for event := range ch {
		if event.Type == StreamEventError {
			gotErr = event.Error
		}
	}

	if !errors.Is(gotErr, expectedErr) {
		t.Errorf("expected error %v, got %v", expectedErr, gotErr)
	}
}

func TestClient_Stream_ChannelCloses(t *testing.T) {
	mock := &mockProvider{
		streamFn: func(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
			ch := make(chan StreamEvent, 1)
			go func() {
				defer close(ch)
				ch <- StreamEvent{Type: StreamEventDone}
			}()
			return ch, nil
		},
	}

	client := NewClient(mock)
	ch, err := client.Stream(context.Background(), CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Channel must close — use a timeout to detect hangs
	select {
	case _, ok := <-ch:
		if ok {
			// Got an event, drain the rest
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream channel did not close within timeout")
	}

	// Verify channel is closed
	_, ok := <-ch
	if ok {
		t.Error("expected channel to be closed")
	}
}

func TestClient_Embed_Success(t *testing.T) {
	mock := &mockProvider{
		embedFn: func(ctx context.Context, req EmbedRequest) (*EmbedResponse, error) {
			return &EmbedResponse{
				Embeddings: [][]float32{{0.1, 0.2, 0.3}},
				Usage: Usage{
					PromptTokens: 5,
					TotalTokens:  5,
				},
			}, nil
		},
	}

	client := NewClient(mock)
	resp, err := client.Embed(context.Background(), EmbedRequest{
		Input: "hello world",
		Model: "text-embedding-ada-002",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Embeddings) != 1 {
		t.Fatalf("expected 1 embedding, got %d", len(resp.Embeddings))
	}
	if len(resp.Embeddings[0]) != 3 {
		t.Errorf("expected 3 dimensions, got %d", len(resp.Embeddings[0]))
	}
	if resp.Usage.TotalTokens != 5 {
		t.Errorf("expected 5 tokens, got %d", resp.Usage.TotalTokens)
	}
}

func TestClient_Embed_Error(t *testing.T) {
	expectedErr := errors.New("embed failed")
	mock := &mockProvider{
		embedFn: func(ctx context.Context, req EmbedRequest) (*EmbedResponse, error) {
			return nil, expectedErr
		},
	}

	client := NewClient(mock)
	_, err := client.Embed(context.Background(), EmbedRequest{
		Input: "hello",
		Model: "text-embedding-ada-002",
	})

	if !errors.Is(err, expectedErr) {
		t.Errorf("expected error %v, got %v", expectedErr, err)
	}
}

func TestClient_Stream_ContextCancellation(t *testing.T) {
	mock := &mockProvider{
		streamFn: func(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
			ch := make(chan StreamEvent)
			go func() {
				defer close(ch)
				for {
					select {
					case <-ctx.Done():
						return
					default:
						ch <- StreamEvent{Type: StreamEventToken, Token: "x"}
						time.Sleep(50 * time.Millisecond)
					}
				}
			}()
			return ch, nil
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	client := NewClient(mock)
	ch, err := client.Stream(ctx, CompletionRequest{
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Drain until context cancels or channel closes
	for range ch {
	}

	// Should have stopped due to context timeout
	if ctx.Err() == nil {
		t.Error("expected context to be cancelled")
	}
}
