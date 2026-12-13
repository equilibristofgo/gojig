//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// openapiFirstRoutes forces HTTP endpoints to be declared in openapi.yaml and generated via oapi-codegen/ogen.
func openapiFirstRoutes(m dsl.Matcher) {
	m.Match(`$mux.HandleFunc($pattern, $handler)`).
		Where(!m.File().Name.Matches(`_gen\.go$|_test\.go$`)).
		Report(`contract-first API: declare route $pattern in openapi.yaml and run go_generate_contracts instead of wiring HandleFunc manually`)
}

// sqlcFirstQueries forces SQL queries to be defined in queries.sql and generated via sqlc.
func sqlcFirstQueries(m dsl.Matcher) {
	m.Match(`$db.Query($*_)`, `$db.QueryContext($*_)`, `$db.Exec($*_)`, `$db.ExecContext($*_)`).
		Where(!m.File().Name.Matches(`\.sql\.go$|_test\.go$`)).
		Report(`contract-first SQL: add a named query in queries.sql and run sqlc generate (go_generate_contracts) instead of raw database/sql calls`)
}
