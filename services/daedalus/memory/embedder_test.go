package memory

import (
	"context"
	"strings"
	"testing"

	anvilllm "github.com/amaan-ur-raheman/anvil/llm"
)

// fakeProvider returns a fixed embedding, standing in for a real model.
type fakeProvider struct{ vec []float32 }

func (f fakeProvider) Complete(context.Context, anvilllm.CompletionRequest) (*anvilllm.CompletionResponse, error) {
	return nil, nil
}
func (f fakeProvider) Stream(context.Context, anvilllm.CompletionRequest) (<-chan anvilllm.StreamEvent, error) {
	return nil, nil
}
func (f fakeProvider) Embed(context.Context, anvilllm.EmbedRequest) (*anvilllm.EmbedResponse, error) {
	if f.vec == nil {
		return &anvilllm.EmbedResponse{}, nil
	}
	return &anvilllm.EmbedResponse{Embeddings: [][]float32{f.vec}}, nil
}

func TestLLMEmbedder(t *testing.T) {
	got, err := LLMEmbedder{Provider: fakeProvider{vec: []float32{0.5, -1}}, Model: "m"}.Embed(context.Background(), "x")
	if err != nil || len(got) != 2 || got[0] != 0.5 || got[1] != -1 {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := (LLMEmbedder{Provider: fakeProvider{}, Model: "m"}).Embed(context.Background(), "x"); err == nil {
		t.Fatal("expected error on empty embedding response")
	}
}

// synonymEmbedder maps related words to the same direction, like a semantic model would.
type synonymEmbedder struct{}

func (synonymEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	t := strings.ToLower(text)
	switch {
	case strings.Contains(t, "postgres") || strings.Contains(t, "database"):
		return []float64{1, 0, 0}, nil
	case strings.Contains(t, "css") || strings.Contains(t, "styling"):
		return []float64{0, 1, 0}, nil
	}
	return []float64{0, 0, 1}, nil
}

func TestSearchUsesEmbedderAndSkipsOtherModels(t *testing.T) {
	s := newTestStore(t)
	// Written with the default hashed embedder (256 dims).
	if _, err := s.Add("project", "old", "postgres notes", nil); err != nil {
		t.Fatal(err)
	}
	s.WithEmbedder(synonymEmbedder{})
	s.Add("project", "db", "Chose Postgres with goose migrations", nil)
	s.Add("project", "ui", "Tailwind for styling", nil)

	got, err := s.Search("which database did we pick?", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 entries (hashed one skipped), got %d", len(got))
	}
	if got[0].Key != "db" {
		t.Fatalf("want db first, got %q", got[0].Key)
	}
}
