# Roadmap & Backlog (TODO)

This document tracks implemented capabilities, design principles, and the prioritized roadmap for **`gojig`** (Deterministic Agent Harness & MCP Server for Go).

---

## 🔧 Pending / Next Review

- [ ] **Timeout management** (review test conversations):
  - Check existing timeout handling in `tsjig` and align `gojig` behavior.
- [ ] **GitHub Actions: Node.js 20 deprecation warnings** (seen in `v0.2.0` run `52272638543`):
  - Upgrade `actions/checkout`, `actions/setup-go`, `actions/upload-artifact`, and `actions/download-artifact` to versions targeting Node.js 24 when available.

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

- [x] **🧭 Live Harness Introspection, Playbooks & Guardrail Receipt (`go_explain_harness` / `-explain`)**:
  - Implemented in [internal/agent/explain.go](internal/agent/explain.go) and exposed via MCP (`go_explain_harness`, [internal/mcp/server.go](internal/mcp/server.go)) and CLI (`-explain`, `-explain-scope`, `-explain-format`, [cmd/gojig/main.go](cmd/gojig/main.go)).
  - Probes live `PATH` binaries, `.golangci.yml` / embedded preset, active `.clef/*.go` rules, `.clef/baseline.json` count, package DAG, `Fuzz*`/`Benchmark*` targets, and documents ideal MCP tool workflows (`markdown`, `compact`, `json`).
  - Appends a compact **Guardrail Receipt** (`VerificationReceipt`) to Phase 3 summaries (`VerifyAndAutofixSummary` / `RunGoalWithSummary`) so humans and LLMs always see which guardrails ran, healed, or were skipped.
- [x] **🧪 Short Fuzz Testing & Escape/Benchmark Telemetry (Steps 3.6 & 3.7)**:
  - Wired [internal/agent/fuzz.go](internal/agent/fuzz.go) (`RunPackageShortFuzz` auto-discovering `Fuzz*` targets) and [internal/agent/optimizer.go](internal/agent/optimizer.go) (`RunEscapeAnalysis` + `RunQuickBenchmarks`) into Phase 3 ([internal/agent/orchestrator.go](internal/agent/orchestrator.go)).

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

- [x] **🚀 Automated Verified Open-Source PR Generator (`go_prepare_pr` / `-prepare-pr`)**:
  - Implemented in [internal/agent/pr_prep.go](internal/agent/pr_prep.go) and exposed via MCP (`go_prepare_pr`) + CLI (`-prepare-pr`, `-pr-title`): runs `go vet`, `go test -race -count=1`, native secret scan, and **living-docs freshness gate (`stale_slices == 0` when `.clef/doc_state.json` is active)**, generating an evidence-backed PR description with mandatory human sign-off (never auto-pushes).
- [x] **📜 OpenAPI Contract-First Drift Check (`CheckOpenAPIContracts` / `-audit-part3`)**:
  - Implemented in [internal/agent/part3_guardrails.go](internal/agent/part3_guardrails.go): validates `openapi.yaml`/`openapi.json` 3.x structure and cross-checks registered Go AST `HandleFunc` routes against spec paths at 0 LLM tokens to catch spec drift (extensible with `oapi-codegen`/`ogen`/`vacuum`).
- [x] **🗄️ Deterministic Database Safety Validation (`CheckDatabaseSafety` / `-audit-part3`)**:
  - Implemented in [internal/agent/part3_guardrails.go](internal/agent/part3_guardrails.go): statically audits `database/sql` calls and `*.sql` files at 0 LLM tokens for SQL injection risks (concatenation/`fmt.Sprintf`), `SELECT *`, and missing deferred `rows.Close()`, plus runs `sqlc vet` automatically when `sqlc.yaml` and `sqlc` are present.
- [x] **📚 Self-Updating Dual-Audience Living Docs (Antora `.adoc` + `.clef/repo-map.md` + Reverse MCP Interview)**:
  - Implemented in [internal/agent/doc_interview.go](internal/agent/doc_interview.go) and [internal/agent/doc_antora.go](internal/agent/doc_antora.go) (`go_doc_next_slice`, `go_doc_commit_slice`, `-doc-next`, `-doc-commit`, `-doc-render`, `scripts/antora_preview.sh`, `make docs-serve`).
  - Deterministic AST trait detection (`interface`, `errors`, `concurrency`, `aliasing`, `nondeterminism`, `http_routes`, `http_status`, `benchmarks`, `internal_deps`, `doc_comment_coverage`, `syntax`), topological leaf→root interviewing, dead-symbol check, GitHub `#L<line>` links, `-coverpkg=./...` per-function test coverage tables, `rules.adoc` Executable ADRs from `.clef/*.go`, offline Lunr search, and `.clef/repo-map.md` for LLMs — validated across all 9 sandboxes (`01`..`09`).
- [x] **🔐 Security & Supply-Chain Guardrails (`ScanWorkspaceSecrets` / `-audit-part3`)**:
  - Implemented in [internal/agent/part3_guardrails.go](internal/agent/part3_guardrails.go): zero-token native secret scanner (private keys, AWS keys, GitHub tokens, hardcoded credentials) wired into `go_audit_part3` and `go_prepare_pr` (extensible with `govulncheck` + `gitleaks`).
- [x] **⚡ Performance Regression Guardrails (`CompareBenchSamples` / `CheckBenchRegression`)**:
  - Implemented in [internal/agent/part3_guardrails.go](internal/agent/part3_guardrails.go): parses `go test -bench -benchmem` output and flags latency (`ns/op`) and allocation (`allocs/op`) regressions against `.clef/bench_baseline.txt`.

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

## Future: Automated `sqlc` Migration Mode (`-sqlc-migrate` / `go_sqlc_migrate`)
- [ ] **2-phase SLM-assisted `sqlc` migration pipeline** (learned from pilot on `vericool/registry-server/handlers_calibration.go` with Qwen 3.5 9B):
  - **Phase 1 (SQL extraction + `sqlc generate`)**: Qwen 3.5 9B reliably extracts queries into `queries/<mod>.sql` and self-heals `sqlc generate` errors in 1-2 attempts (~17s with KV cache).
  - **Phase 2 (Go refactoring)**: Requires (a) explicit call-pattern few-shot (`q := dbgen.New(db)` + `r.Context()`), (b) LSP/AST resolution of external DTO types referenced in the target file (e.g. `api.*` struct field types `float32` vs `float64`, `int` vs `int32`), (c) `thinking` mode enabled + surgical `SEARCH/REPLACE` hunks (instead of full-file rewrite) with multi-turn `assistant`/`user` compiler diagnostics to avoid deterministic 9B retry loops.
