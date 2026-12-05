# Evidence: Pattern 05 — Singleton (*Chocolate Boiler*)

**Reference:** *Head First Design Patterns*, Ch. 5 (*One of a Kind Objects — Chocolate Boiler*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Naive Lazy Singleton (Green in `go test`, Red in `-race`)

- `GetBoiler()` did `if instance == nil { instance = &ChocolateBoiler{empty: true} }`.
- `go test -v ./...` with 32 goroutines: **PASS** (false sense of security).
- `go test -race ./...`: **FAIL — `WARNING: DATA RACE`** at `boiler.go:13` vs `boiler.go:14`.

## Act 2 · Wall via MCP (`go_add_style_rule`, `0.14s`)

- Installed `preferSyncOnceForSingleton` in [.clef/gof_singleton.go](./.clef/gof_singleton.go) (the same rule from the generic `gof_generic.go` pack).
- `ruleguard` intercepted `boiler.go:13:2` in **0 tokens**, prescribing `sync.Once`.

## Act 3 · The Funnel + Real Go Concurrency Finding (Non-Reentrant `sync.Mutex`)

1. In 3a (`50.75s`), Qwen declared `*sync.Once` (nil pointer → panic, clean rollback).
2. In 3b, Qwen properly generated `var once sync.Once` + `b.mu.Lock()`, **but hit the classic Go deadlock**: inside `Fill()` while holding `b.mu.Lock()`, it called `b.IsEmpty()`, which also acquires `b.mu.Lock()` (`sync.Mutex` in Go is not reentrant).
3. With a `-human` touch (reading `b.empty` / `b.boiled` directly under the lock), the final result passes **everything**:

### Verified Final Result
- `ruleguard` (`.clef/gof_singleton.go` and `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...`: **PASS**
- `go test -race -v ./...` (32 concurrent goroutines + `Fill → Boil → Drain` cycle): **PASS (0 data races)**
- `gremlins unleash ./...`: **0 surviving mutants**
