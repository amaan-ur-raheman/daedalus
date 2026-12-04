package agent

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	anvilllm "github.com/amaan-ur-raheman/anvil/llm"

	"github.com/amaan-ur-raheman/daedalus/services/daedalus/memory"
	"github.com/amaan-ur-raheman/daedalus/services/daedalus/store"
)

// scriptedLLM answers the planner with a fixed plan and records step prompts.
type scriptedLLM struct {
	plan    string
	output  string
	prompts []string
}

func (s *scriptedLLM) Complete(_ context.Context, req anvilllm.CompletionRequest) (*anvilllm.CompletionResponse, error) {
	prompt, _ := req.Messages[len(req.Messages)-1].Content.(string)
	if strings.HasPrefix(prompt, "You are ") {
		s.prompts = append(s.prompts, prompt)
		return &anvilllm.CompletionResponse{Message: anvilllm.Message{Content: s.output}}, nil
	}
	return &anvilllm.CompletionResponse{Message: anvilllm.Message{Content: s.plan}}, nil
}
func (s *scriptedLLM) Stream(context.Context, anvilllm.CompletionRequest) (<-chan anvilllm.StreamEvent, error) {
	return nil, nil
}
func (s *scriptedLLM) Embed(context.Context, anvilllm.EmbedRequest) (*anvilllm.EmbedResponse, error) {
	return nil, nil
}

// topicEmbedder puts anything about migrations in one direction, everything else in another.
type topicEmbedder struct{}

func (topicEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	if strings.Contains(strings.ToLower(text), "migrat") {
		return []float64{1, 0}, nil
	}
	return []float64{0, 1}, nil
}

func TestExecutorRecallsMemoryFromEarlierTasks(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/t.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	mem := memory.Open(st.DB()).WithEmbedder(topicEmbedder{})
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	noop := func(string, string, interface{}) {}

	// Task A: two steps; its own output must not come back as "memory" within the same task.
	llmA := &scriptedLLM{
		plan:   `{"steps":[{"id":"s1","agent":"architect","description":"Design schema migrations"},{"id":"s2","agent":"architect","description":"Review migrations","depends_on":["s1"]}]}`,
		output: "Use goose for migrations",
	}
	st.CreateTask("a", "set up db")
	if err := NewExecutor(st, llmA, "m", noop, logger).WithMemory(mem).Run(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	for _, p := range llmA.prompts {
		if strings.Contains(p, "Relevant memory") {
			t.Fatalf("task recalled its own steps:\n%s", p)
		}
	}

	// Task B: a related step should see task A's decision.
	llmB := &scriptedLLM{
		plan:   `{"steps":[{"id":"s1","agent":"architect","description":"Add a migration for users"}]}`,
		output: "done",
	}
	st.CreateTask("b", "add users table")
	if err := NewExecutor(st, llmB, "m", noop, logger).WithMemory(mem).Run(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	if len(llmB.prompts) != 1 || !strings.Contains(llmB.prompts[0], "Use goose for migrations") {
		t.Fatalf("expected task A's memory in task B's prompt, got:\n%v", llmB.prompts)
	}
}
