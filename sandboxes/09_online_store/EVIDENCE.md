# Evidence: Sandbox 09 — Online Store (6 Packages · Level 2 Surgical Context Scaling Test)

Hexagonal online store across **6 packages** (`20,088 bytes` of Go code) combining **7 GoF patterns** + real concurrency under `-race`:
- `domain/` — Validated Domain Factories (`NewProduct`, `NewOrder`, sentinel errors).
- `discount/` — **Decorator** (`CouponDiscount`, `GiftWrap`) + **Strategy** (`StandardShipping`, `ExpressShipping`).
- `payment/` — **Strategy** (`StripeGateway`) + **Adapter** (`LegacyBankAdapter` over `LegacyBankClient`).
- `inventory/` — **Thread-safe Repository (`sync.Mutex`)** validated with **20 concurrent buyers** under `go test -race` (0 overselling).
- `notify/` — **Observer** (`Dispatcher`, `EmailNotifier`, `AuditLogNotifier`).
- `checkout/` — **Transactional Facade over 5 sibling packages** (`PlaceOrder` with stock rollback on payment failure).

---

## 1. Full Verification (`onlinestore/...`)

- `ruleguard -rules .clef/arch_hexagonal.go,.clef/gof_generic.go ./...` (7 GoF + hexagonal rules): **PASS (0 violations, 0 false positives)**
- `golangci-lint run ./...` + `go vet ./...`: **PASS**
- `go test -race -count=1 -v ./...` (all 6 packages, incl. 20 goroutines in `inventory`): **PASS (0 data races)**
- `gremlins unleash ./...`: **Killed: 34, Lived: 5, Not covered: 0 → Mutator coverage: 100.00%, Test efficacy: 87.18%**

---

## 2. Measured Real Telemetry (Intel Arc B580)

| Package | Actor | Time | Clef 9B | Qwen 14B (In + Out) | Total Tokens |
|---|---|---:|---:|---:|---:|
| `domain/` (`01_store_domain`) | `Qwen-Coder 14B` (1st pass) | `13.22s` | `185` | `1,028 + 494` | **`1,707`** |
| `payment/` (`03_store_payment_v2`) | `Qwen-Coder 14B` (1st pass after fix) | `23.25s` | `195` | `2,073 + 942` | **`3,210`** |
| `inventory/` (`04_store_inventory`) | `Qwen-Coder 14B` (1st pass, `-race`) | `38.06s` | `239` | `2,357 + 809` | **`3,405`** |
| `notify/` (`05_store_notify`) | `Qwen-Coder 14B` (1st pass) | `29.76s` | `472` | `2,913 + 1,700` | **`5,085`** |
| `discount/` + `checkout/` | `-human` (after 0 hallucinations across 5 packages) | `~20s` | `0` | `0 + 0` | **`0`** |
| **Clean subtotal (4 Qwen packages)** | **4 green on first pass** | **`104.29s`** | **`1,091`** | **`8,371 + 3,945`** | **`13,407`** |
| **Gross total (13 MCP calls)** | **incl. retries/breaker** | **`565.23s` (9m25s)** | **`7,673`** | **`68,457 + 26,478`** | **`102,608`** |

---

## 3. Real Scaling: Pet Clinic (4 packages, before) vs. Online Store (6 packages, with Level 2 + Breaker)

| Dimension | **08 · Pet Clinic** *(without Level 2 or Breaker)* | **09 · Online Store** *(with Level 2 + Breaker)* | Delta |
|---|---:|---:|---:|
| **Project size** | 4 packages (`15,353 B`) | **6 packages (`20,088 B`)** | **+50% packages / +31% code** |
| **Packages solved 100% by Qwen** | 3 (`domain`, `pricing`, `repo`) | **4** (`domain`, `payment`, `inventory`, `notify`) | **+33% Qwen packages** |
| **Clean tokens** | `12,712` (`99.25s`) | **`13,407` (`104.29s`)** | **+5.5%** (nearly flat scaling) |
| **Gross total tokens** | `140,758` (`12m 46s`) | **`102,608` (`9m 25s`)** | **-27.1% fewer tokens / -26.2% less time** |
| **API cost** | **\$0.00** | **\$0.00** | **100% local** |
| **Cloud frontier model estimate (Gemini Pro)** | ~\$0.07–\$0.13 (`~1 min`) | ~**\$0.10–\$0.18** (`~1–2 min`, ~40k–65k tokens) | — |
