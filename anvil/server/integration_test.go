package server

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	agentpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/agent/v1"
	llmpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1"
	toolpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/tool/v1"

	"github.com/amaan-ur-raheman/anvil/agent"
	"github.com/amaan-ur-raheman/anvil/agent/coordinator"
	"github.com/amaan-ur-raheman/anvil/llm"
	"github.com/amaan-ur-raheman/anvil/tool"
)

// --- Test helpers ---

func startTestServer(t *testing.T, coord AgentDispatcher, llmClient LLMClient, toolExec ToolExecutor) (string, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	grpcServer := grpc.NewServer()
	srv := New(coord, llmClient, toolExec)
	srv.RegisterAll(grpcServer)

	go func() {
		if err := grpcServer.Serve(lis); err != nil {
			// Server stopped
		}
	}()

	return lis.Addr().String(), func() {
		grpcServer.GracefulStop()
	}
}

func dial(t *testing.T, addr string) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

// --- Mocks ---

type integrationDispatcher struct {
	agents map[string]*agent.Agent
	states map[string]agent.AgentState
}

func newIntegrationDispatcher() *integrationDispatcher {
	return &integrationDispatcher{
		agents: make(map[string]*agent.Agent),
		states: make(map[string]agent.AgentState),
	}
}

func (d *integrationDispatcher) Dispatch(ctx context.Context, task agent.Task) error {
	if task.ReplyTo == nil {
		task.ReplyTo = make(chan agent.Result, 1)
	}
	// Find agent by task type
	for _, a := range d.agents {
		select {
		case a.Inbox <- task:
			d.states[a.Name] = agent.AgentProcessing
			return nil
		default:
		}
	}
	return nil
}

func (d *integrationDispatcher) Collect(ctx context.Context, taskID string) (agent.Result, error) {
	// Simulate collecting from a completed agent
	select {
	case <-ctx.Done():
		return agent.Result{}, ctx.Err()
	case <-time.After(50 * time.Millisecond):
		d.states["test-agent"] = agent.AgentDone
		return agent.Result{TaskID: taskID, Data: []byte("integration result")}, nil
	}
}

func (d *integrationDispatcher) AgentStates() map[string]agent.AgentState {
	return d.states
}

func (d *integrationDispatcher) GetAgent(name string) *coordinator.AgentEntry {
	return nil
}

type integrationLLM struct {
	completeErr error
	streamErr   error
	embedErr    error
}

func (l *integrationLLM) Complete(ctx context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error) {
	if l.completeErr != nil {
		return nil, l.completeErr
	}
	return &llm.CompletionResponse{
		Message:      llm.Message{Role: "assistant", Content: "integration response"},
		Usage:        llm.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
		FinishReason: "stop",
	}, nil
}

func (l *integrationLLM) Stream(ctx context.Context, req llm.CompletionRequest) (<-chan llm.StreamEvent, error) {
	if l.streamErr != nil {
		return nil, l.streamErr
	}
	ch := make(chan llm.StreamEvent, 4)
	ch <- llm.StreamEvent{Type: llm.StreamEventToken, Token: "Hello"}
	ch <- llm.StreamEvent{Type: llm.StreamEventToken, Token: ", "}
	ch <- llm.StreamEvent{Type: llm.StreamEventToken, Token: "world!"}
	ch <- llm.StreamEvent{Type: llm.StreamEventDone, Usage: llm.Usage{TotalTokens: 15}}
	close(ch)
	return ch, nil
}

func (l *integrationLLM) Embed(ctx context.Context, req llm.EmbedRequest) (*llm.EmbedResponse, error) {
	if l.embedErr != nil {
		return nil, l.embedErr
	}
	return &llm.EmbedResponse{
		Embeddings: [][]float32{{0.1, 0.2, 0.3, 0.4}},
		Usage:      llm.Usage{PromptTokens: 5, TotalTokens: 5},
	}, nil
}

type integrationToolExec struct {
	executeErr error
}

func (e *integrationToolExec) Execute(ctx context.Context, name string, args json.RawMessage) ([]byte, error) {
	if e.executeErr != nil {
		return nil, e.executeErr
	}
	return []byte(`{"echo":"` + name + `","args":` + string(args) + `}`), nil
}

func (e *integrationToolExec) Snapshot() []tool.Tool {
	return []tool.Tool{&echoTool{}}
}

type echoTool struct{}

func (e *echoTool) Name() string        { return "echo" }
func (e *echoTool) Description() string { return "Echoes input" }
func (e *echoTool) Schema() []byte      { return []byte(`{"type":"object","properties":{"msg":{"type":"string"}}}`) }
func (e *echoTool) Execute(ctx context.Context, args json.RawMessage) ([]byte, error) {
	return args, nil
}

// --- AgentService Integration Tests ---

func TestIntegration_AgentExecute(t *testing.T) {
	disp := newIntegrationDispatcher()
	addr, cleanup := startTestServer(t, disp, &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := agentpb.NewAgentServiceClient(conn)
	stream, err := client.Execute(context.Background(), &agentpb.ExecuteRequest{
		TaskId:   "integ-1",
		TaskType: "code",
		Payload:  []byte("write tests"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Should receive at least one event
	resp, err := stream.Recv()
	if err != nil {
		t.Fatalf("expected event, got error: %v", err)
	}
	if resp.TaskId != "integ-1" {
		t.Fatalf("expected task id integ-1, got %s", resp.TaskId)
	}
}

func TestIntegration_AgentStatus(t *testing.T) {
	disp := newIntegrationDispatcher()
	disp.states["coder"] = agent.AgentIdle
	addr, cleanup := startTestServer(t, disp, &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := agentpb.NewAgentServiceClient(conn)
	resp, err := client.Status(context.Background(), &agentpb.StatusRequest{AgentName: "coder"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.AgentName != "coder" {
		t.Fatalf("expected coder, got %s", resp.AgentName)
	}
}

func TestIntegration_AgentStatus_NotFound(t *testing.T) {
	disp := newIntegrationDispatcher()
	addr, cleanup := startTestServer(t, disp, &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := agentpb.NewAgentServiceClient(conn)
	_, err := client.Status(context.Background(), &agentpb.StatusRequest{AgentName: "ghost"})
	if err == nil {
		t.Fatal("expected error for missing agent")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
}

// --- LLMService Integration Tests ---

func TestIntegration_LLMComplete(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := llmpb.NewLLMServiceClient(conn)
	resp, err := client.Complete(context.Background(), &llmpb.CompleteRequest{
		Messages: []*llmpb.Message{
			{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "Hello"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.FinishReason != "stop" {
		t.Fatalf("expected stop, got %s", resp.FinishReason)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Fatalf("expected 15 tokens, got %d", resp.Usage.TotalTokens)
	}
}

func TestIntegration_LLMComplete_Error(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(),
		&integrationLLM{completeErr: status.Error(codes.ResourceExhausted, "rate limited")},
		&integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := llmpb.NewLLMServiceClient(conn)
	_, err := client.Complete(context.Background(), &llmpb.CompleteRequest{
		Messages: []*llmpb.Message{{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "Hi"}}}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Internal {
		t.Fatalf("expected Internal (wrapped), got %v", err)
	}
}

func TestIntegration_LLMStream(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := llmpb.NewLLMServiceClient(conn)
	stream, err := client.Stream(context.Background(), &llmpb.StreamRequest{
		Messages: []*llmpb.Message{
			{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "Tell me a story"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var tokens []string
	var gotUsage bool
	for {
		resp, err := stream.Recv()
		if err != nil {
			break
		}
		if tok := resp.GetToken(); tok != "" {
			tokens = append(tokens, tok)
		}
		if u := resp.GetUsage(); u != nil {
			gotUsage = true
		}
	}

	if len(tokens) != 3 {
		t.Fatalf("expected 3 tokens, got %d", len(tokens))
	}
	expected := "Hello, world!"
	got := ""
	for _, tok := range tokens {
		got += tok
	}
	if got != expected {
		t.Fatalf("expected %q, got %q", expected, got)
	}
	if !gotUsage {
		t.Fatal("expected usage event")
	}
}

func TestIntegration_LLMStream_Error(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(),
		&integrationLLM{streamErr: status.Error(codes.Internal, "model overloaded")},
		&integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := llmpb.NewLLMServiceClient(conn)
	stream, err := client.Stream(context.Background(), &llmpb.StreamRequest{
		Messages: []*llmpb.Message{{Role: "user", Content: []*llmpb.ContentBlock{{Type: "text", Text: "Hi"}}}},
	})
	if err != nil {
		// Error at stream creation
		return
	}
	// Error on first Recv
	_, err = stream.Recv()
	if err == nil {
		t.Fatal("expected error on stream")
	}
}

func TestIntegration_LLMEmbed(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := llmpb.NewLLMServiceClient(conn)
	resp, err := client.Embed(context.Background(), &llmpb.EmbedRequest{
		Input: &llmpb.EmbedRequest_Text{Text: "hello world"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Embeddings) != 1 {
		t.Fatalf("expected 1 embedding, got %d", len(resp.Embeddings))
	}
	if len(resp.Embeddings[0].Vector) != 4 {
		t.Fatalf("expected 4 dims, got %d", len(resp.Embeddings[0].Vector))
	}
}

func TestIntegration_LLMEmbed_Error(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(),
		&integrationLLM{embedErr: status.Error(codes.InvalidArgument, "bad input")},
		&integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := llmpb.NewLLMServiceClient(conn)
	_, err := client.Embed(context.Background(), &llmpb.EmbedRequest{
		Input: &llmpb.EmbedRequest_Text{Text: ""},
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

// --- ToolService Integration Tests ---

func TestIntegration_ToolExecute(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := toolpb.NewToolServiceClient(conn)
	resp, err := client.Execute(context.Background(), &toolpb.ExecuteRequest{
		ToolName:  "echo",
		Arguments: []byte(`{"msg":"hello"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.IsError {
		t.Fatal("expected no error")
	}
}

func TestIntegration_ToolExecute_Error(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{},
		&integrationToolExec{executeErr: status.Error(codes.Internal, "tool crashed")})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := toolpb.NewToolServiceClient(conn)
	resp, err := client.Execute(context.Background(), &toolpb.ExecuteRequest{
		ToolName: "crasher",
	})
	if err != nil {
		t.Fatal(err) // tool errors are in the response, not gRPC error
	}
	if !resp.IsError {
		t.Fatal("expected error flag")
	}
}

func TestIntegration_ToolList(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := toolpb.NewToolServiceClient(conn)
	resp, err := client.List(context.Background(), &toolpb.ListRequest{})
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

func TestIntegration_ToolStream(t *testing.T) {
	addr, cleanup := startTestServer(t, newIntegrationDispatcher(), &integrationLLM{}, &integrationToolExec{})
	defer cleanup()

	conn := dial(t, addr)
	defer conn.Close()

	client := toolpb.NewToolServiceClient(conn)
	stream, err := client.Stream(context.Background(), &toolpb.StreamRequest{
		ToolName:  "echo",
		Arguments: []byte(`{"msg":"hi"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	var events []*toolpb.StreamResponse
	for {
		resp, err := stream.Recv()
		if err != nil {
			break
		}
		events = append(events, resp)
	}

	// Should have progress + result
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
}
