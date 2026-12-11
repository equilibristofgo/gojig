# Roadmap & Backlog (TODO)

This document tracks implemented capabilities, design principles, and the prioritized roadmap for **`gojig`** (Deterministic Agent Harness & MCP Server for Go).

---

## 🎯 Next Milestones (Part 2 — Production & Legacy Repositories)

- [x] **Embedded Community Linter Baseline (`golangci-lint` v2)**:
  - Curated default profiles (`minimal`, `standard`, `strict`, `off`) in [internal/agent/lint.go](internal/agent/lint.go) when the target repository has no `.golangci.yml`, transparent v1→v2 translation for legacy configs, and package-scoped linting (`PackagePatternsForFiles`).
  - Exposed `go_lint_preset` via MCP ([internal/mcp/server.go](internal/mcp/server.go)) and `-lint-preset` via CLI.
- [x] **`Canonical example: <path>` in `ruleguard` (`go_add_style_rule`)**:
  - `StyleRuleRequest.CanonicalExample` appends `Canonical example: <path>` to ruleguard `Report(...)` messages and surgically injects the real exemplar file (or AST skeleton) into the repair prompt on rule violation.
- [x] ***Shrinking Baseline* (`.clef/baseline.json`) for Legacy Repos**:
  - Implemented in [internal/agent/baseline.go](internal/agent/baseline.go) (`go_baseline_snapshot` / `-baseline-snapshot`): snapshots existing violations with line-shift-resilient fingerprints, blocks any new violation, and automatically shrinks `.clef/baseline.json` as files are cleaned.
- [x] **Git Convention Mining (`go_mine_conventions`)**:
  - Implemented in [internal/agent/mine_conventions.go](internal/agent/mine_conventions.go) (`go_mine_conventions` / `-mine-conventions`): mines competing Go patterns from AST (`go/parser`) + Git creation history (`git log --diff-filter=A`) using *«Git proposes, the human decides»* to generate `.clef/*.go` rules, canonical examples, and baselines.
- [x] **A/B Telemetry Benchmark (`Zero-Token` vs. `Full DSL` vs. `Preventive One-Liner`)**:
  - Implemented in [internal/agent/rule_prompt.go](internal/agent/rule_prompt.go) (`-rule-mode=zero-token|full-dsl|one-liner` and `-ab-summary <traces.jsonl>`): records prompt/output tokens, latency, rounds, and first-pass success rate per strategy.
- [x] **Local Inference Simplification (`llama.cpp` + Vulkan Docker Compose)**:
  - Unified [docker-compose.yml](docker-compose.yml) with profiles (`vulkan-qwen35-9b`, `vulkan-7b`, `vulkan-14b`, `ranger`) and [Makefile](Makefile) (`make up-qwen35-9b`, `make up-7b`, `make status`, `make down`).
- [ ] **Local Model & Runtime Experiments (12 GB VRAM — Intel Arc B580)**:
  - **`Qwen3.5-9B` (`Q4_K_M`, ~5.3 GB) — `llama.cpp` Vulkan vs. `OpenVINO/Qwen3.5-9B-int4-ov` (OVMS `2026.4+`):**
    - Verified on `llama.cpp` Vulkan (`-ngl 99 -fa on -ctk q8_0 -ctv q8_0 --jinja`): native `finish_reason: "tool_calls"` (0 proxy needed), **114 tok/s prompt / 23 tok/s gen**.
    - Pending head-to-head for Episode 06: benchmark `OpenVINO/Qwen3.5-9B-int4-ov` (`--enable_tool_guided_generation`, explicit `cache_size` cap in `graph.pbtxt`) vs. `llama.cpp` Vulkan on **tokens/s, VRAM/KV-cache headroom, and long-session stability**.
  - **`Qwen3-Coder-30B-A3B-Instruct` (MoE 30B / 3.3B active):** pure XML coder tool calling with hybrid GPU+RAM offload (`-ngl 99 -ot ".ffn_.*_exps.=CPU"`, `Q4_K_M` or `UD-Q3_K_XL`) to benchmark quality vs. tokens/s against dense 9B.
  - **`Qwen2.5-Coder-14B` (`Q4_K_M` + `-ngl 40`) & Speculative Decoding (`-md`):** compare partial layer offload stability on Vulkan vs. OVMS OpenCL `CL_OUT_OF_RESOURCES`, plus optional `0.5B`/`1.5B` draft model for Go boilerplate speedup.
  - **CPU Micro-Evaluator (`Ranger-Mini 0.6B`, `-ngl 0`, ~400 MB RAM) & `llama-swap`:** optional 0-VRAM tool-call judge container (`--profile ranger`) and automatic on-demand model switching via `llama-swap`.

---

## ✅ Implemented Capabilities

- [x] **🎨 Deterministic Style & Architecture Harness (`golangci-lint` + dynamic `ruleguard`)**:
  - Integrated in Phase 3 ([internal/agent/lint.go](internal/agent/lint.go)): runs `golangci-lint` and dynamically loads all `.clef/*.go` AST rules without recompiling.
  - Exposes `go_add_style_rule` via MCP ([internal/mcp/server.go](internal/mcp/server.go)).
  - Validated across `06_style_harness`, all **12 GoF patterns** (`07_design_patterns`), `08_pet_clinic`, and `09_online_store`.
- [x] **🧬 Mutation Testing with `gremlins` (Step 3.5)**:
  - Integrated in [internal/agent/mutation.go](internal/agent/mutation.go) right after `go test -race` and goroutine leak checks (clean no-op if `gremlins` is not in `PATH`).
  - Feeds surviving mutants (`LIVED`) back into the test repair loop to enforce real assertions.
- [x] **🧠 Optional Decision Router (`CLEF_ENDPOINT=slm`)**:
  - Routes lightweight classification steps to the primary SLM (`qwen2.5-coder:7b`) by default, freeing ~6.8 GB VRAM on 12 GB GPUs while retaining optional `Clef-Flash` support.
- [x] **🔍 Multi-Source Open-Source Package Discovery (Level 1)**:
  - [internal/pkgs/](internal/pkgs/) searches Stdlib, Awesome-Go, GitHub, and GitLab with permissive license filtering (MIT, Apache-2.0, BSD) and `go.mod` pre-checks (`go_discover_package`).
- [x] **🔬 Surgical External Package AST Inspection (Level 2)**:
  - Ephemerally downloads packages to the Go module cache and extracts canonical exported signatures (`go_inspect_package`).
- [x] **🧭 Hybrid Semantic & Relative Workspace Search**:
  - [internal/embeddings/](internal/embeddings/) supports optional local embeddings with an automatic pure-Go BM25/trigram fallback (`go_search_relative_code`).
- [x] **🛡️ Native Go Zero-Token Guardrails**:
  - Interface satisfaction & stub generation (`go/types.MissingMethod`, [internal/agent/interface_check.go](internal/agent/interface_check.go)).
  - SSA nil-pointer dereference analysis (`nilness`) & struct padding (`fieldalignment`, [internal/agent/static_analyzers.go](internal/agent/static_analyzers.go)).
  - Goroutine leak detection ([internal/agent/leak_detector.go](internal/agent/leak_detector.go)) and `-race` auto-healing ([internal/agent/race_filter.go](internal/agent/race_filter.go)).
  - Zero-token workspace symbol refactoring via `gopls rename` ([internal/agent/rename.go](internal/agent/rename.go)).
- [x] **🐛 Ephemeral Runtime Debugging with Delve (`dlv rpc2`)**:
  - Non-blocking one-shot breakpoints capturing arguments, locals, and stack traces on test failures ([internal/debug/client.go](internal/debug/client.go), MCP tool `go_debug_snapshot`).
- [x] **🕸️ Topological Multi-Package Orchestration (`DAG`)**:
  - Leaf-to-root package ordering (`domain -> repo -> service`) with exported API skeleton injection ([internal/agent/topological.go](internal/agent/topological.go)).
- [x] **✂️ Surgical Patching, Auto-Imports & Closed-Loop TDD**:
  - Whitespace-tolerant fuzzy patching (`patch.go`), automatic `goimports`/`gofmt`, surgical test failure filtering (`test_filter.go`), automatic test synthesis, and transactional Git rollback (`transaction.go`).
- [x] **🧑‍💻 Human LLM Mode (`-human`) & JSONL Flight Recorder**:
  - Developer-in-the-loop mode at 0 LLM tokens with full diff and telemetry logging (`traces.jsonl`).
- [x] **📡 MCP Streaming Progress (`$/progress`) & `ovms-tool-proxy`**:
  - Real-time phase progress notifications for Continue.dev, Cursor, and Roo Code.

---

## 🏗️ Part 3 — Contract-First APIs, Database Verification & Dual-Audience Docs

- [ ] **🚀 Automated Verified Open-Source PR Generator (`go_prepare_pr`)**:
  - Turn verified `gojig` fixes on real open-source Go repositories (e.g. `nilerr` `sql.ErrNoRows` bug or lone `log.Printf` in `TwiN/gatus`) into clean, human-reviewed Pull Requests: dedicated branch, minimal atomic diff, 100% `go test -race` + linter pass, auto-generated PR description with evidence, and mandatory human sign-off before pushing (zero AI-slop PRs).
- [ ] **📜 OpenAPI Contract-First Workflow (`oapi-codegen` / `ogen` + `kin-openapi`)**:
  - Treat `openapi.yaml` as the single source of truth: lint & breaking-change check (`vacuum` / `oasdiff`) → deterministic `go generate` (`oapi-codegen` / `ogen`) at 0 LLM tokens → let `go/types.MissingMethod` auto-generate handler stubs so the SLM only writes business logic.
  - **Typed HTTP Test Clients & Contract Verification:** generate `ClientWithResponses` from the same `openapi.yaml` to drive `httptest.NewServer` integration tests with compile-time safety, wrapped with `kin-openapi/openapi3filter` so tests fail on any spec drift (plus optional schema-driven fuzzing).
  - **External Service Mocks & Replay:** for external APIs consumed by the app, generate contract-validated mock servers (`httptest` implementing the external spec's `ServerInterface` or `prism`/WireMock), deterministic HTTP record/replay cassettes (`go-vcr`), and `go generate` interface mocks (`mockery` / `gomock`) so Phase 3 runs 100% offline and deterministically.
- [ ] **🗄️ Deterministic Database Validation (`sqlc` + Ephemeral DB + SQL Linters)**:
  - **Static / Compile-Time:** integrate `sqlc generate` & `sqlc vet` (schema-aware SQL typechecking + custom rules banning `SELECT *` or unsafe queries) plus `golangci-lint` SQL checkers (`sqlclosecheck`, `rowserrcheck`) and `ruleguard` anti-SQL-injection rules.
  - **Runtime / Ephemeral:** verify migration roundtrips (`up` → `down` → `up`) and real query behavior against ephemeral SQLite (`t.TempDir()` / in-memory) or `testcontainers-go` (Postgres/MySQL) inside Phase 3, with optional `EXPLAIN` checks for unintended full-table scans.
- [ ] **📚 Self-Updating Dual-Audience Documentation (Humans + LLMs)**:
  - **Executable Living Docs (0 drift):** enforce Go `Example*()` testable docs, auto-export package DAG diagrams (`docs/architecture.mmd`) from `topological.go`, and run an AST dead-symbol/dead-path checker over `docs/`.
  - **LLM-Ready Index (`llms.txt` / `.clef/repo-map.md`):** deterministically regenerate a token-efficient map on green commits (packages, exported interfaces, `Canonical example` pointers, and 1-line summaries of active `.clef/*.go` rules) readable by both humans and any LLM agent.
  - **Automated "Why" (ADRs):** whenever `go_add_style_rule` or `go_mine_conventions` records a human decision, emit both the executable `.clef/*.go` rule and a concise ADR in `docs/adr/`.
- [ ] **🔐 Security & Supply-Chain Guardrails (`govulncheck` + `gitleaks`)**:
  - Run Go's official **`govulncheck`** (call-graph reachability analysis so it only alerts when vulnerable symbols are actually reachable) and **`gitleaks`** in Phase 3 to prevent hardcoded tokens, API keys, or secrets from ever landing in commits.
- [ ] **⚡ Resilience & Performance Regression Guardrails (`toxiproxy` / `httptest` Fault Injection + `benchstat`)**:
  - Inject deterministic network faults (timeouts, 503s, truncated bodies, `context.Context` cancellation) against external service mocks to verify retries, timeouts, and circuit-breaker behavior.
  - Run targeted `go test -bench` + **`benchstat`** comparisons on hot paths to catch unexpected allocation (`allocs/op`) or latency regressions introduced by agent edits.

---

## 📋 Future Backlog (Lower Priority)

1. **Interactive Clarification (`need_clarification`)**:
   - Pause and ask the user for clarification when router confidence drops below `0.60`.
2. **Multi-Entity Impact Graphs**:
   - Handle goals touching multiple independent domain entities in a single topological plan.
3. **MCP Read-Only Resources (`resources/list`, `resources/read`)**:
   - Expose `workspace://diagnostics` and `workspace://symbols` for passive IDE inspection.
4. **Interactive Terminal REPL**:
   - Optional standalone terminal UI for developers who want to run `gojig` outside an IDE.
5. **Diff-to-Rule Suggestions in `-human` Mode**:
   - Compare human diffs against SLM drafts and suggest new `.golangci.yml` linters or `.clef/*.go` rules with `[y/N]` confirmation.
6. **Optional Local SearXNG Meta-Search Backend**:
   - Rate-limit-free local package discovery across `pkg.go.dev`, GitHub, and GitLab.

---

## 💡 Core Design Principles

* **Zero-Token Until Violated:** Keep architectural rules in `.golangci.yml` and `.clef/*.go` instead of bloating the system prompt — 0 token overhead whenever the model behaves well.
* **Guiding Funnel vs. Blind Wall:** Every `ruleguard` `Report(...)` must be **prescriptive** (stating what pattern to use instead) and **locally fixable** within the file being edited.
* **Verification Ladder:**
  1. `golangci-lint`: standard Go hygiene and idioms (`errorlint`, `revive`, `bodyclose`).
  2. `ruleguard` (`.clef/*.go`): dynamic, zero-recompile structural and type-aware architectural rules.
  3. `go/analysis` + `go/ssa` + `go test -race` + `Delve` + `gremlins`: deep semantic, concurrency, runtime, and mutation verification.
