# Evidence: Pattern 04 — Observer (*Weather Station*)

**Reference:** *Head First Design Patterns*, Ch. 2 (*Keeping your Objects in the Know — Weather Station*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Pure Business Requirement (Without Mentioning Observer)

**MCP Call (`-human` → `gojig`):**
- `implement_go_feature` (`29.82s`): requested that `WeatherStation.SetMeasurements` update `CurrentDisplay` and `MaxTempDisplay`.
- `Qwen-Coder` coupled `w.MaxTemp` and `w.maxTempDisplay` directly inside `WeatherStation` (and `gremlins` also caught a `>` vs `>=` mutant).

## Act 2 · Wall via MCP (`go_add_style_rule`)

- `go_add_style_rule` (`0.16s`) → [.clef/gof_observer.go](./.clef/gof_observer.go): forbids `$w.MaxTemp = $_` in `WeatherStation` and prescribes the `Observer` interface (`Update(temp, humidity float64)`), `Register`/`Remove`, and decoupled observers.

## Act 3 · The Funnel in Action (`29.07s`, `exit=0`, 0 Human Edits in `weather.go`)

- In 3a, `gremlins` caught 2 surviving mutants (including `observer == o` → `observer != o` in `Remove`).
- In 3b (`29.07s`, `exit=0`), `Qwen-Coder` synthesized the **complete Observer Pattern** (`Observer`, `Register`, `Remove`, `CurrentDisplay`, `MaxTempDisplay`), passing `gopls`, `go vet`, `ruleguard` (local + generic), `golangci-lint`, `go test -race`, and `gremlins` on the first pass.

### Verified Final Result
- `ruleguard` (`.clef/gof_observer.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **Killed: 5, Lived: 0, Not covered: 0 → Test efficacy: 100.00%, Mutator coverage: 100.00%**
