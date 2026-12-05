# History & Evolution of `gojig`

This document chronicles the engineering evolution and design decisions that took this project from a small local PoC to **`gojig`**: an open-source, deterministic Agent Harness and MCP server for Go.

---

## Phase 0 — The Initial PoC: *System 1 + AST + System 2* on Consumer Hardware
The project started with a practical question: **can a small local LLM running on a consumer 12 GB GPU write production-grade Go code without hallucinating?**

The initial prototype (`go-clef-agent`) combined three pieces:
1. **System 1 (Decision Router)**: `Clef-Flash 9B` to classify developer intent and candidate symbols with confidence thresholds.
2. **Deterministic Context (`gopls`)**: Go's native LSP/MCP server to locate real symbols, references, and compiler diagnostics.
3. **System 2 (Code Generator)**: Local `Qwen 2.5 Coder` applying scoped edits in a closed verification loop against the compiler and `go test`.

---

## Phase 1 — Surgical Patching, Closed-Loop TDD, and Safe Transactions
Early runs proved that asking small models for full-file rewrites burns tokens and causes accidental function truncation. This led to the first core rails:
* **Whitespace-tolerant fuzzy patching (`internal/agent/patch.go`)**: search/replace blocks with normalized indentation matching, mismatch protection, and automatic `goimports` + `gofmt`.
* **Surgical test failure filtering (`internal/agent/test_filter.go`)**: parses the exact failing assertion and extracts only the failing test and function under test via AST (~80% prompt reduction).
* **Closed-loop TDD (`ensureFeatureTests`)**: statically detects existing tests and synthesizes unit tests for new behavior.
* **Transactional rollback (`internal/agent/transaction.go`)**: in-memory snapshots + workspace-scoped Git rollback on failure, or clean conventional commit on 100% pass.

---

## Phase 2 — Native Go Guardrails, Delve Snapshots, and Human Mode (0 Tokens)
The codebase moved to canonical Go layout (`cmd/`, `internal/`, `sandboxes/`) and evolved into a **Go-native neuro-symbolic exoskeleton**:
* **Topological multi-package orchestration (`04_clean_arch`)**: dependency DAG (`domain -> repo -> service`) injecting exported API skeletons (`ExtractExportedPackageSkeleton`) so upper layers compile cleanly on the first pass.
* **Zero-token static analysis**: `go vet`, SSA analyzers (`nilness`, `fieldalignment`), interface satisfaction checks (`go/types.MissingMethod`), goroutine leak detection (`runtime.NumGoroutine`), and deterministic `gopls rename` at **0 LLM tokens**.
* **Data race hunter (`03_concurrency`)**: `go test -race` + concurrent read/write parsing for automatic `sync/atomic` / `sync.Mutex` healing.
* **Ephemeral Delve runtime snapshots (`internal/debug/`)**: non-blocking one-shot breakpoints via `dlv rpc2` capturing arguments, locals, and stack frames on test failure (exposed via MCP as `go_debug_snapshot`).
* **Human LLM Mode (`-human`)**: the developer acts as System 2 at 0 LLM tokens while the harness prepares surgical context, formats edits, runs all verification gates, and records comparable diffs in `traces.jsonl`.

---

## Phase 3 — Library Discovery & Relative Workspace Search (`05_discovery_and_relative`)
To eliminate hallucinated third-party APIs and missed local helpers:
* **Level 1 Discovery (`go_discover_package`)**: searches Stdlib, Awesome-Go, GitHub, and GitLab while filtering strictly for permissive licenses (MIT, Apache-2.0, BSD) and checking `go.mod`.
* **Level 2 AST Inspection (`go_inspect_package`)**: ephemerally downloads packages to the Go module cache and extracts canonical exported AST signatures.
* **Relative workspace search (`go_search_relative_code`)**: local embeddings support with a zero-dependency pure-Go fallback (BM25 + trigrams in microseconds, no Docker or GPU required).

---

## Phase 4 — "The Funnel and the Walls": Style & Architecture Harness
To prevent an LLM from breaking team architecture or idioms even when code compiles and passes tests:
* **Dynamic Phase 3 rules (`internal/agent/lint.go`)**: integrates `golangci-lint` + `ruleguard` loading custom AST rules from `.clef/*.go` at runtime without recompiling, paired with the `go_add_style_rule` MCP tool.
* **Scale validation**:
  * `06_style_harness`: custom style, hexagonal architecture, resilience, and concurrency rules.
  * `07_design_patterns`: all **12 *Head First Design Patterns*** enforced via prescriptive `ruleguard` walls and `gremlins` mutation testing.
  * `08_pet_clinic` & `09_online_store`: multi-package applications built end-to-end through the MCP server.
* **IDE integration (`ovms-tool-proxy`)**: SSE proxy promoting JSON tool blocks from local models to standard `tool_calls` for Continue / Roo Code / Cursor.

---

## Phase 5 — Real 12 GB VRAM Budget & Optional `Clef`
On a real 12 GB VRAM GPU, running `Qwen 7B` (~4.2 GB) + `Clef-Flash 9B` (~6.8 GB with KV-cache) consumed ~11.7 GB just to run 5 lightweight multiple-choice routing decisions.

The decision router was refactored so `Clef-Flash` is **optional**: by default (`CLEF_ENDPOINT=slm`), those lightweight routing calls go to the primary SLM (`qwen2.5-coder:7b`), freeing ~6.8 GB of VRAM and removing the hard dependency on a specific router model.

---

## Phase 6 — Birth of `gojig` (From Sandbox PoC to Open-Source Repo)
At this point, `go-clef-agent` no longer reflected what the tool had become:
1. `Clef` was now optional.
2. It was no longer just an autonomous agent, but a **deterministic Agent Harness + MCP server** usable from any IDE or in `-human` mode.

After checking GitHub and YouTube for naming collisions, the project was named **`gojig`** — after a workshop *jig* that guides a tool for repeatable precision even with modest hardware — and extracted into its own **Apache-2.0** repository:
* Canonical Go module `github.com/equilibristofgo/gojig` and `cmd/gojig` binary.
* Backend-agnostic configuration via `.env.example` (`SLM_ENDPOINT`, `SLM_MODEL`, `CLEF_ENDPOINT`, `EMBEDDINGS_ENDPOINT`) supporting Ollama, llama.cpp, vLLM, LM Studio, OVMS, or `-human` mode.
* Personal local startup scripts isolated in `custom/` (gitignored) and portable health checking via `status_services.sh`.

---

## Next Horizon (Part 2 — Production & Legacy Repositories)
With `gojig` cleanly packaged, the next milestones target real-world legacy Go repositories:
1. **Embedded community `golangci-lint` baseline**: immediate value out of the box even when a repo has no `.golangci.yml`.
2. **`canonical_example` in `ruleguard`**: surgical injection of a real exemplar file from the repo whenever a rule triggers.
3. ***Shrinking Baseline* (`.clef/baseline.json`)**: freeze legacy technical debt so existing code doesn't block pipelines while blocking any new violation and automatically shrinking the baseline as files are cleaned.
4. **Git convention mining (`go_mine_conventions`)**: mine competing patterns from Git history so *Git proposes and the human decides* which rules to codify.
