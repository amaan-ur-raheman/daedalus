package llm

import "context"

// Client wraps a Provider and exposes the LLM operations.
type Client struct {
	provider Provider
}

// NewClient creates a new LLM client backed by the given provider.
func NewClient(provider Provider) *Client {
	return &Client{provider: provider}
}

// Complete sends messages and returns a single response.
func (c *Client) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	return c.provider.Complete(ctx, req)
}

// Stream sends messages and returns a channel of streaming events.
// The channel is closed when the response is complete or on error.
func (c *Client) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error) {
	return c.provider.Stream(ctx, req)
}

// Embed converts text input into vector embeddings.
func (c *Client) Embed(ctx context.Context, req EmbedRequest) (*EmbedResponse, error) {
	return c.provider.Embed(ctx, req)
}
