# gojig — Deterministic Agent Harness & MCP Server for Go

**`gojig`** is a neuro-symbolic *Agent Harness* and **MCP (Model Context Protocol)** server built specifically for Go projects. Like a workshop *jig* that guides a tool for repeatable, millimeter-accurate cuts, `gojig` wraps any OpenAI-compatible local LLM — or the human developer in `-human` (0-token) mode — in deterministic Go guardrails (`gopls`, AST, `go vet`, `nilness` SSA, `golangci-lint`/`ruleguard`, `go test -race`, `Delve`, `gremlins` mutation testing, and transactional Git rollback).

---

## ⚙️ Quick Setup (Portable LLM Backends)

`gojig` is backend-agnostic. It works with **any OpenAI-compatible `/chat/completions` endpoint** or **without any LLM** in `-human` mode:

```bash
cp .env.example .env
go build -o bin/gojig ./cmd/gojig
```

* **Ollama** *(fastest local start)*:
  ```bash
  ollama pull qwen2.5-coder:7b
  export SLM_ENDPOINT=http://localhost:11434/v1/chat/completions
  export SLM_MODEL=qwen2.5-coder:7b
  ```
* **llama.cpp / vLLM / LM Studio / OpenVINO (OVMS)**:
  ```bash
  export SLM_ENDPOINT=http://localhost:8000/v3/chat/completions
  export SLM_MODEL=qwen2.5-coder:7b
  ```
* **Optional Decision Router (`CLEF_ENDPOINT`)**:
  By default (`CLEF_ENDPOINT=slm`), lightweight routing choices are handled by `SLM_ENDPOINT` (saving ~6.8 GB VRAM on 12 GB GPUs). If you run a dedicated `Clef-Flash` server, set `CLEF_ENDPOINT=http://localhost:8080/v1/systemone`.
* **Health check**:
  ```bash
  ./status_services.sh
  ```

### Install a released build

Pushing a `vX.Y.Z` tag runs the GitHub Actions release workflow. It tests the
module and attaches Linux/macOS binaries for amd64 and arm64 to a GitHub
Release. Windows binaries are not currently built because process management
uses Unix-specific syscalls.

Install the Go module directly (Go 1.26 or newer):
```bash
go install github.com/equilibristofgo/gojig/cmd/gojig@v1.0.0
```

The `gojig -init` Continue config points to the installed executable, so the
MCP server runs from the released version rather than a source checkout. It
captures absolute executable and workspace paths; rerun `-init` on each
machine rather than sharing the generated config unchanged.

---

## 🏗️ Pipeline Architecture

```text
[ Development Goal ]
          │
          ▼
   ┌──────────────┐
   │   DECISION   │ ──> Intent & target symbol routing (SLM or optional Clef-Flash)
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │  GOPLS LSP   │ ──> Locates target entity & AST references across the workspace
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │ TRANSACTION  │ ──> In-memory & Git safety snapshot for automatic rollback
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │  LOCAL SLM   │ ──> Surgical search/replace diffs + goimports / gofmt
   │  (or -human) │
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │  GOPLS LSP   │ ──> Step 1: Compiler diagnostics + Topological DAG order
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │    GO VET    │ ──> Step 1.5: Semantic checks (copylocks, lostcancel, atomic)
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │  GO/SSA + AL │ ──> Step 1.6: Nilness (SSA nil-pointer) + struct fieldalignment
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │ STYLE WALLS  │ ──> Step 1.7: golangci-lint + dynamic ruleguard (.clef/*.go)
   └──────────────┘
          │
          ▼
   ┌──────────────┐
   │ SEMANTIC TDD │ ──> Step 2: Unit tests + Race Detector (-race) + Leak Detector
   │  + DELVE     │     + Ephemeral Delve runtime snapshots + gremlins mutation testing
   └──────────────┘
          │
          ├──> [Diagnostics, Rules, or Tests Failing?] ──> Iterative autofix loop
          │                                                (max retries -> clean Rollback)
          ▼
   [ Clean Diagnostics, Rules & Tests -> Transactional Commit ]
```

---

## 📂 Project Structure

* `cmd/`:
  * `gojig/main.go`: Main CLI and MCP stdio server entry point.
  * `ovms-tool-proxy/main.go`: **Optional** observability/compatibility SSE proxy (not required for `llama.cpp` + `qwen3.5:9b` with native `tool_calls`; useful for recording full HTTP/tool-call JSONL traces via `-trace-file -log-bodies` or promoting fenced JSON tool blocks on legacy OVMS endpoints).
  * `record_clip.py`: Automated headless demo clip recorder (VS Code Web + Playwright).
* `internal/`:
  * `agent/`: Neuro-symbolic orchestrator, closed TDD loop, fuzzy surgical patching, topological DAG sorting, linters (`golangci-lint` + `ruleguard`), mutation testing (`gremlins`), and Git transactions.
  * `lsp/`: Stdio client for `gopls` LSP (`go_search`, `go_symbol_references`, `go_diagnostics`).
  * `debug/`: Native Delve (`dlv rpc2`) client for ephemeral non-blocking breakpoints and runtime variable snapshots.
  * `decision/`: Decision router supporting both OpenAI-compatible SLMs and Clef-Flash (`/v1/systemone`).
  * `slm/`: OpenAI-compatible HTTP client for local coding LLMs.
  * `mcp/`: Standard MCP stdio server for Continue.dev, Cursor, Roo Code, and Claude Desktop.
  * `embeddings/`: Hybrid dense/sparse semantic index with pure-Go BM25/trigram fallback.
  * `pkgs/`: Multi-source Go package discovery (Stdlib, Awesome-Go, GitHub, GitLab) with permissive license filtering and AST inspection.
  * `metrics/`: Token accounting and inference latency telemetry.
* `sandboxes/`: Isolated Go workspaces and reproducible benchmarks (`01_task_service` through `09_online_store`).

---

## 🚀 Execution Modes

### 1. Autonomous Neuro-Symbolic Mode
```bash
./bin/gojig -workspace ./sandboxes/01_task_service -goal "Add a Priority field to Task" -trace-file traces.jsonl
```

### 2. 🧑‍💻 Human LLM Mode (0 LLM Tokens — Developer as System 2)
```bash
./bin/gojig -workspace ./sandboxes/01_task_service -human -goal "Add a Priority field to Task" -trace-file traces.jsonl
```
1. `gojig` computes the topological impact and writes `.clef_human_prompt.md` with exported contracts, AST skeletons, and interface stubs.
2. You edit the target file in your IDE and press `[ENTER]`.
3. `gojig` runs `goimports`, records your diff in `traces.jsonl`, and verifies everything (`gopls`, `go vet`, `nilness`, `golangci-lint`/`ruleguard`, `go test -race`, `Delve`).

### 3. 🔍 Package Discovery & AST Inspection (Levels 1 & 2)
```bash
# Level 1: Discover vetted open-source Go libraries (MIT/Apache/BSD)
./bin/gojig -workspace ./sandboxes/05_discovery_and_relative -discover "rate limiter"

# Level 2: Ephemerally inspect a package's exported AST contracts
./bin/gojig -inspect-pkg "go.uber.org/ratelimit" -goal "take token rate limit"
```

### 4. 🧭 Workspace Relative Code Search
```bash
./bin/gojig -workspace ./sandboxes/05_discovery_and_relative -relative "handle request rate limit" -target-type "APIGateway"
```

---

## 🔌 IDE Integrations (MCP Server)

Run `gojig` as a standard **MCP stdio server** using `-serve-mcp`:

### Exposed MCP Tools
1. `implement_go_feature`: End-to-end neuro-symbolic pipeline (Plan -> Edit -> Lint/Rules -> TDD -> Race Check -> Mutation -> Commit).
2. `go_plan_impact`: Read-only AST & dependency impact analysis.
3. `go_apply_feature`: Applies surgical edits with the configured coding SLM.
4. `go_verify_and_autofix`: Runs `gopls`, `go vet`, `nilness`, `golangci-lint`/`ruleguard`, `go test -race`, and autofix loops.
5. `go_add_style_rule`: Adds a linter or dynamic `ruleguard` rule under `.clef/*.go` at runtime (0 tokens until violated).
6. `go_debug_snapshot`: Runs a failing test under Delve with a one-shot breakpoint and returns locals, args, and stack trace.
7. `go_discover_package`: Searches Stdlib, Awesome-Go, GitHub, and GitLab for permissive-licensed Go packages.
8. `go_inspect_package`: Extracts canonical exported AST signatures from an external Go package.
9. `go_search_relative_code`: Finds related functions, interfaces, and types in the current workspace.

### Continue.dev (VS Code)
Run `gojig -init` in the target repository. This creates the workspace-scoped
`.continue/mcpServers/gojig.yaml` and does not overwrite an existing Continue
config. To also configure Roo Code, opt in explicitly:
```bash
gojig -init -init-roo
```

For manual Continue setup, create `.continue/mcpServers/gojig.yaml`:
```yaml
name: gojig
version: 1.0.0
schema: v1
mcpServers:
  - name: gojig
    command: /path/to/gojig/bin/gojig
    args:
      - "-serve-mcp"
      - "-workspace"
      - "/path/to/your/go/project"
    env:
      CLEF_ENDPOINT: "slm"
      SLM_ENDPOINT: "http://127.0.0.1:11434/v1/chat/completions"
      SLM_MODEL: "qwen2.5-coder:7b"
```

### Cursor / Claude Desktop / Roo Code / Windsurf
```json
{
  "mcpServers": {
    "gojig": {
      "command": "/path/to/gojig/bin/gojig",
      "args": [
        "-serve-mcp",
        "-workspace",
        "/path/to/your/go/project"
      ],
      "env": {
        "CLEF_ENDPOINT": "slm",
        "SLM_ENDPOINT": "http://127.0.0.1:11434/v1/chat/completions",
        "SLM_MODEL": "qwen2.5-coder:7b"
      }
    }
  }
}
```

### 📡 Optional: `ovms-tool-proxy` (Observability & Legacy OVMS Tool Promotion)

**You do NOT need `ovms-tool-proxy` for day-to-day work with `llama.cpp` + `qwen3.5:9b` (or any model/server that returns native OpenAI `tool_calls`).** Point Continue/Cursor directly to `http://127.0.0.1:8081/v1` (or Ollama `http://127.0.0.1:11434/v1`).

Start `ovms-tool-proxy` **only when you want one of these two things**:
1. **Full HTTP/LLM traffic recording & auditing** (for debugging, benchmarks, or video demos): pass `-trace-file` and `-log-bodies` to capture every real prompt, response, `tool_calls`, latency (`ms`), and token usage in JSONL format (`0 MB VRAM`).
2. **Legacy OpenVINO Model Server (OVMS) / Qwen 2.5 compatibility**: promotes fenced ```` ```json {"name":...} ``` ```` blocks into standard OpenAI `tool_calls` so Continue/Roo Code can execute MCP tools seamlessly.

```bash
./bin/ovms-tool-proxy \
  -listen 127.0.0.1:8001 \
  -upstream http://127.0.0.1:8081 \
  -trace-file /tmp/sagas_proxy_trace.jsonl \
  -log-bodies
```
Pair it with `MCP_WIRE_LOG="/tmp/gojig_mcp_wire.log"` in your MCP server `env` to also capture raw JSON-RPC 2.0 stdio frames between the IDE and `gojig`.

---

## 🧪 Experimentation Sandboxes & Benchmarks

| Sandbox | Focus |
| :--- | :--- |
| `sandboxes/01_task_service` | In-memory CRUD for closed-loop TDD and `-human` mode |
| `sandboxes/02_http_api` | Go 1.22+ `net/http` `ServeMux` REST server |
| `sandboxes/03_concurrency` | Concurrent bank account for `-race` detection and atomic auto-healing |
| `sandboxes/04_clean_arch` | Multi-package (`domain -> repo -> service`) topological DAG & `Delve` |
| `sandboxes/05_discovery_and_relative` | Library discovery, AST inspection & workspace relative search ([README](sandboxes/05_discovery_and_relative/README.md)) |
| `sandboxes/06_style_harness` | 3-act deterministic style harness with `golangci-lint` + `ruleguard` ([README](sandboxes/06_style_harness/README.md)) |
| `sandboxes/07_design_patterns` | 12 *Head First Design Patterns* validated with `ruleguard` + `gremlins` ([README](sandboxes/07_design_patterns/README.md)) |
| `sandboxes/08_pet_clinic` | Multi-package hexagonal app with evidence logs ([EVIDENCE](sandboxes/08_pet_clinic/EVIDENCE.md)) |
| `sandboxes/09_online_store` | Multi-package e-commerce checkout with evidence logs ([EVIDENCE](sandboxes/09_online_store/EVIDENCE.md)) |
| `sandboxes/10_sagas` | Contract-first distributed Order Saga (OpenAPI 3.1 + AsyncAPI/MQTT + SQL/sqlc + compensation + `.clef/contract_first.go`) |

Run unit tests:
```bash
go test -v ./internal/...
```

---

## 📚 Documentation & Guides

* **[Testing Guide (Hands-On Walkthroughs)](docs/TESTING_GUIDE.md)** — Step-by-step manual tests covering `-human` mode, `traces.jsonl` auditing, zero-token `gopls rename`, `-race` auto-healing, topological DAG, Delve snapshots, SSA `nilness`, and MCP IDE setup.
* **[Project History & Architecture Evolution](HISTORY.md)** — How `gojig` evolved from a 12 GB VRAM PoC into a portable deterministic Agent Harness.
* **[Roadmap & Backlog](TODO.md)** — Completed milestones and upcoming features.
* **[Automated Demo Clip Recorder](docs/RECORDER_CLI.md)** — Headless 1080p clip recording with VS Code Web + Playwright.

## Continue Timeouts & Tool Policies (Auto-Approve)

The generated `.continue/mcpServers/gojig.yaml` config sets `connectionTimeout: 300000` (300 s) so slow local LLMs or long `go` commands do not time out prematurely.

To auto-approve MCP tools without clicking *Continue* on every call, configure `~/.continue/permissions.yaml`:

```yaml
allow:
  - mcp__gojig__*
  - mcp__rustjig__*
  - mcp__tsjig__*
ask:
  - Bash
exclude: []
```

Changes to `~/.continue/permissions.yaml` take effect on the next Continue session. You can also toggle policies from the Continue **tools icon** in the chat bar.
