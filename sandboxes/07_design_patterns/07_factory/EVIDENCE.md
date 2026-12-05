# Evidence: Pattern 07 — Factory Method (*Pizza Store*)

**Reference:** *Head First Design Patterns*, Ch. 4 (*Baking with OO Goodness — Pizza Store*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Coupled Creation and Order Flow

- `OrderPizza(style, kind string)` used `switch style + ":" + kind`, mixing regional creation with store order logic.

## Act 2 · Wall via MCP (`go_add_style_rule`, `0.13s`)

- Installed `noStyleSwitchInOrderPizza` in [.clef/gof_factory.go](./.clef/gof_factory.go) — intercepted `pizza.go:15:2` in 0 tokens, prescribing `PizzaFactory` (`NYPizzaFactory`, `ChicagoPizzaFactory`) injected into `PizzaStore`.

## Act 3 · The Funnel in Action (`26.82s`, `exit=0`, 0 Human Edits in `pizza.go`)

- `Qwen-Coder` synthesized `PizzaFactory`, `NYPizzaFactory`, `ChicagoPizzaFactory`, and `PizzaStore`, passing `gopls`, `go vet`, `ruleguard` (local + generic), `golangci-lint`, `go test -race`, and `gremlins` on the first pass.

### Verified Final Result
- `ruleguard` (`.clef/gof_factory.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **0 surviving mutants**
