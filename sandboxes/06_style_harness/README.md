# Sandbox 06: Style Harness (`golangci-lint` + `ruleguard`)

This sandbox demonstrates how to turn team or personal coding preferences into a **deterministic harness** using `golangci-lint` and dynamic `ruleguard` rules.

---

## 🎬 3-Act Walkthrough

### Act 1: "It compiles and passes tests, but it violates our style"
`notifier.go` compiles and passes `go test -race` cleanly, yet contains **3 classic LLM habits**:
1. Wraps errors with `fmt.Errorf("...: %v", err)` instead of `%w` (breaks `errors.Is` / `errors.As`).
2. Uses an unnecessary `else` block after a `return`.
3. Calls `time.Now()` directly instead of injecting a testable `Clock`.

Verification:
```bash
cd sandboxes/06_style_harness
go vet ./... && go test -race ./...
```
Result: **All green**.

---

### Act 2: "From code-review nitpick to deterministic rule"
Instead of burying preferences in a bloated system prompt that small models forget, we codify them in:
- `.golangci.yml`: enables `errorlint` (`%w`), `revive` (`indent-error-flow`), and `bodyclose`.
- `.clef/rules.go`: custom `ruleguard` AST rule forbidding direct `time.Now()` calls.

#### One-time tool installation
```bash
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
go install github.com/quasilyte/go-ruleguard/cmd/ruleguard@latest
```
*(Ensure `$(go env GOPATH)/bin` is on your `PATH`, and in a new module run `go get github.com/quasilyte/go-ruleguard/dsl`.)*

Run the style & architecture harness:
```bash
golangci-lint run ./...
ruleguard -rules .clef/rules.go,.clef/arch_hexagonal.go,.clef/resilience.go,.clef/concurrency.go ./...
```
Expected result: `golangci-lint` flags `errorlint` + `revive`, and `ruleguard` evaluates all 4 dynamic rule packs (style, hexagonal/3-layer architecture, resilience, concurrency) without recompiling.

---

### Act 3: "The harness in action with `gojig`"
Because `gojig` runs both `golangci-lint` and `ruleguard` inside its Phase 3 verification loop, any LLM-generated code violating these walls is automatically rejected and sent back with prescriptive repair guidance before the task can succeed.
