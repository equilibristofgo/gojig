//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// domainNoInfra mantiene la capa de dominio pura, sin dependencias de infraestructura.
func domainNoInfra(m dsl.Matcher) {
	m.Match(`import $pkg`).
		Where(m.File().PkgPath.Matches(`/domain$`) && m["pkg"].Text.Matches(`"(net/http|database/sql|os/exec)"`)).
		Report(`arquitectura hexagonal: domain/ no debe importar infraestructura ($pkg)`)
}

// serviceNoHTTP evita que la capa de aplicación/casos de uso dependa de tipos HTTP.
func serviceNoHTTP(m dsl.Matcher) {
	m.Match(`*http.Request`, `http.ResponseWriter`).
		Where(m.File().PkgPath.Matches(`/service$`)).
		Report(`arquitectura hexagonal: service/ no debe acoplarse a tipos HTTP; usa DTOs`)
}

// handlerNoDirectSQL evita que los adaptadores HTTP accedan directamente a SQL saltándose service/.
func handlerNoDirectSQL(m dsl.Matcher) {
	m.Match(`*sql.DB`, `*sql.Tx`).
		Where(m.File().PkgPath.Matches(`/handler$`)).
		Report(`arquitectura 3 capas: handler/ no debe usar SQL directamente; delega en service/`)
}

// serviceNoGlobalLog prohíbe logging global en service/ para favorecer un logger inyectado.
func serviceNoGlobalLog(m dsl.Matcher) {
	m.Match(`fmt.Println($*_)`, `fmt.Printf($*_)`, `log.Println($*_)`, `log.Printf($*_)`).
		Where(m.File().PkgPath.Matches(`/service$`)).
		Report(`arquitectura hexagonal: evita logging global en service/; inyecta un logger estructurado`)
}

// repoNoRawSQLErr recuerda traducir sql.ErrNoRows a un error de dominio en repo/.
func repoNoRawSQLErr(m dsl.Matcher) {
	m.Match(`return $x, sql.ErrNoRows`, `return sql.ErrNoRows`).
		Where(m.File().PkgPath.Matches(`/repo$`)).
		Report(`arquitectura hexagonal: traduce sql.ErrNoRows a un error de dominio en repo/`)
}
