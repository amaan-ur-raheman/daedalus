package llm

import "context"

// Provider is the interface that LLM backends implement.
// LiteLLM is the first implementation; future: direct OpenAI, Anthropic adapters.
type Provider interface {
	// Complete sends messages and returns a single response.
	Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)

	// Stream sends messages and returns a channel of streaming events.
	// The channel is closed when the response is complete or on error.
	Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error)

	// Embed converts text input into vector embeddings.
	Embed(ctx context.Context, req EmbedRequest) (*EmbedResponse, error)
}
