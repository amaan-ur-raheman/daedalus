# LiteLLM Integration Architecture

**Research date:** 2026-08-06
**Ticket:** [#7](https://github.com/amaan-ur-raheman/daedalus/issues/7)

## Summary

LiteLLM exposes a fully OpenAI-compatible **REST API** (HTTP/SSE) on port 4000 — no gRPC. Go code calls it like any OpenAI client: `POST /v1/chat/completions` with streaming via SSE. Multiple Go clients already exist. Production deployment is Docker or Helm, with ~3–8ms proxy overhead per request.

---

## 1. API Surface: REST, Not gRPC

LiteLLM proxy exposes a REST API compatible with the OpenAI API format:

| Endpoint | Method | Purpose |
|---|---|---|
| `/chat/completions` | POST | Chat completions |
| `/completions` | POST | Text completions |
| `/embeddings` | POST | Embeddings |
| `/models` | GET | List available models |
| `/health/liveliness` | GET | Liveness probe |
| `/health/readiness` | GET | Readiness probe |
| `/metrics` | GET | Prometheus metrics |

**No gRPC interface.** The gateway is an OpenAI-compatible HTTP server.

**Source:** [Life of a Request](https://docs.litellm.ai/docs/proxy/architecture), [CLI Quick Start](https://docs.litellm.ai/docs/proxy/quick_start)

---

## 2. Deployment Options

### Recommended: Shared Proxy Service

```
Go (Anvil) → HTTP → LiteLLM Proxy (:4000) → LLM Providers
```

- **Docker:** `docker run -p 4000:4000 -e LITELLM_MASTER_KEY=sk-... ghcr.io/berriai/litellm:main-v1.90.2 --config /app/config.yaml`
- **Kubernetes Helm:** `helm install litellm oci://ghcr.io/berriai/litellm-helm -f values.yaml`
- **Terraform:** Official modules for AWS (ECS Fargate) and GCP (Cloud Run)

### Alternative: Sidecar

LiteLLM runs as a sidecar container in the same pod. Low latency, isolated per-service config.

### Infrastructure Dependencies

- **PostgreSQL** — required for virtual keys, spend tracking
- **Redis** — required for multi-replica (rate limiting, router state, caching)

**Source:** [Production Deployment](https://docs.litellm.ai/docs/proxy/deploy), [Docker Quickstart](https://docs.litellm.ai/docs/proxy/docker_quick_start)

---

## 3. Latency Overhead

| Metric | Value |
|---|---|
| Official benchmark | ~3.3ms median, 8ms P95 at 1,170 RPS |
| Official Q1 2026 | ~7.5ms per-request Python path |
| Third-party stress test | P50 7.1ms, P99 32.2ms |

For LLM calls with 200ms+ inference time, sub-10ms proxy overhead is negligible.

**Source:** [Benchmarks](https://docs.litellm.ai/docs/benchmarks), [Sub-Millisecond Blog](https://docs.litellm.ai/blog/sub-millisecond-proxy-overhead)

---

## 4. Go Clients

### Option A: Standard OpenAI Client (Recommended)

Since LiteLLM proxy is OpenAI-compatible, any Go OpenAI SDK works:

```go
config := openai.DefaultConfig("sk-your-virtual-key")
config.BaseURL = "http://litellm-proxy:4000"
client := openai.NewClientWithConfig(config)
```

**Source:** [LiteLLM Getting Started](https://docs.litellm.ai/docs/)

### Option B: go-litellm (LiteLLM-specific)

`github.com/andrejsstepanovs/go-litellm` (v1.4.3) — purpose-built Go client for the LiteLLM proxy API. Supports completions, embeddings, audio, MCP tools, token counting.

**Source:** [go-litellm GitHub](https://github.com/andrejsstepanovs/go-litellm)

### Recommendation

Use `github.com/sashabaranov/go-openai` (most popular Go OpenAI client) pointed at the LiteLLM proxy. Battle-tested, zero Python dependency in Go codebase.

---

## 5. Config Format

```yaml
model_list:
  - model_name: gpt-4o
    litellm_params:
      model: openai/gpt-4o
      api_key: os.environ/OPENAI_API_KEY
      rpm: 1000

  - model_name: gpt-4o  # same alias → load balanced
    litellm_params:
      model: azure/gpt-4o
      api_key: os.environ/AZURE_API_KEY

router_settings:
  routing_strategy: "simple-shuffle"
  num_retries: 3
  timeout: 30

litellm_settings:
  fallbacks: [{"gpt-4o": ["claude-opus"]}]

general_settings:
  master_key: sk-1234
  database_url: postgresql://...
```

**Source:** [Config Overview](https://docs.litellm.ai/docs/proxy/configs), [Load Balancing](https://docs.litellm.ai/docs/proxy/load_balancing)

---

## 6. Streaming

Full SSE streaming support. `/chat/completions` with `stream: true` returns token-by-token chunks in OpenAI format. Works across all 100+ providers.

```go
stream, err := client.CreateChatCompletionStream(ctx, openai.ChatCompletionRequest{
    Model:  "gpt-4o",
    Messages: []openai.ChatCompletionMessage{{Role: "user", Content: "Hello"}},
    Stream: true,
})
for {
    response, err := stream.Recv()
    if err != nil { break }
    fmt.Print(response.Choices[0].Delta.Content)
}
```

**Source:** [Response API Streaming](https://docs.litellm.ai/docs/response_api)

---

## 7. Production Deployment

| Item | Details |
|---|---|
| Pin image | `ghcr.io/berriai/litellm:main-v1.90.2` |
| Master key | `LITELLM_MASTER_KEY` env var |
| PostgreSQL | Virtual keys, spend tracking |
| Redis | Multi-replica rate limiting |
| Health checks | `/health/liveliness`, `/health/readiness` |
| Monitoring | `/metrics` (Prometheus) |
| Sizing | 1 vCPU + 4Gi per worker |

**Source:** [Production Best Practices](https://docs.litellm.ai/docs/proxy/prod)

---

## Implications for Anvil

1. **Anvil's LLM client (ADR-0001) maps directly** — OpenAI message format + config aligns with LiteLLM's OpenAI-compatible API
2. **Provider adapter layer** — LiteLLM is the first Provider implementation. The adapter is an HTTP client calling the proxy.
3. **Streaming** — SSE from LiteLLM → Go channel in Anvil. Map SSE chunks to `StreamEvent` tokens.
4. **No gRPC from Go → LiteLLM** — HTTP/SSE only. The gRPC surface (ADR-0003) is Anvil's external API; internally it calls LiteLLM over HTTP.
