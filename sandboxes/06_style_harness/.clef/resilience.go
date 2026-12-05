//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// noDefaultHTTPClient prohíbe http.Get/http.Post directos sin Timeout explícito.
func noDefaultHTTPClient(m dsl.Matcher) {
	m.Match(`http.Get($*_)`, `http.Post($*_)`, `http.Head($*_)`).
		Report(`resiliencia: no uses http.DefaultClient; crea un *http.Client con Timeout explícito`)
}

// noPanicInBusinessLogic prohíbe panic() fuera de main.go o tests.
func noPanicInBusinessLogic(m dsl.Matcher) {
	m.Match(`panic($*_)`).
		Where(!m.File().Name.Matches(`(_test\.go|main\.go)$`)).
		Report(`resiliencia: evita panic() en lógica de negocio; devuelve un error explícito`)
}

