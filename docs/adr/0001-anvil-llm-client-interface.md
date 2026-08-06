# ADR-0001: Anvil LLM Client Interface

**Status:** Accepted
**Date:** 2026-08-06
**Decision:** LLM Client Interface Design

## Context

Anvil needs a core LLM abstraction that every agent, tool, and workflow calls. This is the most fundamental interface in the system. It must support chat, streaming, embeddings, and vision/multimodal — while remaining provider-agnostic via an adapter layer.

## Decision

### Operations

The LLM client exposes four operations:

- **Complete** — send messages, get a single response
- **Stream** — send messages, get token-by-token response via Go channel
- **Embed** — text → vector
- **CompleteWithImages** — chat with image content blocks (multimodal)

### Message Format

OpenAI-compatible message format (Role + Content). Content can be a string or an array of content blocks (text, image_url, tool_call, tool_result). This is the de facto standard — every provider supports it or maps to it.

### Config

Full configuration per request:

| Field | Type | Description |
|-------|------|-------------|
| Model | string | Model identifier (e.g. "gpt-4", "claude-3-opus") |
| Temperature | float | Sampling temperature (0-2) |
| MaxTokens | int | Maximum tokens in response |
| TopP | float | Nucleus sampling threshold |
| StopSequences | []string | Sequences that halt generation |
| FrequencyPenalty | float | Penalize repeated tokens by frequency |
| PresencePenalty | float | Penalize tokens by presence |
| SystemPrompt | string | System message (prepended automatically) |
| ResponseFormat | string | "text" or "json" (JSON mode) |
| Seed | int | For reproducible outputs |
| LogProbs | bool | Return log probabilities |

### Streaming

Streaming returns a `<-chan StreamEvent`. The channel closes when the response is complete or on error.

```go
type StreamEvent struct {
    Type       StreamEventType // Token, ToolCall, Error, Done
    Token      string          // for Type == Token
    ToolCall   ToolCall        // for Type == ToolCall
    Error      error           // for Type == Error
    Usage      Usage           // for Type == Done
}
```

### Provider Abstraction

A `Provider` interface allows swapping LLM backends:

```go
type Provider interface {
    Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
    Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error)
    Embed(ctx context.Context, req EmbedRequest) (*EmbedResponse, error)
}
```

LiteLLM is the first implementation. Future: direct OpenAI, Anthropic adapters.

### Full Interface

```go
package llm

type Client struct {
    provider Provider
}

func NewClient(provider Provider) *Client

func (c *Client) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
func (c *Client) Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, error)
func (c *Client) Embed(ctx context.Context, req EmbedRequest) (*EmbedResponse, error)
```

### Types

```go
type Message struct {
    Role    string         // "system", "user", "assistant", "tool"
    Content interface{}    // string or []ContentBlock
    Name    string         // optional
    ToolCalls  []ToolCall  // for assistant messages
    ToolCallID string      // for tool result messages
}

type ContentBlock struct {
    Type     string // "text", "image_url", "tool_call"
    Text     string
    ImageURL *ImageURL
}

type ImageURL struct {
    URL    string
    Detail string // "auto", "low", "high"
}

type ToolCall struct {
    ID       string
    Type     string // "function"
    Function FunctionCall
}

type FunctionCall struct {
    Name      string
    Arguments string // JSON string
}

type CompletionRequest struct {
    Messages []Message
    Config   Config
}

type CompletionResponse struct {
    Message  Message
    Usage    Usage
    FinishReason string
}

type Usage struct {
    PromptTokens     int
    CompletionTokens int
    TotalTokens      int
}

type EmbedRequest struct {
    Input  interface{} // string or []string
    Model  string
}

type EmbedResponse struct {
    Embeddings [][]float32
    Usage      Usage
}
```

## Consequences

- OpenAI format is the lingua franca — provider-specific differences stay in the Provider implementation
- Go channels for streaming are idiomatic and composable with other goroutine-based code
- The Provider interface enables LiteLLM as first implementation, with direct provider adapters as future work
- Full config gives maximum control without bloating the interface
