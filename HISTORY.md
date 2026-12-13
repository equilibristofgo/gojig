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

## Phase 7 — Production & Legacy Repository Hardening (50k+ LOC & Vulkan Local Stack)
What had been outlined as "Part 2" moved from design to production-hardened implementation, tested against real-world 50k+ LOC legacy Go repositories:
* **Embedded `golangci-lint` v2 presets (`internal/agent/lint.go`)**: curated profiles (`minimal`, `standard`, `strict`, `off`) out of the box when a repo has no `.golangci.yml`, transparent v1→v2 config translation, `--path-mode=abs`, and package-scoped linting (`go_lint_preset` / `-lint-preset`).
* **`Canonical example: <path>` in `ruleguard` (`go_add_style_rule`)**: appends exemplar pointers to ruleguard `Report(...)` diagnostics and surgically injects the real canonical file (or AST skeleton) into the repair prompt whenever a rule triggers.
* ***Shrinking Baseline* (`.clef/baseline.json`, `internal/agent/baseline.go`)**: line-shift-resilient violation fingerprinting (`go_baseline_snapshot` / `-baseline-snapshot`) that freezes legacy debt, blocks new violations, and automatically shrinks the baseline as files are cleaned.
* **Git Convention Mining (`internal/agent/mine_conventions.go`)**: mines competing Go idioms from AST (`go/parser`) and Git creation history (`git log --diff-filter=A`) following *"Git proposes, the human decides"* (`go_mine_conventions` / `-mine-conventions`).
* **A/B Telemetry Benchmark (`internal/agent/rule_prompt.go`)**: measures `zero-token` vs. `full-dsl` vs. `one-liner` rule injection strategies (`-rule-mode`, `-ab-summary`).
* **50k+ LOC Legacy Hardening**: explicit file scope, 6 KB sibling context cap, untruncated baseline matching, workspace-root linting, and interface satisfaction guardrails strictly scoped to edited files.
* **Simplified Local Inference (`docker-compose.yml`, `Makefile`)**: unified `llama.cpp` + Vulkan profiles (verified on Intel Arc B580 12 GB with `Qwen3.5-9B` `Q4_K_M` delivering native `tool_calls` with zero proxy required), plus system Chromium auto-detection in `cmd/record_clip.py`.

---

## Phase 8 — Live Harness Introspection, Visual Reports, Fuzzing & Perf Telemetry
To make the harness self-documenting for both developers and external LLMs — and to extend Phase 3 verification beyond unit tests:
* **Live Harness Introspection & Playbooks (`internal/agent/explain.go`, `internal/agent/explain_visual.go`)**: `go_explain_harness` (MCP) and `-explain` (CLI) probe live `PATH` binaries, active `.golangci.yml` / preset, `.clef/*.go` rules, `.clef/baseline.json` debt count, workspace package DAG, and `Fuzz*`/`Benchmark*` targets, rendering `markdown`, `compact`, `json`, live **Mermaid** flowcharts, and standalone **HTML** reports.
* **Guardrail Receipt (`VerificationReceipt`)**: appends a compact per-run receipt to Phase 3 summaries (`VerifyAndAutofixSummary` / `RunGoalWithSummary`) showing which guardrails passed, healed, failed, or were skipped.
* **Short Fuzz Testing & Escape/Benchmark Telemetry (Steps 3.6 & 3.7)**: wired `RunPackageShortFuzz` (`internal/agent/fuzz.go`, auto-discovering `Fuzz*` targets) and `RunEscapeAnalysis` + `RunQuickBenchmarks` (`internal/agent/optimizer.go`) directly into Phase 3.

---

## Phase 9 — Reverse-MCP Living Documentation (Antora + Executable ADRs) & Part 3 Delivery Guardrails
Closing the trilogy with inversion-of-control living documentation and zero-token delivery gates:
* **Reverse-MCP Living Docs (`internal/agent/doc_interview.go`, `internal/agent/doc_antora.go`)**: `go_doc_next_slice` / `go_doc_commit_slice` (and `-doc-next` / `-doc-commit` / `-doc-render`) invert control so `gojig` inspects Go ASTs at 0 tokens, detects structural traits (`interface`, `errors`, `concurrency`, `aliasing`, `nondeterminism`, `http_routes`, `http_status`, `benchmarks`, `internal_deps`, `doc_comment_coverage`, `syntax`), interviews the LLM in topological leaf→root order, enforces a dead-symbol check, and tracks freshness via `.clef/doc_state.json`.
* **Dual-Audience Output (Antora `.adoc` + `.clef/repo-map.md`)**: separates 0-token deterministic `partials/*-facts.adoc` (with clickable GitHub `#L<line>` links) from verified narrative `pages/*.adoc`, adds `pages/rules.adoc` (Executable ADRs parsed from `.clef/*.go`), `pages/evidence.adoc` (tokens/time telemetry + `-coverpkg=./...` per-function coverage + imported `EVIDENCE.md`), offline Lunr search (`scripts/antora_preview.sh`), and a compact `.clef/repo-map.md` for LLMs — validated end-to-end across all 9 sandboxes (`01`..`09`).
* **Part 3 Deterministic Audit & Verified PR Delivery (`internal/agent/part3_guardrails.go`, `internal/agent/pr_prep.go`)**: `go_audit_part3` (`-audit-part3`) checks OpenAPI 3.x route drift, SQL injection / `SELECT *` / `rows.Close()` safety, hardcoded secrets, and benchmark regressions; `go_prepare_pr` (`-prepare-pr`) bundles `go vet`, `go test -race`, secret scan, and living-docs freshness into a human-sign-off-only PR draft (17 MCP tools total, all locked by `TestMCPServerToolCatalogParity` and `TestCLIFlagsDocumentedInHelp`).

---

## Phase 10 — Live 9B Hardening (v2): Dynamic MCP Phases, HATEOAS Snippets & Anti-Stub Walls
Stress-testing `sandboxes/10_sagas` end-to-end with **only local `qwen3.5:9b`** (Intel Arc B580 12 GB VRAM) inside Continue.dev + `ovms-tool-proxy` revealed four real-world small-model bottlenecks that drove a direct v2 upgrade:
* **Dynamic Phase-Aware MCP Router & Natural-Language `go_guide` (`internal/mcp/server.go`, `internal/mcp/phases.go`)**: exposing all 21 MCP tools alongside Continue's built-in tools consumed `5,762` prompt tokens before the first user word. Added `go_set_phase` (`design` | `build` | `delivery` | `all`), `-mcp-phase` / `GOJIG_MCP_PHASE`, `notifications/tools/list_changed`, 4 MCP Prompts (`prompts/list` + `prompts/get`), and 0-token natural-language `go_guide(intent)` — cutting live Continue prompt tokens from **`5,762` → `4,139` (−1,623 tokens/turn, 64.5% schema reduction)**.
* **HATEOAS Verification & Fast Deadlock Detection (`internal/agent/verify_hateoas.go`, `internal/agent/orchestrator.go`)**: `go_verify_and_autofix` now works directly after IDE edits without a prior `go_plan_impact`, runs `go test -race -count=1 -timeout 20s` (catching `sync.Mutex` deadlocks fast instead of hanging Continue's 60 s MCP timeout), embeds surgical **`SNIPPET ±5 lines`** with `>>` markers around every failing diagnostic (**0 `read_file` calls** needed in live A/B proof), and appends `STATUS` + `NEXT_STEP` directives.
* **Anti-Stub & QueryRow Guardrails (`internal/agent/contracts_gen.go`)**: added `QueryRow`/`QueryRowContext` to `.clef/contract_first.go` and created `.clef/anti_stubs.go` (`noEmptyProdMethod`, `noSwallowedMultiAssign`) blocking common 9B shortcuts (`publish(...) {}` and `_, _ = fn(...)`) at 0 tokens.
* **Observability & 12 GB VRAM Slot Tuning (`cmd/ovms-tool-proxy/main.go`, `docker-compose.yml`, `internal/slm/client.go`, `sandboxes/10_sagas/proxy_mcp_inspector.html`)**: added `-log-bodies` and native SSE `tool_calls` forwarding to `ovms-tool-proxy` (documented in `README.md` as optional for observability/legacy OVMS), added `SLM_DISABLE_THINKING=1`, pinned `-np 1` + `:8081/health` healthcheck in `docker-compose.yml` (giving the full 16k context window to the active slot), and archived the live captured `proxy_mcp_inspector.html` inside `sandboxes/10_sagas/`.

---

## Next Horizon (Post-Trilogy Extensions)
1. **Ephemeral DB & Network Fault Injection**: `testcontainers-go` migration roundtrips (`up → down → up`) and `toxiproxy` fault injection in Phase 3.
2. **Interactive Clarification & MCP Resources**: pause on low router confidence and expose `workspace://diagnostics` / `workspace://symbols`.
