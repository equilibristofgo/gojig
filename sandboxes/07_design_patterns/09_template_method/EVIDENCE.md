# Evidence: Pattern 09 — Template Method (*Caffeine Beverage with Hook*)

**Reference:** *Head First Design Patterns*, Ch. 8 (*Encapsulating Algorithms — Caffeine Beverage with Hook*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Duplicated recipe skeleton

- `PrepareCoffee` and `PrepareTea` duplicated `"boil water"` and `"pour in cup"` in each function.

## Act 2 · Guardrail via MCP (`go_add_style_rule`, `0.11s`)

- Installed `noDuplicatedRecipeSkeleton` in [.clef/gof_template_method.go](./.clef/gof_template_method.go), refined with `m["brew"].Text.Matches("^\"")` to intercept only duplicated string literals and **never** produce a false positive on the `b.Brew()` call in the real Template Method.

## Act 3 · The Funnel in action (`10.12s`, `exit=0`, 0 human edits to `beverage.go`)

- `Qwen-Coder` synthesized `BeverageSteps` (`Brew`, `AddCondiments`, `WantsCondiments`), the single template `PrepareRecipe(b BeverageSteps) []string`, and the `*Coffee` and `*Tea` receivers, passing everything in **10.12 seconds**.

### Verified Final Result
- `ruleguard` (`.clef/gof_template_method.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **0 lived mutants**
