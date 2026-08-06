package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	agentpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/agent/v1"
	llmpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1"
	toolpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/tool/v1"

	"github.com/amaan-ur-raheman/anvil/agent"
	"github.com/amaan-ur-raheman/anvil/agent/coordinator"
	"github.com/amaan-ur-raheman/anvil/llm"
	"github.com/amaan-ur-raheman/anvil/tool"
)

// --- Mock AgentDispatcher ---

type mockDispatcher struct {
	dispatchFn func(ctx context.Context, task agent.Task) error
	collectFn  func(ctx context.Context, taskID string) (agent.Result, error)
	states     map[string]agent.AgentState
}

func (m *mockDispatcher) Dispatch(ctx context.Context, task agent.Task) error {
	if m.dispatchFn != nil {
		return m.dispatchFn(ctx, task)
	}
	return nil
}

func (m *mockDispatcher) Collect(ctx context.Context, taskID string) (agent.Result, error) {
	if m.collectFn != nil {
		return m.collectFn(ctx, taskID)
	}
	return agent.Result{TaskID: taskID, Data: []byte("ok")}, nil
}

func (m *mockDispatcher) AgentStates() map[string]agent.AgentState {
	if m.states != nil {
		return m.states
	}
	return map[string]agent.AgentState{"test-agent": agent.AgentIdle}
}

func (m *mockDispatcher) GetAgent(name string) *coordinator.AgentEntry {
	return nil
}

// --- Mock LLMClient ---

type mockLLMClient struct {
	completeFn func(ctx context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error)
	streamFn   func(ctx context.Context, req llm.CompletionRequest) (<-chan llm.StreamEvent, error)
	embedFn    func(ctx context.Context, req llm.EmbedRequest) (*llm.EmbedResponse, error)
}

func (m *mockLLMClient) Complete(ctx context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error) {
	if m.completeFn != nil {
		return m.completeFn(ctx, req)
	}
	return &llm.CompletionResponse{
		Message:      llm.Message{Role: "assistant", Content: "hello"},
		Usage:        llm.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
		FinishReason: "stop",
	}, nil
}

func (m *mockLLMClient) Stream(ctx context.Context, req llm.CompletionRequest) (<-chan llm.StreamEvent, error) {
	if m.streamFn != nil {
		return m.streamFn(ctx, req)
	}
	ch := make(chan llm.StreamEvent, 3)
	ch <- llm.StreamEvent{Type: llm.StreamEventToken, Token: "hello"}
	ch <- llm.StreamEvent{Type: llm.StreamEventToken, Token: " world"}
	ch <- llm.StreamEvent{Type: llm.StreamEventDone, Usage: llm.Usage{TotalTokens: 15}}
	close(ch)
	return ch, nil
}

func (m *mockLLMClient) Embed(ctx context.Context, req llm.EmbedRequest) (*llm.EmbedResponse, error) {
	if m.embedFn != nil {
		return m.embedFn(ctx, req)
	}
	return &llm.EmbedResponse{
		Embeddings: [][]float32{{0.1, 0.2, 0.3}},
		Usage:      llm.Usage{PromptTokens: 5, TotalTokens: 5},
	}, nil
}

// --- Mock ToolExecutor ---

type mockToolExec struct {
	executeFn func(ctx context.Context, name string, args json.RawMessage) ([]byte, error)
	tools     []tool.Tool
}

func (m *mockToolExec) Execute(ctx context.Context, name string, args json.RawMessage) ([]byte, error) {
	if m.executeFn != nil {
		return m.executeFn(ctx, name, args)
	}
	return []byte(`{"result":"ok"}`), nil
}

func (m *mockToolExec) Snapshot() []tool.Tool {
	if m.tools != nil {
		return m.tools
	}
	return nil
}

// --- Mock streaming types ---

type mockStream[T any] struct {
	sent   []*T
	ctx    context.Context
	err    error
}

func (s *mockStream[T]) Send(msg *T) error {
	s.sent = append(s.sent, msg)
	return nil
}

func (s *mockStream[T]) Context() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

func (s *mockStream[T]) SendHeader(md metadata.MD) error { return nil }
func (s *mockStream[T]) SetHeader(md metadata.MD) error  { return nil }
func (s *mockStream[T]) SetTrailer(metadata.MD)          {}
func (s *mockStream[T]) SendMsg(m interface{}) error     { return nil }
func (s *mockStream[T]) RecvMsg(m interface{}) error     { return nil }

// --- AgentService Tests ---

func TestAgentExecute_Success(t *testing.T) {
	disp := &mockDispatcher{}
	svc := &AgentService{coordinator: disp}

	stream := &mockStream[agentpb.ExecuteResponse]{}
	req := &agentpb.ExecuteRequest{
		TaskId:   "t1",
		TaskType: "code",
		Payload:  []byte("write hello world"),
	}

	err := svc.Execute(req, stream)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if len(stream.sent) != 1 {
		t.Fatalf("expected 1 event, got %d", len(stream.sent))
	}
	done := stream.sent[0].GetDone()
	if done == nil {
		t.Fatal("expected DoneEvent")
	}
	if string(done.Result) != "ok" {
		t.Fatalf("expected result 'ok', got '%s'", string(done.Result))
	}
}

func TestAgentExecute_DispatchError(t *testing.T) {
	disp := &mockDispatcher{
		dispatchFn: func(ctx context.Context, task agent.Task) error {
			return errors.New("no agent available")
		},
	}
	svc := &AgentService{coordinator: disp}

	stream := &mockStream[agentpb.ExecuteResponse]{}
	req := &agentpb.ExecuteRequest{TaskId: "t1", TaskType: "unknown"}

	err := svc.Execute(req, stream)
	if err == nil {
		t.Fatal("expected error")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Internal {
		t.Fatalf("expected Internal, got %v", err)
	}
}

func TestAgentExecute_GeneratesTaskID(t *testing.T) {
	var receivedID string
	disp := &mockDispatcher{
		dispatchFn: func(ctx context.Context, task agent.Task) error {
			receivedID = task.ID
			return nil
		},
	}
	svc := &AgentService{coordinator: disp}

	stream := &mockStream[agentpb.ExecuteResponse]{}
	req := &agentpb.ExecuteRequest{TaskType: "code"} // no task_id

	if err := svc.Execute(req, stream); err != nil {
		t.Fatal(err)
	}
	if receivedID == "" {
		t.Fatal("expected task ID to be generated")
	}
}

func TestAgentStatus_Success(t *testing.T) {
	disp := &mockDispatcher{
		states: map[string]agent.AgentState{
			"coder": agent.AgentProcessing,
		},
	}
	svc := &AgentService{coordinator: disp}

	resp, err := svc.Status(context.Background(), &agentpb.StatusRequest{AgentName: "coder"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.State == "" {
		t.Fatal("expected state")
	}
}

func TestAgentStatus_NotFound(t *testing.T) {
	disp := &mockDispatcher{states: map[string]agent.AgentState{}}
	svc := &AgentService{coordinator: disp}

	_, err := svc.Status(context.Background(), &agentpb.StatusRequest{AgentName: "ghost"})
	if err == nil {
		t.Fatal("expected error")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
}

func TestAgentCancel_EmptyTaskID(t *testing.T) {
	svc := &AgentService{coordinator: &mockDispatcher{}}
	_, err := svc.Cancel(context.Background(), &agentpb.CancelRequest{})
	if err == nil {
		t.Fatal("expected error for empty task_id")
	}
}

// --- LLMService Tests ---

func TestLLMComplete_Success(t *testing.T) {
	llmClient := &mockLLMClient{}
	svc := &LLMService{llm: llmClient}

	resp, err := svc.Complete(context.Background(), &llmpb.CompleteRequest{
		Messages: []*llmpb.Message{{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "hi"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.FinishReason != "stop" {
		t.Fatalf("expected stop, got %s", resp.FinishReason)
	}
}

func TestLLMComplete_Error(t *testing.T) {
	llmClient := &mockLLMClient{
		completeFn: func(ctx context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error) {
			return nil, errors.New("rate limited")
		},
	}
	svc := &LLMService{llm: llmClient}

	_, err := svc.Complete(context.Background(), &llmpb.CompleteRequest{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestLLMStream_Success(t *testing.T) {
	llmClient := &mockLLMClient{}
	svc := &LLMService{llm: llmClient}

	stream := &mockStream[llmpb.StreamResponse]{}
	req := &llmpb.StreamRequest{
		Messages: []*llmpb.Message{{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "hi"}}}},
	}

	if err := svc.Stream(req, stream); err != nil {
		t.Fatal(err)
	}
	if len(stream.sent) != 3 {
		t.Fatalf("expected 3 events, got %d", len(stream.sent))
	}
	// First two should be tokens
	if stream.sent[0].GetToken() != "hello" {
		t.Fatalf("expected 'hello', got %s", stream.sent[0].GetToken())
	}
}

func TestLLMEmbed_Success(t *testing.T) {
	llmClient := &mockLLMClient{}
	svc := &LLMService{llm: llmClient}

	resp, err := svc.Embed(context.Background(), &llmpb.EmbedRequest{
		Input: &llmpb.EmbedRequest_Text{Text: "hello world"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Embeddings) != 1 {
		t.Fatalf("expected 1 embedding, got %d", len(resp.Embeddings))
	}
}

func TestLLMEmbed_Texts(t *testing.T) {
	llmClient := &mockLLMClient{}
	svc := &LLMService{llm: llmClient}

	resp, err := svc.Embed(context.Background(), &llmpb.EmbedRequest{
		Input: &llmpb.EmbedRequest_Texts{Texts: &llmpb.Texts{Texts: []string{"a", "b"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Embeddings) != 1 {
		t.Fatalf("expected 1 embedding, got %d", len(resp.Embeddings))
	}
}

// --- ToolService Tests ---

func TestToolExecute_Success(t *testing.T) {
	toolExec := &mockToolExec{}
	svc := &ToolService{tools: toolExec}

	resp, err := svc.Execute(context.Background(), &toolpb.ExecuteRequest{
		ToolName:  "echo",
		Arguments: []byte(`{"msg":"hi"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.IsError {
		t.Fatal("expected no error")
	}
}

func TestToolExecute_Error(t *testing.T) {
	toolExec := &mockToolExec{
		executeFn: func(ctx context.Context, name string, args json.RawMessage) ([]byte, error) {
			return []byte(`{"code":"FAIL"}`), errors.New("tool failed")
		},
	}
	svc := &ToolService{tools: toolExec}

	resp, err := svc.Execute(context.Background(), &toolpb.ExecuteRequest{ToolName: "fail"})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.IsError {
		t.Fatal("expected error flag")
	}
}

func TestToolList_Success(t *testing.T) {
	toolExec := &mockToolExec{
		tools: []tool.Tool{&fakeTool{name: "echo", desc: "echoes input"}},
	}
	svc := &ToolService{tools: toolExec}

	resp, err := svc.List(context.Background(), &toolpb.ListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(resp.Tools))
	}
	if resp.Tools[0].Name != "echo" {
		t.Fatalf("expected echo, got %s", resp.Tools[0].Name)
	}
}

func TestToolStream_Success(t *testing.T) {
	toolExec := &mockToolExec{}
	svc := &ToolService{tools: toolExec}

	stream := &mockStream[toolpb.StreamResponse]{}
	req := &toolpb.StreamRequest{ToolName: "echo", Arguments: []byte(`{}`)}

	if err := svc.Stream(req, stream); err != nil {
		t.Fatal(err)
	}
	if len(stream.sent) != 2 { // progress + result
		t.Fatalf("expected 2 events, got %d", len(stream.sent))
	}
}

func TestToolStream_Error(t *testing.T) {
	toolExec := &mockToolExec{
		executeFn: func(ctx context.Context, name string, args json.RawMessage) ([]byte, error) {
			return nil, errors.New("timeout")
		},
	}
	svc := &ToolService{tools: toolExec}

	stream := &mockStream[toolpb.StreamResponse]{}
	req := &toolpb.StreamRequest{ToolName: "slow"}

	err := svc.Stream(req, stream)
	if err != nil {
		t.Fatal(err)
	}
	// Should have progress + error
	if len(stream.sent) != 2 {
		t.Fatalf("expected 2 events, got %d", len(stream.sent))
	}
}

// --- fakeTool for List test ---

type fakeTool struct {
	name string
	desc string
}

func (f *fakeTool) Name() string        { return f.name }
func (f *fakeTool) Description() string { return f.desc }
func (f *fakeTool) Schema() []byte      { return []byte(`{}`) }
func (f *fakeTool) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	return []byte("ok"), nil
}

// --- Conversion round-trip tests ---

func TestConvertMessages_RoundTrip(t *testing.T) {
	proto := []*llmpb.Message{
		{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "hello"}}},
	}
	domain := convertMessages(proto)
	if len(domain) != 1 {
		t.Fatalf("expected 1, got %d", len(domain))
	}
	if domain[0].Role != "user" {
		t.Fatalf("expected user, got %s", domain[0].Role)
	}
}

func TestConvertConfig_RoundTrip(t *testing.T) {
	proto := &llmpb.Config{Model: "gpt-4", Temperature: 0.7}
	domain := convertConfig(proto)
	if domain.Model != "gpt-4" {
		t.Fatalf("expected gpt-4, got %s", domain.Model)
	}
	if domain.Temperature != 0.7 {
		t.Fatalf("expected 0.7, got %f", domain.Temperature)
	}
}

func TestConvertUsage_RoundTrip(t *testing.T) {
	domain := llm.Usage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30}
	proto := convertUsageToProto(domain)
	if proto.PromptTokens != 10 {
		t.Fatalf("expected 10, got %d", proto.PromptTokens)
	}
}
