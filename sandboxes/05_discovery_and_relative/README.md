# Sandbox 05: Library Discovery & Relative Workspace Search

This sandbox demonstrates how `gojig`'s 3 code discovery mechanisms work together:

1. **Workspace Relative Code Search** (semantic & type proximity).
2. **Multi-Source Open-Source Package Discovery** (Level 1).
3. **Surgical External Package AST Inspection** (Level 2).

---

## 🧭 1. Workspace Relative Code Search

Locate functions, interfaces, and structs in your workspace by intent or type proximity:

```bash
./bin/gojig -workspace ./sandboxes/05_discovery_and_relative -relative "handle request rate limit" -target-type "APIGateway"
```

**Result:**
* Locates `(*APIGateway).HandleRequest` at `gateway.go:27`.
* Surfaces the `TokenBucketLimiter` interface and `NewAPIGateway` constructor.

---

## 🔍 2. Open-Source Library Discovery (Level 1)

Searches the Go standard library, curated Awesome-Go catalog, GitHub, and GitLab while filtering for permissive licenses (MIT, Apache-2.0, BSD):

```bash
./bin/gojig -workspace ./sandboxes/05_discovery_and_relative -discover "rate limiter"
```

**Result:**
1. `golang.org/x/time/rate` (official Go supplementary library)
2. `go.uber.org/ratelimit` (Uber's leaky-bucket rate limiter)

---

## 🔬 3. Surgical External Package Inspection (Level 2 AST)

Ephemerally downloads the candidate package into the Go module cache, parses its exported declarations, and extracts the **exact canonical contract**:

```bash
./bin/gojig -inspect-pkg "go.uber.org/ratelimit" -goal "take token rate limit"
```

**Extracted contract:**
```go
// === Exported contracts from go.uber.org/ratelimit (v0.3.1) ===
// Match: New (Similarity: 3.381)
// New returns a Limiter that will limit to the given RPS.
func New(rate int, opts ...Option) Limiter

// Match: (unlimited).Take (Similarity: 1.553)
func (unlimited) Take() time.Time
```

Notice how `TokenBucketLimiter` in `gateway.go` (`Take() time.Time`) matches `go.uber.org/ratelimit`'s exported `Take() time.Time` method identically.
