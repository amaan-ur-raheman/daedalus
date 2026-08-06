package tools

import (
	"context"

	anvilllm "github.com/amaan-ur-raheman/anvil/llm"
)

// NoopProvider is a placeholder LLM provider for when no real LLM is configured.
type NoopProvider struct{}

func (n *NoopProvider) Complete(ctx context.Context, req anvilllm.CompletionRequest) (*anvilllm.CompletionResponse, error) {
	return &anvilllm.CompletionResponse{
		Message: anvilllm.Message{
			Role:    "assistant",
			Content: "LLM not configured. Set LLM_API_KEY in your environment.",
		},
		Usage: anvilllm.Usage{TotalTokens: 0},
	}, nil
}

func (n *NoopProvider) Stream(ctx context.Context, req anvilllm.CompletionRequest) (<-chan anvilllm.StreamEvent, error) {
	ch := make(chan anvilllm.StreamEvent, 1)
	ch <- anvilllm.StreamEvent{Type: anvilllm.StreamEventDone}
	close(ch)
	return ch, nil
}

func (n *NoopProvider) Embed(ctx context.Context, req anvilllm.EmbedRequest) (*anvilllm.EmbedResponse, error) {
	return &anvilllm.EmbedResponse{}, nil
}
