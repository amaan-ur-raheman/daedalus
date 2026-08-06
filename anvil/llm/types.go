package llm

// StreamEventType represents the type of a stream event.
type StreamEventType int

const (
	StreamEventToken    StreamEventType = iota // Token is a text token from the LLM
	StreamEventToolCall                        // ToolCall is a tool invocation request
	StreamEventError                           // Error is a stream-level error
	StreamEventDone                            // Done signals stream completion
)

// StreamEvent is a single event from a streaming LLM response.
type StreamEvent struct {
	Type     StreamEventType
	Token    string    // for Type == StreamEventToken
	ToolCall ToolCall  // for Type == StreamEventToolCall
	Error    error     // for Type == StreamEventError
	Usage    Usage     // for Type == StreamEventDone
}

// Message represents a chat message in OpenAI format.
type Message struct {
	Role       string         // "system", "user", "assistant", "tool"
	Content    interface{}    // string or []ContentBlock
	Name       string         // optional sender name
	ToolCalls  []ToolCall     // for assistant messages that invoke tools
	ToolCallID string         // for tool result messages
}

// ContentBlock is a single block of content in a message.
type ContentBlock struct {
	Type     string     // "text", "image_url"
	Text     string     // for Type == "text"
	ImageURL *ImageURL  // for Type == "image_url"
}

// ImageURL represents an image in a message.
type ImageURL struct {
	URL    string // the image URL
	Detail string // "auto", "low", or "high"
}

// ToolCall represents a tool invocation request from the LLM.
type ToolCall struct {
	ID       string       // unique tool call identifier
	Type     string       // "function"
	Function FunctionCall // the function to call
}

// FunctionCall represents a function call within a ToolCall.
type FunctionCall struct {
	Name      string // function name
	Arguments string // JSON-encoded arguments
}

// Config holds per-request LLM configuration.
type Config struct {
	Model            string   // model identifier (e.g. "gpt-4")
	Temperature      float32  // sampling temperature (0-2)
	MaxTokens        int      // maximum tokens in response
	TopP             float32  // nucleus sampling threshold
	StopSequences    []string // sequences that halt generation
	FrequencyPenalty float32  // penalize repeated tokens by frequency
	PresencePenalty  float32  // penalize tokens by presence
	SystemPrompt     string   // system message (prepended automatically)
	ResponseFormat   string   // "text" or "json"
	Seed             int64    // for reproducible outputs
	LogProbs         bool     // return log probabilities
}

// CompletionRequest is a request to the LLM for a chat completion.
type CompletionRequest struct {
	Messages []Message
	Config   Config
}

// CompletionResponse is a single LLM completion response.
type CompletionResponse struct {
	Message      Message
	Usage        Usage
	FinishReason string // "stop", "length", "tool_calls", etc.
}

// Usage reports token counts for a request.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// EmbedRequest is a request to generate embeddings.
type EmbedRequest struct {
	Input interface{} // string or []string
	Model string      // embedding model identifier
}

// EmbedResponse contains the generated embeddings.
type EmbedResponse struct {
	Embeddings [][]float32
	Usage      Usage
}
