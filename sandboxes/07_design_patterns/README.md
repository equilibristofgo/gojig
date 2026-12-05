# Sandbox 07: The Funnel & The Walls — All 12 *Head First Design Patterns* via MCP

This sandbox demonstrates how to guide a local SLM (**Qwen 2.5 Coder**) to implement **all 12 classic patterns from *Head First Design Patterns*** **without inflating the system prompt**:

1. **Pure business requirement** (via MCP `implement_go_feature`): ask for the behavior without naming the GoF pattern.
2. **`-human` review → Deterministic wall** (via MCP `go_add_style_rule`): when the model produces a coupled or monolithic implementation, add a prescriptive `ruleguard` rule under `.clef/*.go` (**0 tokens** while obeyed).
3. **The Funnel in action**: `ruleguard`, `golangci-lint`, `gopls`, `go vet`, `go test -race`, and **`gremlins`** (mutation testing) guide the model to refactor into the clean pattern and harden its tests.

## Validated Pattern Catalog (12/12 *Head First* + Generic Pack)

| # | Pattern (*Head First*) | Scenario | Main Funnel Wall | `gremlins` | Evidence |
|---|---|---|---|---|---|
| 01 | **Strategy** | *SimUDuck* | Forbid `switch d.Kind` → `FlyBehavior` / `QuackBehavior` | **100% (4/4)** | [01_strategy/EVIDENCE.md](./01_strategy/EVIDENCE.md) |
| 02 | **Decorator** | *Starbuzz Coffee* | Forbid `Condiments []string` + `switch` → `Beverage` interface | **100% (6/6)** | [02_decorator/EVIDENCE.md](./02_decorator/EVIDENCE.md) |
| 03 | **State** | *Gumball Machine* | Forbid `switch m.StateName` → `State` interface + `gremlins` | **100% (6/6)** | [03_state/EVIDENCE.md](./03_state/EVIDENCE.md) |
| 04 | **Observer** | *Weather Station* | Forbid direct display coupling → `Observer` interface (`Register`/`Remove`) | **100% (5/5)** | [04_observer/EVIDENCE.md](./04_observer/EVIDENCE.md) |
| 05 | **Singleton** | *Chocolate Boiler* | Forbid `if instance == nil` without `sync.Once` + `go test -race` (32 goroutines) | **0 Lived / 0 races** | [05_singleton/EVIDENCE.md](./05_singleton/EVIDENCE.md) |
| 06 | **Command** | *Home Automation Remote* | Forbid `switch action` in `RemoteControl` → `Command` interface (`Execute`/`Undo`) | **100% (10/10)** | [06_command/EVIDENCE.md](./06_command/EVIDENCE.md) |
| 07 | **Factory Method** | *Pizza Store* | Forbid `switch style+":"+kind` → `PizzaFactory` (`NYPizzaFactory`, `ChicagoPizzaFactory`) | **0 Lived** | [07_factory/EVIDENCE.md](./07_factory/EVIDENCE.md) |
| 08 | **Adapter** | *Turkey-to-Duck* | Forbid `switch b.(type)` on `any` → `TurkeyAdapter` + `var _ Duck = (*TurkeyAdapter)(nil)` | **100% (2/2)** | [08_adapter/EVIDENCE.md](./08_adapter/EVIDENCE.md) |
| 09 | **Template Method** | *Caffeine Beverage* | Forbid duplicated `boil/pour` skeleton → `PrepareRecipe(b BeverageSteps)` with hook | **0 Lived** | [09_template_method/EVIDENCE.md](./09_template_method/EVIDENCE.md) |
| 10 | **Facade** | *Home Theater* | Forbid manual orchestration → `HomeTheaterFacade` (`WatchMovie`/`EndMovie`) | **100% (1/1)** | [10_facade/EVIDENCE.md](./10_facade/EVIDENCE.md) |
| 11 | **Proxy** | *Protection & Caching* | Forbid auth mixed into real service → `AuthReportProxy` (`ReportFetcher`) | **100% (4/4)** | [11_proxy/EVIDENCE.md](./11_proxy/EVIDENCE.md) |
| 12 | **Composite** | *Menu Tree* | Forbid `switch n.(type)` on `[]any` → recursive `MenuComponent` tree | **100% / 0 Lived** | [12_composite/EVIDENCE.md](./12_composite/EVIDENCE.md) |
| ∞ | **Generic Pack** | *Precision vs. Recall* | Domain-agnostic `.clef/gof_generic.go` rules + `parser`/`factory`/`cli` exclusions | **6/6 Recall · 0 FP** | [generic_rules/](./generic_rules/) |

Each subdirectory keeps `mcp_calls.jsonl` (full JSON-RPC audit log) and `agent_trace.jsonl` when run locally.
