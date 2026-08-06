package llm

import (
	pb "github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1"
)

// --- Message ---

func MessageToProto(m Message) *pb.Message {
	pm := &pb.Message{
		Role: m.Role,
	}

	switch c := m.Content.(type) {
	case string:
		pm.Content = []*pb.ContentBlock{{Type: "text", Text: c}}
	case []ContentBlock:
		pm.Content = make([]*pb.ContentBlock, len(c))
		for i, cb := range c {
			pm.Content[i] = ContentBlockToProto(cb)
		}
	}

	return pm
}

func MessageFromProto(pm *pb.Message) Message {
	m := Message{
		Role: pm.Role,
	}

	blocks := make([]ContentBlock, len(pm.Content))
	for i, pcb := range pm.Content {
		blocks[i] = ContentBlockFromProto(pcb)
	}
	m.Content = blocks

	return m
}

// --- ContentBlock ---

func ContentBlockToProto(cb ContentBlock) *pb.ContentBlock {
	return &pb.ContentBlock{
		Type: cb.Type,
		Text: cb.Text,
	}
}

func ContentBlockFromProto(pcb *pb.ContentBlock) ContentBlock {
	cb := ContentBlock{
		Type: pcb.Type,
		Text: pcb.Text,
	}
	return cb
}

// --- Config ---

func ConfigToProto(c Config) *pb.Config {
	return &pb.Config{
		Model:            c.Model,
		Temperature:      c.Temperature,
		MaxTokens:        int32(c.MaxTokens),
		TopP:             c.TopP,
		StopSequences:    c.StopSequences,
		FrequencyPenalty: c.FrequencyPenalty,
		PresencePenalty:  c.PresencePenalty,
		SystemPrompt:     c.SystemPrompt,
		ResponseFormat:   c.ResponseFormat,
		Seed:             c.Seed,
		LogProbs:         c.LogProbs,
	}
}

func ConfigFromProto(pc *pb.Config) Config {
	return Config{
		Model:            pc.Model,
		Temperature:      pc.Temperature,
		MaxTokens:        int(pc.MaxTokens),
		TopP:             pc.TopP,
		StopSequences:    pc.StopSequences,
		FrequencyPenalty: pc.FrequencyPenalty,
		PresencePenalty:  pc.PresencePenalty,
		SystemPrompt:     pc.SystemPrompt,
		ResponseFormat:   pc.ResponseFormat,
		Seed:             pc.Seed,
		LogProbs:         pc.LogProbs,
	}
}

// --- Usage ---

func UsageToProto(u Usage) *pb.Usage {
	return &pb.Usage{
		PromptTokens:     int32(u.PromptTokens),
		CompletionTokens: int32(u.CompletionTokens),
		TotalTokens:      int32(u.TotalTokens),
	}
}

func UsageFromProto(pu *pb.Usage) Usage {
	return Usage{
		PromptTokens:     int(pu.PromptTokens),
		CompletionTokens: int(pu.CompletionTokens),
		TotalTokens:      int(pu.TotalTokens),
	}
}

// --- CompletionRequest/Response ---

func CompletionRequestToProto(cr CompletionRequest) *pb.CompleteRequest {
	msgs := make([]*pb.Message, len(cr.Messages))
	for i, m := range cr.Messages {
		msgs[i] = MessageToProto(m)
	}
	return &pb.CompleteRequest{
		Messages: msgs,
		Config:   ConfigToProto(cr.Config),
	}
}

func CompletionResponseFromProto(pr *pb.CompleteResponse) CompletionResponse {
	cr := CompletionResponse{
		FinishReason: pr.FinishReason,
	}
	if pr.Message != nil {
		cr.Message = MessageFromProto(pr.Message)
	}
	if pr.Usage != nil {
		cr.Usage = UsageFromProto(pr.Usage)
	}
	return cr
}

// --- StreamRequest/Response ---

func StreamRequestToProto(cr CompletionRequest) *pb.StreamRequest {
	msgs := make([]*pb.Message, len(cr.Messages))
	for i, m := range cr.Messages {
		msgs[i] = MessageToProto(m)
	}
	return &pb.StreamRequest{
		Messages: msgs,
		Config:   ConfigToProto(cr.Config),
	}
}

func StreamEventFromProto(pr *pb.StreamResponse) StreamEvent {
	switch e := pr.Event.(type) {
	case *pb.StreamResponse_Token:
		return StreamEvent{Type: StreamEventToken, Token: e.Token}
	case *pb.StreamResponse_Usage:
		return StreamEvent{Type: StreamEventDone, Usage: UsageFromProto(e.Usage)}
	}
	return StreamEvent{Type: StreamEventDone}
}

// --- EmbedRequest/Response ---

func EmbedRequestToProto(er EmbedRequest) *pb.EmbedRequest {
	preq := &pb.EmbedRequest{Model: er.Model}
	switch input := er.Input.(type) {
	case string:
		preq.Input = &pb.EmbedRequest_Text{Text: input}
	case []string:
		preq.Input = &pb.EmbedRequest_Texts{Texts: &pb.Texts{Texts: input}}
	}
	return preq
}

func EmbedResponseFromProto(pr *pb.EmbedResponse) EmbedResponse {
	er := EmbedResponse{}
	if pr.Usage != nil {
		er.Usage = UsageFromProto(pr.Usage)
	}
	er.Embeddings = make([][]float32, len(pr.Embeddings))
	for i, pe := range pr.Embeddings {
		er.Embeddings[i] = pe.Vector
	}
	return er
}
