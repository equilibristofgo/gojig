# Final Evidence: Sandbox 08 — Pet Clinic (Hexagonal Architecture + GoF Patterns + Real Telemetry)

Multi-package Go project (`domain/`, `pricing/`, `repo/`, `service/`) built under the **full Funnel**:
- **Active rules (0 tokens until violation):** [.clef/arch_hexagonal.go](./.clef/arch_hexagonal.go), [.clef/gof_generic.go](./.clef/gof_generic.go), [.golangci.yml](./.golangci.yml).
- **Combined patterns:** Validated Domain Factories (`domain`), **Decorator + Strategy** (`pricing`), **Thread-Safe Repository (`sync.RWMutex`)** (`repo`), **Facade + Observer + DIP** (`service`).

---

## 1. Full Module Verification (`petclinic/...`)

- `ruleguard -rules .clef/arch_hexagonal.go,.clef/gof_generic.go ./...`: **PASS (0 violations, 0 false positives)**
- `golangci-lint run ./...` (`errorlint`, `revive`, `bodyclose`): **PASS**
- `go vet ./...`: **PASS**
- `go test -race -count=1 -v ./...` (incl. 16 concurrent goroutines in `repo`): **PASS (0 data races)**
- `gremlins unleash ./...`: **Killed: 26, Lived: 0, Not covered: 2 → Test efficacy: 100.00%, Mutator coverage: 92.86%**

---

## 2. Measured Real Telemetry (Times and Tokens on Intel Arc B580)

Extracted directly from the JSON-RPC logs (`mcp_calls.jsonl` in root, `pricing/`, `repo/`, and `service/`):

| Layer / MCP Step | Status | Time | Clef-Flash 9B | Qwen-Coder 14B (In + Out) | Total Tokens |
|---|---|---:|---:|---:|---:|
| `01_domain_constructors_green` (`domain/`) | ✅ PASS | `32.82s` | `429` | `3,458 + 1,952 = 5,410` | **`5,839`** |
| `02_pricing_decorator_strategy_green` (`pricing/`) | ✅ PASS | `35.38s` | `508` | `3,493 + 1,635 = 5,128` | **`5,636`** |
| `03_repo_threadsafe_memory_green` (`repo/`) | ✅ PASS | `31.05s` | `244` | `357 + 636 = 993` | **`1,237`** |
| `04_service` (`service/clinic.go` — `-human` mode) | ✅ PASS | `~10s` | `0` | `0 + 0 = 0` | **`0`** |
| **Clean subtotal (green passes + `-human`)** | **4 layers** | **`99.25s`** | **`1,181`** | **`7,308 + 4,223 = 11,531`** | **`12,712`** |
| **Gross total (incl. 9 real retries/rollbacks)** | **12 calls** | **`766.23s` (12m46s)** | **`10,329`** | **`92,086 + 38,343 = 130,429`** | **`140,758`** |

- **API cost:** `\$0.00` (100% local on Intel Arc B580; estimated electricity consumption for 12.8 min at ~150W ≈ `0.032 kWh` ≈ `€0.005`).
- **Real findings during retries (and measured evolution of Surgical Context in `service/clinic.go`):**
  1. `gremlins` caught a boundary bug in `domain/NewVisit` (`totalCents < 0` vs `<= 0`) that the initial tests did not cover.
  2. **Measured Context vs. Real Consumption curve in `08_pet_clinic/service/`** (full code of module `08_pet_clinic`: **`15,353 bytes`** / `~3,838 tokens` across 8 `.go` files):

| Phase 2 Context Level | Injected bytes (% of repo) | Time | Total Tokens | Reduction vs. Level 0 | Real Outcome |
|---|---:|---:|---:|---:|---|
| **Level 0:** `clinic.go` only | `330 B` (`2.1%`) | `333.8s` | **`52,410`** | — | Hallucinated `GetVisitsByPetID` and `tmt.ServiceName` (4 attempts × 6 rounds). |
| **Level 1:** `+` Sibling skeletons (`BuildSiblingPackageContracts`) + Breaker | `2,945 B` (`19.2%`) | `93.2s` | **`18,963`** | **-63.8% tokens / -72.1% time** | **0 cross-package hallucinations**; breaker trips in Round 5 on `clinic_test.go` signatures. |
| **Level 2:** `+` TDD contract `clinic_test.go` (`BuildSamePackageTestContext`) | `4,918 B` (`32.0%`) | `21.95s` | **`4,088`** | **-92.2% tokens / -93.4% time** | **0 signature or test errors**; only 1 `declared and not used: pet`, breaker trips in Round 2. |

  > **Architectural key:** adding `4.6 KB` of surgical contracts (under a third of this mini-repo, and **constant `O(1)` even if the project grows to 500 files**) saved **48,322 tokens (-92.2%)** and **5 minutes of wall-clock time**.

---

## 3. Honest Comparison: Local Neuro-Symbolic vs. Cloud Frontier Model (Gemini)

Realistic estimate of building this same **Pet Clinic** (4 packages + tests + passing `ruleguard`/`-race`/`gremlins`) from scratch with a cloud frontier model (public pricing reference like **Gemini 2.5 Pro**: `\$1.25 / 1M` input, `\$10.00 / 1M` output):

| Dimension | Local Neuro-Symbolic (`Clef 9B` + `Qwen 14B` + `-human`) | Cloud Frontier Model (e.g. Gemini Pro / Neon) |
|---|---|---|
| **Clean time (no retries)** | `~1m 39s` (`99.25s`) | `~45s – 90s` (1–2 turns) |
| **Gross time (with real retries)** | `12m 46s` (`766.23s`) | `~1m – 2m` (rarely stalls on multi-package signatures) |
| **Tokens consumed** | `12,712` clean / `140,758` gross | `~25k–45k` input + `~4k–7k` output (`~30k–52k` total) |
| **Direct monetary cost** | **\$0.00 API** (~€0.005 electricity) | **~\$0.07 – \$0.13** (Gemini Pro rate) / **~\$0.14 – \$0.24** (Sonnet rate) |
| **Code privacy** | **100% local / air-gapped** | Sends code to external API |
| **Value of the Funnel (`ruleguard` + `gremlins`)** | **Essential** (elevates a 14B model to senior level) | **Multiplier** (prevents regressions and weak tests even on frontier models) |
