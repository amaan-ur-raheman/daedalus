# Proto File Organization

**Research date:** 2026-08-06
**Ticket:** [#8](https://github.com/amaan-ur-raheman/daedalus/issues/8)

## Summary

Use `buf` (not raw protoc) with a `proto/` directory at repo root mirroring proto package names, a separate `gen/` directory for generated Go code, and buf v2 config with managed mode for `go_package` injection. Proto packages follow `anvil.{domain}.v1` naming with versioned subdirectories.

---

## 1. Go Community Conventions

- **One directory per package** — all files of the same proto package in the same directory
- **Directory mirrors package name** — `anvil.agent.v1` → `proto/anvil/agent/v1/`
- **Versioned directories** — each major API version gets `v1/`, `v2/`
- **File naming** — `lower_snake_case.proto`, one service per file
- **3-component package names** — `organization.product.version`
- **Never use `internal`** in package names (reserved Go keyword)

**Source:** [protobuf.dev style guide](https://protobuf.dev/programming-guides/style/), [buf style guide](https://buf.build/docs/best-practices/style-guide/)

---

## 2. Popular Go gRPC Projects

### HashiCorp Consul
- `proto/` and `proto-public/` at repo root, each a separate buf module
- Package naming: `hashicorp.consul.serverdiscovery`, `hashicorp.consul.peering`
- Used `pb` prefix for Go directories to avoid naming issues

**Source:** [Consul PR #12841](https://github.com/hashicorp/consul/pull/12841)

### Istio
- Dedicated `istio/api` repository with proto files by domain
- Uses `buf.gen.yaml` with `paths=source_relative`
- Isolates API definitions as a separate Go module

**Source:** [istio/api](https://github.com/istio/api)

### agentd (closest analog to Anvil)
- `proto/agentd/v1/` at repo root
- Generated code: `gen/proto/go/agentd/v1/`
- Import: `agentdv1 "github.com/apzuk3/agentd/gen/proto/go/agentd/v1"`
- Principle: "Proto is the source of truth. Never edit files under `gen/`."

**Source:** [apzuk3/agentd](https://github.com/apzuk3/agentd)

---

## 3. Recommended Package Naming for Anvil

| Proto Package | Proto Location | go_package |
|---|---|---|
| `anvil.agent.v1` | `proto/anvil/agent/v1/` | `github.com/amaan-ur-raheman/anvil/gen/go/anvil/agent/v1` |
| `anvil.llm.v1` | `proto/anvil/llm/v1/` | `github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1` |
| `anvil.tool.v1` | `proto/anvil/tool/v1/` | `github.com/amaan-ur-raheman/anvil/gen/go/anvil/tool/v1` |
| `anvil.shared.v1` | `proto/anvil/shared/v1/` | `github.com/amaan-ur-raheman/anvil/gen/go/anvil/shared/v1` |

---

## 4. Proto vs Go Package Structure

Two separate trees:

```
proto/          # Hand-written .proto definitions (language-neutral)
gen/go/         # Generated Go code (language-specific, never hand-edit)
internal/       # Hand-written Go implementation
```

**Why separate:** Proto files are language-neutral contracts. Multiple consumers (Go, TypeScript) generate their own code from the same source.

---

## 5. Buf vs Raw Protoc

**Buf is the clear winner.** Every major Go gRPC project surveyed uses buf:

| Aspect | protoc | buf |
|---|---|---|
| File discovery | Manual `-I` flags | Automatic |
| Linting | None | `buf lint` with STANDARD rules |
| Breaking changes | Manual | `buf breaking` |
| Reproducibility | Depends on installed version | Plugin versions pinned |
| Speed | Single-threaded | Multi-core parallel |

**Source:** [buf migration guide](https://buf.build/docs/migration-guides/migrate-from-protoc/)

---

## 6. Recommended buf.yaml

```yaml
version: v2

modules:
  - path: proto

lint:
  use:
    - STANDARD
  enum_zero_value_suffix: _UNSPECIFIED
  service_suffix: Service

breaking:
  use:
    - PACKAGE
```

---

## 7. Recommended buf.gen.yaml

```yaml
version: v2

managed:
  enabled: true
  override:
    - file_option: go_package_prefix
      value: github.com/amaan-ur-raheman/anvil/gen/go

plugins:
  - remote: buf.build/protocolbuffers/go
    out: gen/go
    opt: paths=source_relative
  - remote: buf.build/grpc/go
    out: gen/go
    opt:
      - paths=source_relative
      - require_unimplemented_servers=true

inputs:
  - directory: proto
```

**Key:** Managed mode auto-injects `go_package` — proto files stay language-neutral.

---

## 8. Generated Code Organization

```
gen/
└── go/
    └── anvil/
        ├── agent/v1/
        │   ├── agent_service.pb.go
        │   └── agent_service_grpc.pb.go
        ├── llm/v1/
        │   ├── llm_service.pb.go
        │   └── llm_service_grpc.pb.go
        ├── tool/v1/
        │   ├── tool_service.pb.go
        │   └── tool_service_grpc.pb.go
        └── shared/v1/
            └── common.pb.go
```

**Import pattern:**
```go
import (
    agentv1 "github.com/amaan-ur-raheman/anvil/gen/go/anvil/agent/v1"
    llmv1 "github.com/amaan-ur-raheman/anvil/gen/go/anvil/llm/v1"
    toolv1 "github.com/amaan-ur-raheman/anvil/gen/go/anvil/tool/v1"
)
```

Commit `gen/` to repo — consumers use generated code without running `buf generate`.

---

## Recommended Directory Layout

```
proto/
├── anvil/
│   ├── agent/v1/
│   │   ├── agent_service.proto
│   │   └── agent_messages.proto
│   ├── llm/v1/
│   │   ├── llm_service.proto
│   │   └── llm_messages.proto
│   ├── tool/v1/
│   │   ├── tool_service.proto
│   │   └── tool_messages.proto
│   └── shared/v1/
│       └── common.proto
gen/
└── go/
    └── anvil/...
buf.yaml
buf.gen.yaml
```

**One-line:** Proto tree at `proto/`, generated Go at `gen/go/`, buf with managed mode handles `go_package`.
