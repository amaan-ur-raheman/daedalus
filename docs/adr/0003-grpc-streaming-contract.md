# ADR-0003: gRPC Streaming Contract

**Status:** Accepted
**Date:** 2026-08-06
**Decision:** gRPC Streaming Contract Design

## Context

Anvil exposes its capabilities over gRPC. Daedalus (and other consumers) need a typed, streaming API for agent execution, LLM calls, and tool invocation. The contract must map cleanly to the Go interfaces defined in ADR-0001 (LLM) and ADR-0002 (Agent Communication).

## Decision

### Services

Three gRPC services:

1. **AgentService** — orchestrate agent execution
2. **LLMService** — direct LLM provider access
3. **ToolService** — direct tool invocation

### AgentService

```protobuf
service AgentService {
  // Execute kicks off an agent task and streams events back.
  rpc Execute(AgentExecuteRequest) returns (stream AgentEvent);
  
  // Cancel gracefully stops an active task (lets current tool call finish).
  rpc Cancel(CancelRequest) returns (CancelResponse);
  
  // Status returns the current state of an agent.
  rpc Status(StatusRequest) returns (StatusResponse);
}
```

**AgentExecuteRequest:**
```protobuf
message AgentExecuteRequest {
  string task_id = 1;
  string agent_name = 2;
  string task_type = 3;
  bytes payload = 4;
  int64 timeout_ms = 5;
  map<string, string> metadata = 6;
}
```

**AgentEvent** — layered events streaming back:
```protobuf
message AgentEvent {
  string task_id = 1;
  int64 timestamp_ms = 2;
  
  oneof event {
    TokenEvent token = 10;
    ToolCallEvent tool_call = 11;
    ToolResultEvent tool_result = 12;
    PlanStepEvent plan_step = 13;
    ReviewCommentEvent review_comment = 14;
    ContextUpdateEvent context_update = 15;
    AgentErrorEvent error = 20;
    DoneEvent done = 21;
  }
}

message TokenEvent {
  string content = 1;
  int32 index = 2;
}

message ToolCallEvent {
  string call_id = 1;
  string tool_name = 2;
  bytes arguments = 3;
}

message ToolResultEvent {
  string call_id = 1;
  bytes result = 2;
  bool is_error = 3;
}

message PlanStepEvent {
  string step_id = 1;
  string description = 2;
  repeated string dependencies = 3;
}

message ReviewCommentEvent {
  string file_path = 1;
  int32 line = 2;
  string comment = 3;
  string severity = 4; // "info", "warning", "error"
}

message ContextUpdateEvent {
  string key = 1;
  bytes value = 2;
}

message AgentErrorEvent {
  string code = 1;
  string message = 2;
  bytes details = 3;
}

message DoneEvent {
  bytes result = 1;
  Usage usage = 2;
}
```

### LLMService

```protobuf
service LLMService {
  // Complete sends messages and returns a single response.
  rpc Complete(CompleteRequest) returns (CompleteResponse);
  
  // Stream sends messages and streams tokens back.
  rpc Stream(CompleteRequest) returns (stream LLMEvent);
  
  // Embed converts text to vectors.
  rpc Embed(EmbedRequest) returns (EmbedResponse);
}
```

**CompleteRequest:**
```protobuf
message CompleteRequest {
  repeated Message messages = 1;
  Config config = 2;
}

message Message {
  string role = 1;
  repeated ContentBlock content = 2;
  string name = 3;
  repeated ToolCall tool_calls = 4;
  string tool_call_id = 5;
}

message ContentBlock {
  string type = 1; // "text", "image_url"
  string text = 2;
  ImageURL image_url = 3;
}

message ImageURL {
  string url = 1;
  string detail = 2; // "auto", "low", "high"
}

message Config {
  string model = 1;
  float temperature = 2;
  int32 max_tokens = 3;
  float top_p = 4;
  repeated string stop_sequences = 5;
  float frequency_penalty = 6;
  float presence_penalty = 7;
  string system_prompt = 8;
  string response_format = 9; // "text", "json"
  int64 seed = 10;
  bool log_probs = 11;
}

message Usage {
  int32 prompt_tokens = 1;
  int32 completion_tokens = 2;
  int32 total_tokens = 3;
}
```

**LLMEvent:**
```protobuf
message LLMEvent {
  oneof event {
    string token = 1;
    ToolCall tool_call = 2;
    Usage usage = 3;
  }
}
```

### ToolService

```protobuf
service ToolService {
  // Execute runs a tool and returns the result.
  rpc Execute(ToolExecuteRequest) returns (ToolExecuteResponse);
  
  // List returns available tools with their schemas.
  rpc List(ListRequest) returns (ListResponse);
  
  // Stream runs a tool and streams progress (for long-running tools).
  rpc Stream(ToolExecuteRequest) returns (stream ToolEvent);
}
```

**ToolExecuteRequest:**
```protobuf
message ToolExecuteRequest {
  string tool_name = 1;
  bytes arguments = 2;
  int64 timeout_ms = 3;
}

message ToolExecuteResponse {
  bytes result = 1;
  bool is_error = 2;
}

message ListResponse {
  repeated ToolInfo tools = 1;
}

message ToolInfo {
  string name = 1;
  string description = 2;
  bytes parameters_schema = 3; // JSON Schema
}
```

**ToolEvent:**
```protobuf
message ToolEvent {
  oneof event {
    string progress = 1;
    bytes result = 2;
    string error = 3;
  }
}
```

### Error Model

Two layers:

1. **gRPC status codes** — transport-level errors (UNAVAILABLE, DEADLINE_EXCEEDED, CANCELLED)
2. **In-stream ErrorEvent** — agent/LLM/tool-level errors (tool failure, LLM rate limit, invalid input)

```protobuf
// Agent-level errors stream as AgentErrorEvent
// LLM-level errors stream as LLMEvent.error (or gRPC status for transport)
// Tool-level errors stream as ToolEvent.error (or is_error flag in unary)
```

### Cancellation

Two mechanisms:

1. **gRPC context cancel** — client closes the stream or cancels the context. Server detects via `ctx.Done()`. Immediate stop.
2. **Cancel RPC** — client calls `AgentService.Cancel(taskID)`. Server sends cancellation signal to the agent goroutine. Graceful shutdown (finish current tool call, then stop).

## Consequences

- Three services map cleanly to the three Anvil capabilities (Agent, LLM, Tool)
- Layered events give the frontend rich agent activity data
- Separate RPCs per service are simpler than command envelopes
- Dual cancellation (context + Cancel RPC) covers both immediate and graceful stop
- Proto messages map 1:1 to Go types from ADR-0001 and ADR-0002
