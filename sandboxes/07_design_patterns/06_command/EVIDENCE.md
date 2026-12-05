# Evidence: Pattern 06 — Command (*Home Automation Remote Control*)

**Reference:** *Head First Design Patterns*, Ch. 6 (*Encapsulating Invocation — Home Automation Remote*).  
**Full JSON-RPC log:** [mcp_calls.jsonl](./mcp_calls.jsonl) | **Agent trace:** [agent_trace.jsonl](./agent_trace.jsonl)

---

## Act 1 · Remote Control Coupled to Concrete Devices

- `RemoteControl` held `Light *Light` and `Fan *Fan` and dispatched via `switch action` (`"light_on"`, `"fan_on"`, ...), preventing adding new devices or implementing `Undo()`.

## Act 2 · Wall via MCP (`go_add_style_rule`, `0.14s`)

- Installed `noSwitchOnRemoteAction` in [.clef/gof_command.go](./.clef/gof_command.go): forbids `switch $action` on `string` (≥3 cases) and prescribes the `Command` interface (`Execute() string`, `Undo() string`), `LightOnCommand`, `FanOnCommand`, and a decoupled `RemoteControl` with `SetCommand`, `Press`, and `Undo`.

## Act 3 · The Funnel in Action (`41.10s`, `exit=0`, 0 Human Edits in `remote.go`)

- In 3a (`55.82s`), `Qwen-Coder` implemented the entire Command pattern with all checks green, but `gremlins` caught **1 single surviving mutant** in `SetCommand` (`slot >= len(r.slots)` → `slot > len(r.slots)` because an out-of-bounds `SetCommand(2, ...)` test was missing).
- In 3b (`41.10s`, `exit=0`), with boundary assertions added to `remote_test.go`, Qwen even improved `SetCommand` to return an idiomatic Go `error` and passed every verification on the first pass.

### Verified Final Result
- `ruleguard` (`.clef/gof_command.go` + `gof_generic.go`): **PASS (0 violations)**
- `golangci-lint run ./...` + `go vet ./...` + `go test -race`: **PASS**
- `gremlins unleash ./...`: **Killed: 10, Lived: 0, Not covered: 0 → Test efficacy: 100.00%, Mutator coverage: 100.00%**
