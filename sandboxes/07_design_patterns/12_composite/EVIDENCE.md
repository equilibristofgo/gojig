# Evidence: Pattern 12 — Composite (*Menu & MenuItem Tree*)

**Reference:** *Head First Design Patterns*, Ch. 9 (*Well-Managed Collections — Iterator & Composite*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Tree traversal with type-switch on `[]any`

- `SumNodes(nodes []any)` used `switch v := n.(type)` over `*MenuItem` and `[]any`, preventing leaves and subtrees from being treated uniformly.

## Act 2 · Guardrail via MCP (`go_add_style_rule`, `0.12s`)

- Installed `noTypeSwitchTreeTraversal` in [.clef/gof_composite.go](./.clef/gof_composite.go) — intercepted `menu.go:13:3` in 0 tokens, prescribing `MenuComponent` implemented uniformly by `*MenuItem` and `*Menu`.

## Act 3 · The Funnel in action (`34.22s`, `exit=0`, 0 human edits to `menu.go`)

- `Qwen-Coder` synthesized the recursive `MenuComponent` tree (`MenuItem` + `Menu`, `TotalPrice()`, `ListNames()`), satisfying `var _ MenuComponent = (*MenuItem)(nil)` and `var _ MenuComponent = (*Menu)(nil)` on the first pass.

### Verified Final Result
- `ruleguard` (`.clef/gof_composite.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **verified (0 lived mutants)**
