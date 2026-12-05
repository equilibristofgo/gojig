//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// noUntrackedGoroutine avisa cuando se lanza una goroutine anónima sin usar context ni WaitGroup.
func noUntrackedGoroutine(m dsl.Matcher) {
	m.Match(`go func($*args) { $*body }($*callArgs)`).
		Where(!m["body"].Text.Matches(`(ctx|Done|wg|WaitGroup)`)).
		Report(`concurrencia: goroutine sin referencia a context ni WaitGroup; asegúrate de controlar su ciclo de vida`)
}
