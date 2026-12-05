# Roadmap & Backlog (TODO)

This document tracks implemented capabilities, design principles, and the prioritized roadmap for **`gojig`** (Deterministic Agent Harness & MCP Server for Go).

---

## 🎯 Next Milestones (Part 2 — Production & Legacy Repositories)

- [ ] **Embedded Community Linter Baseline (`golangci-lint`)**:
  - Provide a curated default profile (`staticcheck`, `errcheck`, `errorlint`, `revive`, `gocritic`, `bodyclose`, `nilerr`, `gosec`) when the target repository has no `.golangci.yml`, while honoring existing team configs.
  - Optionally expose `go_lint_preset` (`minimal`, `standard`, `strict`) via MCP.
- [ ] **`Canonical example: <path>` in `ruleguard` (`go_add_style_rule`)**:
  - Allow rules to point to a real exemplar file in the repository and surgically inject its skeleton when a rule triggers.
- [ ] ***Shrinking Baseline* (`.clef/baseline.json`) for Legacy Repos**:
  - Snapshot existing violations (`go_baseline_snapshot`) so legacy code does not block pipelines, while blocking any new violation and automatically shrinking the baseline as files are cleaned.
- [ ] **Git Convention Mining (`go_mine_conventions`)**:
  - Mine competing patterns from Git history (`git log` + `go/parser`) using *«Git proposes, the human decides»* to generate `.clef/*.go` rules, Red/Green tests, and baselines.
- [ ] **A/B Telemetry Benchmark (`Zero-Token` vs. `Full DSL` vs. `Preventive One-Liner`)**:
  - Compare total tokens, latency, and first-pass success rate across prompt strategies using `traces.jsonl`.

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
