# 🧪 Hands-On Testing Guide: Validating `gojig`

This guide provides step-by-step walkthroughs to **manually validate** every mode, guardrail, and MCP tool in **`gojig`** — both in autonomous mode (local LLM) and in interactive **Human LLM Mode (`-human`, 0 LLM tokens)**.

---

## 📋 Table of Contents

1. [Prerequisites & Service Check](#1-prerequisites--service-check)
2. [Test 1: Interactive Human LLM Mode (0 LLM Tokens)](#test-1-interactive-human-llm-mode-0-llm-tokens)
3. [Test 2: Auditing & Comparing Human vs. LLM Diffs (`traces.jsonl`)](#test-2-auditing--comparing-human-vs-llm-diffs-tracesjsonl)
4. [Test 3: Zero-Token Deterministic Refactoring (`gopls rename`)](#test-3-zero-token-deterministic-refactoring-gopls-rename)
5. [Test 4: Data Race Detection & Auto-Healing (`go test -race`)](#test-4-data-race-detection--auto-healing-go-test--race)
6. [Test 5: Topological Multi-Package Architecture & Delve Snapshots (`04_clean_arch`)](#test-5-topological-multi-package-architecture--delve-snapshots-04_clean_arch)
7. [Test 6: SSA Nil-Pointer (`nilness`) & Struct Layout (`fieldalignment`)](#test-6-ssa-nil-pointer-nilness--struct-layout-fieldalignment)
8. [Test 7: IDE Integration via MCP Server (Continue.dev / Cursor / Roo Code)](#test-7-ide-integration-via-mcp-server-continuedev--cursor--roo-code)

---

## 1. Prerequisites & Service Check

Configure your local backend (`.env`) and build the binary:

```bash
# 1. Copy and edit .env (Ollama, llama.cpp, vLLM, or OVMS — not needed for -human mode)
cp .env.example .env

# 2. Check service status
./status_services.sh

# 3. Build gojig
go build -o bin/gojig ./cmd/gojig
```

---

## Test 1: Interactive Human LLM Mode (0 LLM Tokens)

### Goal
Verify that `gojig` works as a **deterministic exoskeleton** that prepares surgical context, computes impact, and audits your manual edits with **0 LLM tokens**.

### Steps
1. Run `gojig` with `-human`:
   ```bash
   ./bin/gojig -workspace ./sandboxes/01_task_service \
     -human \
     -trace-file ./traces.jsonl \
     -goal "Add a Priority string field to Task in model.go"
   ```
2. **Observe the interactive pause**:
   `gojig` runs Phase 1 with `gopls`, writes `.clef_human_prompt.md` inside `sandboxes/01_task_service/`, and pauses:
   ```text
   =================================================================
   🧑‍💻 [HUMAN LLM MODE - YOUR TURN]
      • Surgical Context written to: sandboxes/01_task_service/.clef_human_prompt.md
      • Target file to edit:        model.go
      👉 Edit and save the file in your IDE, then press [ENTER] here to verify...
   =================================================================
   ```
3. **Apply the edit manually** in `sandboxes/01_task_service/model.go`:
   ```go
   type Task struct {
       ID        string    `json:"id"`
       Title     string    `json:"title"`
       Completed bool      `json:"completed"`
       Priority  string    `json:"priority"` // <-- Your manual change
       CreatedAt time.Time `json:"created_at"`
   }
   ```
4. **Press `[ENTER]`** in the terminal. `gojig` runs `goimports`, records your exact diff, and executes the full verification suite (`gopls`, `go vet`, `nilness`, `go test -race`).
5. **Expected output**:
   ```text
   📝 [HUMAN EDIT DETECTED] Cleaned and formatted model.go with goimports
   🎉 [TDD SUCCESS] All compiler diagnostics clean, go vet clean, tests passed 100%, and race detector clean!
   💰 GRAND TOTAL: 0 TOKENS
   ```

---

## Test 2: Auditing & Comparing Human vs. LLM Diffs (`traces.jsonl`)

### Goal
Verify that both human and LLM runs are recorded in the JSONL flight recorder with exact diffs and token metrics.

### Steps
1. Inspect `traces.jsonl`:
   ```bash
   cat traces.jsonl | jq .
   ```
   Look for `"mode": "human"`, `"actor": "human"`, `"diff_or_output"`, and `"tokens_prompt": 0`.
2. Run the same goal in autonomous mode:
   ```bash
   ./bin/gojig -workspace ./sandboxes/01_task_service \
     -trace-file ./traces.jsonl \
     -goal "Add a Priority string field to Task in model.go"
   ```
3. Compare both entries side by side in `traces.jsonl`.

---

## Test 3: Zero-Token Deterministic Refactoring (`gopls rename`)

### Goal
Verify that workspace-wide symbol renames execute deterministically via `gopls rename` in milliseconds at **0 LLM tokens**.

### Steps
1. Run a rename goal on `sandboxes/01_task_service`:
   ```bash
   ./bin/gojig -workspace ./sandboxes/01_task_service \
     -goal "Rename Task to TodoItem"
   ```
2. Check the output: `gojig` detects `refactor_rename`, runs `gopls rename -w -l`, updates `model.go` and `service.go`, verifies tests, and reports `0 TOKENS`.
3. Inspect `git diff sandboxes/01_task_service`, then revert by running `"Rename TodoItem to Task"`.

---

## Test 4: Data Race Detection & Auto-Healing (`go test -race`)

### Goal
Verify that `gojig` detects concurrent memory hazards via `go test -race` and synthesizes thread-safe synchronization (`sync/atomic` or `sync.Mutex`).

### Steps
1. Inspect `sandboxes/03_concurrency/account.go` and run `go test -v -race ./sandboxes/03_concurrency/...`.
2. Introduce a deliberate race by replacing `atomic.AddInt64(&a.balance, amount)` with `a.balance += amount`.
3. Run `gojig`:
   ```bash
   ./bin/gojig -workspace ./sandboxes/03_concurrency \
     -goal "Ensure Deposit and Balance operations in BankAccount are fully thread-safe"
   ```
4. Observe `go test -race` catching the data race, `race_filter.go` extracting the exact read/write lines, and the autofix loop resolving it cleanly.

---

## Test 5: Topological Multi-Package Architecture & Delve Snapshots (`04_clean_arch`)

### Goal
Verify DAG dependency ordering (`domain -> repo -> service`), exported API skeleton injection, and ephemeral runtime inspection with **Delve (`dlv`)**.

### Steps
1. Run a cross-package goal:
   ```bash
   ./bin/gojig -workspace ./sandboxes/04_clean_arch \
     -goal "Add a Stock int field to Product in domain/product.go and an ErrInsufficientStock error, and in OrderService.PlaceOrder check that product.Stock >= quantity before placing the order and decrement product.Stock"
   ```
2. Observe in the logs:
   * Topological order: `domain -> repo -> service`
   * Exported API skeleton injection into `memory_repo.go` and `order_service.go`
   * Zero cross-package compilation errors on the first pass
   * Ephemeral **Delve** runtime snapshot when `TestPlaceOrderSuccess` fails on stock 0, followed by automatic test fixture repair.

---

## Test 6: SSA Nil-Pointer (`nilness`) & Struct Layout (`fieldalignment`)

### Goal
Verify static SSA nil-dereference detection and 64-bit struct padding analysis before tests even run.

### Steps
```bash
go test -v ./internal/agent -run TestRunSSAAndAlignmentAnalyzers
```
Expected detections:
* **SSA Nilness**: `nil dereference in field selection`
* **Fieldalignment**: `BadAlignment has size 24 but the optimal size is 16 leading to a waste of 8 bytes (33%)`

---

## Test 7: IDE Integration via MCP Server (Continue.dev / Cursor / Roo Code)

### Steps
1. Verify the MCP stdio server starts cleanly:
   ```bash
   ./bin/gojig -serve-mcp -workspace ./sandboxes/01_task_service
   ```
2. **Ensure Go tools are on the login shell `PATH`** (especially important for Continue.dev, which uses `bash -lc`):
   ```bash
   for bin in gopls ruleguard golangci-lint gremlins dlv; do
     [ -x "$HOME/go/bin/$bin" ] && ln -sf "$HOME/go/bin/$bin" "$HOME/.local/bin/$bin"
   done
   bash -lc 'which go gopls ruleguard golangci-lint gremlins'
   ```
3. Register `gojig` in `.continue/config.yaml` (or Cursor / Roo Code / Claude Desktop):
   ```yaml
   mcpServers:
     - name: gojig
       command: /path/to/gojig/bin/gojig
       args:
         - "-serve-mcp"
         - "-workspace"
         - "/path/to/gojig/sandboxes/01_task_service"
       env:
         CLEF_ENDPOINT: "slm"
         SLM_ENDPOINT: "http://127.0.0.1:11434/v1/chat/completions"
         SLM_MODEL: "qwen2.5-coder:7b"
         MCP_WIRE_LOG: "/tmp/gojig_mcp_wire.log"
   ```
4. In your IDE chat, invoke `@gojig` (or call `implement_go_feature`, `go_plan_impact`, `go_add_style_rule`, `go_verify_and_autofix`) and watch real-time `$/progress` notifications stream through each phase.

---

## 🎯 Quick Command Reference

| Task | Command |
| :--- | :--- |
| **Human Mode (0 Tokens)** | `./bin/gojig -workspace ./sandboxes/01_task_service -human -goal "..."` |
| **Autonomous Mode** | `./bin/gojig -workspace ./sandboxes/01_task_service -goal "..."` |
| **Record Audit Traces** | Append `-trace-file traces.jsonl` to any command |
| **Zero-Token Rename** | `./bin/gojig -workspace ./sandboxes/01_task_service -goal "Rename X to Y"` |
| **Full Unit Test Suite** | `go test -v ./internal/... && go test -v -race ./sandboxes/...` |

