# Evidence: Pattern 10 — Facade (*Home Theater Facade*)

**Reference:** *Head First Design Patterns*, Ch. 7 (*Being Adaptive — Home Theater Facade*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Manual subsystem orchestration

- `StartMovieManually(amp, proj, lights, movie)` forced the client to know about and coordinate `Amplifier`, `Projector`, and `TheaterLights`.

## Act 2 · Guardrail via MCP (`go_add_style_rule`, `0.18s`)

- Installed `noManualTheaterOrchestration` in [.clef/gof_facade.go](./.clef/gof_facade.go) — intercepted `theater.go:22:1` in 0 tokens, prescribing `HomeTheaterFacade`.

## Act 3 · The Funnel in action (`12.29s`, `exit=0`, 0 human edits to `theater.go`)

- `Qwen-Coder` synthesized `HomeTheaterFacade` (`NewHomeTheaterFacade`, `WatchMovie`, `EndMovie`), passing everything in **12.29 seconds**.

### Verified Final Result
- `ruleguard` (`.clef/gof_facade.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **Killed: 1, Lived: 0, Not covered: 0 → Test efficacy: 100.00%, Mutator coverage: 100.00%**
