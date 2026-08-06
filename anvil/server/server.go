package server

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	agentpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/agent/v1"
	llmpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1"
	toolpb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/tool/v1"

	"github.com/amaan-ur-raheman/anvil/agent"
	"github.com/amaan-ur-raheman/anvil/agent/coordinator"
	"github.com/amaan-ur-raheman/anvil/llm"
	"github.com/amaan-ur-raheman/anvil/tool"
)

// AgentDispatcher dispatches tasks and returns results.
type AgentDispatcher interface {
	Dispatch(ctx context.Context, task agent.Task) error
	Collect(ctx context.Context, taskID string) (agent.Result, error)
	AgentStates() map[string]agent.AgentState
	GetAgent(name string) *coordinator.AgentEntry
}

// LLMClient wraps the LLM Provider for use in the gRPC server.
type LLMClient interface {
	Complete(ctx context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error)
	Stream(ctx context.Context, req llm.CompletionRequest) (<-chan llm.StreamEvent, error)
	Embed(ctx context.Context, req llm.EmbedRequest) (*llm.EmbedResponse, error)
}

// ToolExecutor provides tool execution and listing.
type ToolExecutor interface {
	Execute(ctx context.Context, name string, args json.RawMessage) ([]byte, error)
	Snapshot() []tool.Tool
}

// Server holds all three gRPC service implementations.
type Server struct {
	Agent *AgentService
	LLM   *LLMService
	Tool  *ToolService
}

// New creates a new Anvil gRPC server with all services.
func New(coord AgentDispatcher, llmClient LLMClient, toolExec ToolExecutor) *Server {
	return &Server{
		Agent: &AgentService{coordinator: coord},
		LLM:   &LLMService{llm: llmClient},
		Tool:  &ToolService{tools: toolExec},
	}
}

// RegisterAll registers all services on the gRPC server.
func (s *Server) RegisterAll(grpcServer *grpc.Server) {
	agentpb.RegisterAgentServiceServer(grpcServer, s.Agent)
	llmpb.RegisterLLMServiceServer(grpcServer, s.LLM)
	toolpb.RegisterToolServiceServer(grpcServer, s.Tool)
}

// --- AgentService ---

type AgentService struct {
	agentpb.UnimplementedAgentServiceServer
	coordinator AgentDispatcher
}

func (s *AgentService) Execute(req *agentpb.ExecuteRequest, stream grpc.ServerStreamingServer[agentpb.ExecuteResponse]) error {
	ctx := stream.Context()
	taskID := req.GetTaskId()
	if taskID == "" {
		taskID = fmt.Sprintf("task-%d", time.Now().UnixNano())
	}

	task := agent.Task{
		ID:      taskID,
		Type:    req.GetTaskType(),
		Payload: req.GetPayload(),
	}

	if req.GetTimeoutMs() > 0 {
		task.Timeout = time.Duration(req.GetTimeoutMs()) * time.Millisecond
	}

	if err := s.coordinator.Dispatch(ctx, task); err != nil {
		return status.Errorf(codes.Internal, "dispatch failed: %v", err)
	}

	result, err := s.coordinator.Collect(ctx, taskID)
	if err != nil {
		return status.Errorf(codes.DeadlineExceeded, "collect failed: %v", err)
	}

	return stream.Send(&agentpb.ExecuteResponse{
		TaskId:      taskID,
		TimestampMs: time.Now().UnixMilli(),
		Event: &agentpb.ExecuteResponse_Done{
			Done: &agentpb.DoneEvent{Result: result.Data},
		},
	})
}

func (s *AgentService) Cancel(ctx context.Context, req *agentpb.CancelRequest) (*agentpb.CancelResponse, error) {
	if req.GetTaskId() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "task_id is required")
	}
	// Try to collect — if task exists, we acknowledge it
	_, err := s.coordinator.Collect(ctx, req.GetTaskId())
	if err != nil {
		return &agentpb.CancelResponse{Success: false}, nil
	}
	return &agentpb.CancelResponse{Success: true}, nil
}

func (s *AgentService) Status(ctx context.Context, req *agentpb.StatusRequest) (*agentpb.StatusResponse, error) {
	if req.GetAgentName() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "agent_name is required")
	}
	states := s.coordinator.AgentStates()
	state, ok := states[req.GetAgentName()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "agent %q not found", req.GetAgentName())
	}
	return &agentpb.StatusResponse{
		AgentName: req.GetAgentName(),
		State:     fmt.Sprintf("%d", int(state)),
	}, nil
}

// --- LLMService ---

type LLMService struct {
	llmpb.UnimplementedLLMServiceServer
	llm LLMClient
}

func (s *LLMService) Complete(ctx context.Context, req *llmpb.CompleteRequest) (*llmpb.CompleteResponse, error) {
	resp, err := s.llm.Complete(ctx, llm.CompletionRequest{
		Messages: convertMessages(req.GetMessages()),
		Config:   convertConfig(req.GetConfig()),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "LLM complete failed: %v", err)
	}
	return &llmpb.CompleteResponse{
		Message:      convertMessageToProto(resp.Message),
		Usage:        convertUsageToProto(resp.Usage),
		FinishReason: resp.FinishReason,
	}, nil
}

func (s *LLMService) Stream(req *llmpb.StreamRequest, stream grpc.ServerStreamingServer[llmpb.StreamResponse]) error {
	ctx := stream.Context()
	ch, err := s.llm.Stream(ctx, llm.CompletionRequest{
		Messages: convertMessages(req.GetMessages()),
		Config:   convertConfig(req.GetConfig()),
	})
	if err != nil {
		return status.Errorf(codes.Internal, "LLM stream failed: %v", err)
	}

	for event := range ch {
		var resp llmpb.StreamResponse
		switch event.Type {
		case llm.StreamEventToken:
			resp.Event = &llmpb.StreamResponse_Token{Token: event.Token}
		case llm.StreamEventDone:
			resp.Event = &llmpb.StreamResponse_Usage{Usage: convertUsageToProto(event.Usage)}
		case llm.StreamEventError:
			return status.Errorf(codes.Internal, "stream error: %v", event.Error)
		}
		if err := stream.Send(&resp); err != nil {
			return err
		}
	}
	return nil
}

func (s *LLMService) Embed(ctx context.Context, req *llmpb.EmbedRequest) (*llmpb.EmbedResponse, error) {
	embedReq := llm.EmbedRequest{Model: req.GetModel()}
	switch input := req.GetInput().(type) {
	case *llmpb.EmbedRequest_Text:
		embedReq.Input = input.Text
	case *llmpb.EmbedRequest_Texts:
		embedReq.Input = input.Texts.Texts
	}

	resp, err := s.llm.Embed(ctx, embedReq)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "LLM embed failed: %v", err)
	}

	embeddings := make([]*llmpb.Embedding, len(resp.Embeddings))
	for i, vec := range resp.Embeddings {
		embeddings[i] = &llmpb.Embedding{Vector: vec}
	}
	return &llmpb.EmbedResponse{
		Embeddings: embeddings,
		Usage:      convertUsageToProto(resp.Usage),
	}, nil
}

// --- ToolService ---

type ToolService struct {
	toolpb.UnimplementedToolServiceServer
	tools ToolExecutor
}

func (s *ToolService) Execute(ctx context.Context, req *toolpb.ExecuteRequest) (*toolpb.ExecuteResponse, error) {
	result, err := s.tools.Execute(ctx, req.GetToolName(), json.RawMessage(req.GetArguments()))
	if err != nil {
		return &toolpb.ExecuteResponse{Result: result, IsError: true}, nil
	}
	return &toolpb.ExecuteResponse{Result: result, IsError: false}, nil
}

func (s *ToolService) List(ctx context.Context, req *toolpb.ListRequest) (*toolpb.ListResponse, error) {
	tools := s.tools.Snapshot()
	infos := make([]*toolpb.ToolInfo, len(tools))
	for i, t := range tools {
		infos[i] = &toolpb.ToolInfo{
			Name:            t.Name(),
			Description:     t.Description(),
			ParametersSchema: t.Schema(),
		}
	}
	return &toolpb.ListResponse{Tools: infos}, nil
}

func (s *ToolService) Stream(req *toolpb.StreamRequest, stream grpc.ServerStreamingServer[toolpb.StreamResponse]) error {
	ctx := stream.Context()

	if err := stream.Send(&toolpb.StreamResponse{
		Event: &toolpb.StreamResponse_Progress{Progress: "executing"},
	}); err != nil {
		return err
	}

	result, err := s.tools.Execute(ctx, req.GetToolName(), json.RawMessage(req.GetArguments()))
	if err != nil {
		return stream.Send(&toolpb.StreamResponse{
			Event: &toolpb.StreamResponse_Error{Error: err.Error()},
		})
	}
	return stream.Send(&toolpb.StreamResponse{
		Event: &toolpb.StreamResponse_Result{Result: result},
	})
}

// --- Conversion helpers ---

func convertMessages(protoMsgs []*llmpb.Message) []llm.Message {
	msgs := make([]llm.Message, len(protoMsgs))
	for i, m := range protoMsgs {
		msgs[i] = llm.Message{
			Role:    m.GetRole(),
			Content: convertContentBlocks(m.GetContent()),
		}
	}
	return msgs
}

func convertContentBlocks(blocks []*llmpb.ContentBlock) []llm.ContentBlock {
	result := make([]llm.ContentBlock, len(blocks))
	for i, b := range blocks {
		result[i] = llm.ContentBlock{Type: b.GetType(), Text: b.GetText()}
	}
	return result
}

func convertConfig(c *llmpb.Config) llm.Config {
	if c == nil {
		return llm.Config{}
	}
	return llm.Config{
		Model:            c.GetModel(),
		Temperature:      float32(c.GetTemperature()),
		MaxTokens:        int(c.GetMaxTokens()),
		TopP:             float32(c.GetTopP()),
		StopSequences:    c.GetStopSequences(),
		FrequencyPenalty: float32(c.GetFrequencyPenalty()),
		PresencePenalty:  float32(c.GetPresencePenalty()),
		SystemPrompt:     c.GetSystemPrompt(),
	}
}

func convertMessageToProto(m llm.Message) *llmpb.Message {
	var content []*llmpb.ContentBlock
	if blocks, ok := m.Content.([]llm.ContentBlock); ok {
		content = make([]*llmpb.ContentBlock, len(blocks))
		for i, b := range blocks {
			content[i] = &llmpb.ContentBlock{Type: b.Type, Text: b.Text}
		}
	} else if s, ok := m.Content.(string); ok {
		content = []*llmpb.ContentBlock{{Type: "text", Text: s}}
	}
	return &llmpb.Message{Role: m.Role, Content: content}
}

func convertUsageToProto(u llm.Usage) *llmpb.Usage {
	return &llmpb.Usage{
		PromptTokens:     int32(u.PromptTokens),
		CompletionTokens: int32(u.CompletionTokens),
		TotalTokens:      int32(u.TotalTokens),
	}
}
