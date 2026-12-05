# Evidence: Pattern 08 — Adapter (*Turkey-to-Duck Adapter*)

**Reference:** *Head First Design Patterns*, Ch. 7 (*Being Adaptive — Duck Adapter*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Type-switch on `any` in the client

- `DescribeBird(b any)` used `switch v := b.(type)` over `Duck` and `Turkey`, violating the Open/Closed Principle every time a new bird type is introduced.

## Act 2 · Guardrail via MCP (`go_add_style_rule`, `0.12s`)

- Installed `noTypeSwitchAdapterHack` in [.clef/gof_adapter.go](./.clef/gof_adapter.go) — intercepted `adapter.go:29:2` in 0 tokens, prescribing `TurkeyAdapter` + compile-time assertion `var _ Duck = (*TurkeyAdapter)(nil)`.

## Act 3 · The Funnel in action (`23.99s`, `exit=0`, 0 human edits to `adapter.go`)

- `Qwen-Coder` removed the type-switch, implemented `TurkeyAdapter`, `NewTurkeyAdapter`, and `DescribeDuck(d Duck)`, and passed all checks on the first pass.

### Verified Final Result
- `ruleguard` (`.clef/gof_adapter.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **Killed: 2, Lived: 0, Not covered: 0 → Test efficacy: 100.00%, Mutator coverage: 100.00%**
