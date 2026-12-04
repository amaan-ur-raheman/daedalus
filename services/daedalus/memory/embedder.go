package memory

import (
	"context"
	"fmt"

	anvilllm "github.com/amaan-ur-raheman/anvil/llm"
)

// Embedder turns text into a vector for similarity search.
type Embedder interface {
	Embed(ctx context.Context, text string) ([]float64, error)
}

// HashEmbedder is the offline fallback: a 256-dim hashed bag-of-words.
type HashEmbedder struct{}

func (HashEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	return ComputeEmbedding(text), nil
}

// maxEmbedChars keeps inputs under typical embedding-model limits (~8k tokens).
const maxEmbedChars = 24000

// LLMEmbedder calls a real embedding model through an Anvil provider (e.g. LiteLLM).
type LLMEmbedder struct {
	Provider anvilllm.Provider
	Model    string
}

func (e LLMEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	if len(text) > maxEmbedChars {
		text = text[:maxEmbedChars]
	}
	resp, err := e.Provider.Embed(ctx, anvilllm.EmbedRequest{Input: text, Model: e.Model})
	if err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	if len(resp.Embeddings) == 0 || len(resp.Embeddings[0]) == 0 {
		return nil, fmt.Errorf("embed: empty response from %s", e.Model)
	}
	out := make([]float64, len(resp.Embeddings[0]))
	for i, v := range resp.Embeddings[0] {
		out[i] = float64(v)
	}
	return out, nil
}
