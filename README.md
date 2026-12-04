# Daedalus

A multi-agent orchestration server in Go. You give it a goal; a planner agent breaks it into a dependency graph of steps, assigns each step to a specialist agent, runs the steps in order, and streams every event to clients over Server-Sent Events. Agents remember results across tasks through embedding-based memory.

It is built on **Anvil**, a small provider-agnostic agent framework in this repo (LLM client, tool registry, coordinator) that is also exposed over gRPC.

```
          goal
           │
   ┌───────▼────────┐   plan (JSON DAG)    ┌──────────────┐
   │    Planner     │ ───────────────────▶ │  Validator   │ known agents, valid deps
   └────────────────┘                      └──────┬───────┘
                                                  │
   ┌──────────────────────────────────────────────▼───────┐
   │ Executor: run each step whose dependencies are done  │
   │  • recall 3 relevant memories from earlier tasks     │
   │  • call the step's agent through LiteLLM             │
   │  • remember the output, publish events               │
   └──────┬──────────────────────┬────────────────────────┘
          │                      │
    SQLite (tasks,          EventBus ──▶ SSE /v1/stream/{task}
    events, memory)
```

## What's in it

| Part | Path | What it does |
|---|---|---|
| Server | `services/daedalus/server` | chi HTTP API, SSE streaming, API-key auth, per-IP rate limiting |
| Planner and executor | `services/daedalus/agent` | Goal to validated plan, dependency-ordered execution, cancellation, recovery of tasks left running after a crash |
| Agent roster | `services/daedalus/agent/agent.go` | 10 agents (planner, architect, frontend, backend, database, security, testing, docs, deployment, monitoring), each with an allow-list of tools |
| Memory | `services/daedalus/memory` | SQLite memory ranked by cosine similarity. Uses a real embedding model through LiteLLM (`text-embedding-3-small` by default), with an offline hashed bag-of-words fallback |
| Tools | `services/daedalus/tools` | read/write file, run command, project and symbol search, run tests, SQL, Docker, git commit and diff |
| CLI | `services/daedalus/cmd/daedalus` | `serve`, `run "<goal>"` with live event output, `version` |
| Anvil | `anvil/` | LLM client (complete, stream, embed), tool registry, agent framework, LiteLLM provider, and 3 gRPC services defined in `anvil/proto` |

Design decisions are recorded as ADRs in [`docs/adr`](docs/adr): the LLM client interface, agent communication, the gRPC streaming contract, and the tool interface.

## Run it

Requires Go 1.26+ and a [LiteLLM](https://github.com/BerriAI/litellm) proxy for real model calls.

```bash
# 1. Start LiteLLM with the bundled model list (needs ANTHROPIC_API_KEY / OPENAI_API_KEY)
litellm --config litellm_config.yaml --port 4000

# 2. Start the server (defaults: 127.0.0.1:8377, proxy at 127.0.0.1:4000, DB in ~/.daedalus)
cd services/daedalus
LITELLM_API_KEY=... go run ./cmd/daedalus serve

# 3. In another terminal, submit a goal and watch it run
go run ./cmd/daedalus run "Add a /health endpoint with a test"
```

Without a proxy (`llm.proxy_url: ""` in the config), the server still starts and serves the API, but planning fails because there is no model to call.

### With Docker Compose

Runs Daedalus and LiteLLM together; the server's data lives in the `daedalus-data` volume.

```bash
ANTHROPIC_API_KEY=... OPENAI_API_KEY=... docker compose up --build
curl localhost:8377/health
```

In the container, settings come from environment variables, which override the config file: `DAEDALUS_HOST`, `DAEDALUS_PORT`, `DAEDALUS_API_KEY`, `DAEDALUS_DB_PATH` and `DAEDALUS_LLM_PROXY_URL` (empty disables the proxy).

### Config

Pass `--config path.yaml` (default `~/.daedalus/config.yaml`):

```yaml
server:
  host: 127.0.0.1
  port: 8377
  api_key: ""            # set to require an X-API-Key header
llm:
  proxy_url: http://127.0.0.1:4000
  models:
    planner: claude-sonnet-4-20250514
    embedding: text-embedding-3-small   # empty = offline hashed vectors
database:
  path: ~/.daedalus/daedalus.db
```

## HTTP API

| Method | Path | |
|---|---|---|
| GET | `/health` | Liveness, skips auth and rate limiting |
| GET | `/v1/status` | Server status |
| POST | `/v1/tasks` | Submit `{"goal": "..."}`, returns `202` with a `task_id` |
| GET | `/v1/tasks`, `/v1/tasks/{id}` | List tasks, or get one |
| POST | `/v1/tasks/{id}/cancel` | Cancel a running task |
| GET | `/v1/agents`, `/v1/agents/{name}` | Agent roster |
| GET | `/v1/stream/{id}` | SSE: `status`, `plan`, `step_start`, `memory_recall`, `step_done`, `error` |

## Tests

```bash
cd services/daedalus && go test ./...
cd anvil && go test ./...
```

175 tests, including gRPC integration tests against mock backends and an executor test that checks memory from one task reaches a later, related task.

## Status

v0.1. Working: planning, validation, ordered execution, streaming, cross-task memory, auth, rate limiting, crash recovery, Docker Compose deployment.

Not done yet:
- **Tools are not called by the executor.** Steps produce text; the tool implementations and per-agent permissions exist and are tested, but the tool-calling loop is not wired in.
- **Steps run one at a time.** Independent steps could run in parallel.