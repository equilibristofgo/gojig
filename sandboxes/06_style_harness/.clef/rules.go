//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// noDirectTimeNow prohíbe llamar a time.Now() directamente en servicios.
// En su lugar, inyecta una interfaz Clock para mantener el código determinista y testeable.
func noDirectTimeNow(m dsl.Matcher) {
	m.Match(`time.Now()`).
		Report(`no uses time.Now() directo; inyecta un Clock para mantener el código testeable`)
}

