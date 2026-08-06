package litellm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/amaan-ur-raheman/anvil/llm"
)

// Provider implements llm.Provider by calling a LiteLLM proxy over HTTP.
// The proxy exposes an OpenAI-compatible API.
type Provider struct {
	config Config
	client *http.Client
}

// New creates a new LiteLLM provider with the given config.
func New(config Config) *Provider {
	return &Provider{
		config: config,
		client: &http.Client{},
	}
}

// openaiMessage mirrors the OpenAI chat message format for JSON marshaling.
type openaiMessage struct {
	Role       string            `json:"role"`
	Content    interface{}       `json:"content,omitempty"`
	Name       string            `json:"name,omitempty"`
	ToolCalls  []openaiToolCall  `json:"tool_calls,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
}

type openaiToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function openaiFunction   `json:"function"`
}

type openaiFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// openaiRequest mirrors the OpenAI chat completion request.
type openaiRequest struct {
	Model            string            `json:"model"`
	Messages         []openaiMessage   `json:"messages"`
	Temperature      float32           `json:"temperature,omitempty"`
	MaxTokens        int               `json:"max_tokens,omitempty"`
	TopP             float32           `json:"top_p,omitempty"`
	Stop             []string          `json:"stop,omitempty"`
	FrequencyPenalty float32           `json:"frequency_penalty,omitempty"`
	PresencePenalty  float32           `json:"presence_penalty,omitempty"`
	Stream           bool              `json:"stream,omitempty"`
	Seed             int64             `json:"seed,omitempty"`
	ResponseFormat   *responseFormat   `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

// openaiResponse mirrors the OpenAI chat completion response.
type openaiResponse struct {
	ID      string             `json:"id"`
	Choices []openaiChoice     `json:"choices"`
	Usage   openaiUsage        `json:"usage"`
}

type openaiChoice struct {
	Index        int              `json:"index"`
	Message      openaiMessage    `json:"message"`
	FinishReason string           `json:"finish_reason"`
}

type openaiUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// openaiStreamChunk mirrors the OpenAI streaming response chunk.
type openaiStreamChunk struct {
	ID      string             `json:"id"`
	Choices []openaiStreamChoice `json:"choices"`
	Usage   *openaiUsage       `json:"usage,omitempty"`
}

type openaiStreamChoice struct {
	Index        int              `json:"index"`
	Delta        openaiDelta      `json:"delta"`
	FinishReason *string          `json:"finish_reason"`
}

type openaiDelta struct {
	Role    string            `json:"role,omitempty"`
	Content string            `json:"content,omitempty"`
}

// openaiEmbedRequest mirrors the OpenAI embedding request.
type openaiEmbedRequest struct {
	Model string      `json:"model"`
	Input interface{} `json:"input"`
}

// openaiEmbedResponse mirrors the OpenAI embedding response.
type openaiEmbedResponse struct {
	Data  []openaiEmbedding `json:"data"`
	Usage openaiUsage       `json:"usage"`
}

type openaiEmbedding struct {
	Embedding []float32 `json:"embedding"`
	Index     int       `json:"index"`
}

// toOpenaiMessages converts llm messages to OpenAI format.
func toOpenaiMessages(messages []llm.Message, systemPrompt string) []openaiMessage {
	var out []openaiMessage

	if systemPrompt != "" {
		out = append(out, openaiMessage{Role: "system", Content: systemPrompt})
	}

	for _, m := range messages {
		om := openaiMessage{
			Role:       m.Role,
			Name:       m.Name,
			ToolCallID: m.ToolCallID,
		}

		// Convert content
		switch v := m.Content.(type) {
		case string:
			om.Content = v
		case []llm.ContentBlock:
			var blocks []contentBlockJSON
			for _, b := range v {
				blocks = append(blocks, contentBlockJSON{
					Type: b.Type,
					Text: b.Text,
					ImageURL: b.ImageURL,
				})
			}
			om.Content = blocks
		}

		// Convert tool calls
		for _, tc := range m.ToolCalls {
			om.ToolCalls = append(om.ToolCalls, openaiToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				Function: openaiFunction{
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				},
			})
		}

		out = append(out, om)
	}
	return out
}

type contentBlockJSON struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	ImageURL *llm.ImageURL  `json:"image_url,omitempty"`
}

// Complete sends a chat completion request and returns the response.
func (p *Provider) Complete(ctx context.Context, req llm.CompletionRequest) (*llm.CompletionResponse, error) {
	body := openaiRequest{
		Model:            req.Config.Model,
		Messages:         toOpenaiMessages(req.Messages, req.Config.SystemPrompt),
		Temperature:      req.Config.Temperature,
		MaxTokens:        req.Config.MaxTokens,
		TopP:             req.Config.TopP,
		Stop:             req.Config.StopSequences,
		FrequencyPenalty: req.Config.FrequencyPenalty,
		PresencePenalty:  req.Config.PresencePenalty,
		Stream:           false,
		Seed:             req.Config.Seed,
	}
	if req.Config.ResponseFormat != "" {
		body.ResponseFormat = &responseFormat{Type: req.Config.ResponseFormat}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.config.ProxyURL+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.config.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.config.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("liteLLM returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var ocr openaiResponse
	if err := json.Unmarshal(respBody, &ocr); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	if len(ocr.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}

	choice := ocr.Choices[0]
	return &llm.CompletionResponse{
		Message: llm.Message{
			Role:    choice.Message.Role,
			Content: choice.Message.Content,
		},
		Usage: llm.Usage{
			PromptTokens:     ocr.Usage.PromptTokens,
			CompletionTokens: ocr.Usage.CompletionTokens,
			TotalTokens:      ocr.Usage.TotalTokens,
		},
		FinishReason: choice.FinishReason,
	}, nil
}

// Stream sends a chat completion request with stream=true and returns a channel of events.
func (p *Provider) Stream(ctx context.Context, req llm.CompletionRequest) (<-chan llm.StreamEvent, error) {
	body := openaiRequest{
		Model:            req.Config.Model,
		Messages:         toOpenaiMessages(req.Messages, req.Config.SystemPrompt),
		Temperature:      req.Config.Temperature,
		MaxTokens:        req.Config.MaxTokens,
		TopP:             req.Config.TopP,
		Stop:             req.Config.StopSequences,
		FrequencyPenalty: req.Config.FrequencyPenalty,
		PresencePenalty:  req.Config.PresencePenalty,
		Stream:           true,
		Seed:             req.Config.Seed,
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.config.ProxyURL+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.config.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.config.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("liteLLM returned status %d: %s", resp.StatusCode, string(respBody))
	}

	ch := make(chan llm.StreamEvent)
	go func() {
		defer resp.Body.Close()
		defer close(ch)

		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			line := scanner.Text()

			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := strings.TrimPrefix(line, "data: ")

			if data == "[DONE]" {
				ch <- llm.StreamEvent{Type: llm.StreamEventDone}
				return
			}

			var chunk openaiStreamChunk
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				ch <- llm.StreamEvent{
					Type:  llm.StreamEventError,
					Error: fmt.Errorf("parse SSE chunk: %w", err),
				}
				return
			}

			if len(chunk.Choices) == 0 {
				continue
			}

			delta := chunk.Choices[0].Delta
			if delta.Content != "" {
				ch <- llm.StreamEvent{
					Type:  llm.StreamEventToken,
					Token: delta.Content,
				}
			}

			if chunk.Choices[0].FinishReason != nil {
				ch <- llm.StreamEvent{Type: llm.StreamEventDone}
				return
			}

			if chunk.Usage != nil {
				ch <- llm.StreamEvent{
					Type: llm.StreamEventDone,
					Usage: llm.Usage{
						PromptTokens:     chunk.Usage.PromptTokens,
						CompletionTokens: chunk.Usage.CompletionTokens,
						TotalTokens:      chunk.Usage.TotalTokens,
					},
				}
			}
		}

		if err := scanner.Err(); err != nil {
			ch <- llm.StreamEvent{
				Type:  llm.StreamEventError,
				Error: fmt.Errorf("read SSE stream: %w", err),
			}
		}
	}()

	return ch, nil
}

// Embed sends text input and returns vector embeddings.
func (p *Provider) Embed(ctx context.Context, req llm.EmbedRequest) (*llm.EmbedResponse, error) {
	body := openaiEmbedRequest{
		Model: req.Model,
		Input: req.Input,
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.config.ProxyURL+"/embeddings", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.config.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.config.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("liteLLM returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var oer openaiEmbedResponse
	if err := json.Unmarshal(respBody, &oer); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	var embeddings [][]float32
	for _, e := range oer.Data {
		embeddings = append(embeddings, e.Embedding)
	}

	return &llm.EmbedResponse{
		Embeddings: embeddings,
		Usage: llm.Usage{
			PromptTokens:     oer.Usage.PromptTokens,
			CompletionTokens: oer.Usage.CompletionTokens,
			TotalTokens:      oer.Usage.TotalTokens,
		},
	}, nil
}
