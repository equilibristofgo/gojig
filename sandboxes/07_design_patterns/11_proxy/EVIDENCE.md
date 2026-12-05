# Evidence: Pattern 11 — Proxy (*Protection & Caching Proxy*)

**Reference:** *Head First Design Patterns*, Ch. 11 (*Controlling Object Access — Proxy Pattern*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Authorization mixed into the real service

- `RealReportService.Fetch(role, id)` mixed the authorization check (`role != "admin"`) with loading the actual report.

## Act 2 · Guardrail via MCP (`go_add_style_rule`, `0.14s`)

- Installed `noAuthInsideRealService` in [.clef/gof_proxy.go](./.clef/gof_proxy.go) — intercepted `proxy.go:11:1` in 0 tokens, prescribing `ReportFetcher` + `AuthReportProxy` (access control + caching).

## Act 3 · The Funnel in action (`28.81s`, `exit=0`, 0 human edits to `proxy.go`)

- `Qwen-Coder` separated `RealReportService` from `AuthReportProxy` (satisfying `var _ ReportFetcher = (*AuthReportProxy)(nil)`), blocking guests without invoking the real service and caching repeated requests.

### Verified Final Result
- `ruleguard` (`.clef/gof_proxy.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **Killed: 4, Lived: 0, Not covered: 0 → Test efficacy: 100.00%, Mutator coverage: 100.00%**
