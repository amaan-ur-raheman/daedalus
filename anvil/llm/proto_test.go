package llm

import (
	"testing"

	pb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1"
)

func TestMessageRoundTrip(t *testing.T) {
	orig := Message{
		Role:    "user",
		Content: "hello world",
	}

	pm := MessageToProto(orig)
	got := MessageFromProto(pm)

	if got.Role != orig.Role {
		t.Errorf("role: got %q, want %q", got.Role, orig.Role)
	}
	blocks, ok := got.Content.([]ContentBlock)
	if !ok {
		t.Fatalf("content type: got %T, want []ContentBlock", got.Content)
	}
	if len(blocks) != 1 || blocks[0].Type != "text" || blocks[0].Text != "hello world" {
		t.Errorf("content: got %+v", blocks)
	}
}

func TestMessageWithContentBlocksRoundTrip(t *testing.T) {
	orig := Message{
		Role: "user",
		Content: []ContentBlock{
			{Type: "text", Text: "describe this"},
			{Type: "text", Text: "image"},
		},
	}

	pm := MessageToProto(orig)
	got := MessageFromProto(pm)

	blocks, ok := got.Content.([]ContentBlock)
	if !ok {
		t.Fatalf("content type: got %T, want []ContentBlock", got.Content)
	}
	if len(blocks) != 2 {
		t.Fatalf("blocks: got %d, want 2", len(blocks))
	}
	if blocks[0].Text != "describe this" {
		t.Errorf("block[0].Text: got %q", blocks[0].Text)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	orig := Config{
		Model:            "gpt-4",
		Temperature:      0.7,
		MaxTokens:        1024,
		TopP:             0.9,
		StopSequences:    []string{"END"},
		FrequencyPenalty: 0.1,
		PresencePenalty:  0.2,
		SystemPrompt:     "you are helpful",
		ResponseFormat:   "json",
		Seed:             42,
		LogProbs:         true,
	}

	pc := ConfigToProto(orig)
	got := ConfigFromProto(pc)

	if got.Model != orig.Model {
		t.Errorf("Model: got %q, want %q", got.Model, orig.Model)
	}
	if got.Temperature != orig.Temperature {
		t.Errorf("Temperature: got %f, want %f", got.Temperature, orig.Temperature)
	}
	if got.MaxTokens != orig.MaxTokens {
		t.Errorf("MaxTokens: got %d, want %d", got.MaxTokens, orig.MaxTokens)
	}
	if got.TopP != orig.TopP {
		t.Errorf("TopP: got %f, want %f", got.TopP, orig.TopP)
	}
	if len(got.StopSequences) != len(orig.StopSequences) || got.StopSequences[0] != orig.StopSequences[0] {
		t.Errorf("StopSequences: got %v, want %v", got.StopSequences, orig.StopSequences)
	}
	if got.SystemPrompt != orig.SystemPrompt {
		t.Errorf("SystemPrompt: got %q, want %q", got.SystemPrompt, orig.SystemPrompt)
	}
	if got.Seed != orig.Seed {
		t.Errorf("Seed: got %d, want %d", got.Seed, orig.Seed)
	}
	if got.LogProbs != orig.LogProbs {
		t.Errorf("LogProbs: got %v, want %v", got.LogProbs, orig.LogProbs)
	}
}

func TestUsageRoundTrip(t *testing.T) {
	orig := Usage{
		PromptTokens:     100,
		CompletionTokens: 50,
		TotalTokens:      150,
	}

	pu := UsageToProto(orig)
	got := UsageFromProto(pu)

	if got != orig {
		t.Errorf("usage mismatch:\n got: %+v\nwant: %+v", got, orig)
	}
}

func TestCompletionRequestRoundTrip(t *testing.T) {
	orig := CompletionRequest{
		Messages: []Message{
			{Role: "system", Content: "be helpful"},
			{Role: "user", Content: "hi"},
		},
		Config: Config{Model: "gpt-4", Temperature: 0.5},
	}

	pc := CompletionRequestToProto(orig)

	gotMsgs := make([]Message, len(pc.Messages))
	for i, pm := range pc.Messages {
		gotMsgs[i] = MessageFromProto(pm)
	}
	if len(gotMsgs) != 2 {
		t.Fatalf("messages: got %d, want 2", len(gotMsgs))
	}
	if gotMsgs[0].Role != "system" {
		t.Errorf("msg[0] role: got %q", gotMsgs[0].Role)
	}

	gotCfg := ConfigFromProto(pc.Config)
	if gotCfg.Model != "gpt-4" {
		t.Errorf("config model: got %q", gotCfg.Model)
	}
}

func TestCompletionResponseFromProto(t *testing.T) {
	// Build a proto response
	msg := MessageToProto(Message{Role: "assistant", Content: "done"})
	usage := UsageToProto(Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15})

	pr := &pb.CompleteResponse{
		Message:      msg,
		Usage:        usage,
		FinishReason: "stop",
	}

	got := CompletionResponseFromProto(pr)

	if got.FinishReason != "stop" {
		t.Errorf("finish_reason: got %q", got.FinishReason)
	}
	if got.Message.Role != "assistant" {
		t.Errorf("message.role: got %q", got.Message.Role)
	}
	if got.Usage.TotalTokens != 15 {
		t.Errorf("usage.total_tokens: got %d", got.Usage.TotalTokens)
	}
}

func TestStreamEventFromProtoToken(t *testing.T) {
	pr := &pb.StreamResponse{
		Event: &pb.StreamResponse_Token{Token: "hello"},
	}
	got := StreamEventFromProto(pr)
	if got.Type != StreamEventToken || got.Token != "hello" {
		t.Errorf("token event: got %+v", got)
	}
}

func TestStreamEventFromProtoUsage(t *testing.T) {
	u := UsageToProto(Usage{TotalTokens: 42})
	pr := &pb.StreamResponse{
		Event: &pb.StreamResponse_Usage{Usage: u},
	}
	got := StreamEventFromProto(pr)
	if got.Type != StreamEventDone || got.Usage.TotalTokens != 42 {
		t.Errorf("usage event: got %+v", got)
	}
}

func TestEmbedRequestRoundTrip(t *testing.T) {
	// string input
	orig := EmbedRequest{Input: "hello", Model: "text-embedding-ada"}
	preq := EmbedRequestToProto(orig)
	if preq.GetText() != "hello" {
		t.Errorf("text: got %q", preq.GetText())
	}

	// []string input
	orig2 := EmbedRequest{Input: []string{"a", "b"}, Model: "text-embedding-ada"}
	preq2 := EmbedRequestToProto(orig2)
	if preq2.GetTexts().GetTexts()[0] != "a" {
		t.Errorf("texts[0]: got %q", preq2.GetTexts().GetTexts()[0])
	}
}

func TestEmbedResponseFromProto(t *testing.T) {
	usage := UsageToProto(Usage{TotalTokens: 10})
	pr := &pb.EmbedResponse{
		Embeddings: []*pb.Embedding{
			{Vector: []float32{1.0, 2.0}},
			{Vector: []float32{3.0, 4.0}},
		},
		Usage: usage,
	}

	got := EmbedResponseFromProto(pr)

	if len(got.Embeddings) != 2 {
		t.Fatalf("embeddings: got %d, want 2", len(got.Embeddings))
	}
	if got.Embeddings[0][0] != 1.0 {
		t.Errorf("embedding[0][0]: got %f", got.Embeddings[0][0])
	}
	if got.Usage.TotalTokens != 10 {
		t.Errorf("usage: got %d", got.Usage.TotalTokens)
	}
}
