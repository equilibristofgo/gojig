//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noStyleSwitchInOrderPizza(m dsl.Matcher) {
	m.Match("switch $a + \":\" + $b { $*_ }").
		Where(!m.File().Name.Matches("_test\\.go$")).
		Report("GoF Factory Method: do not switch on combined style:kind in OrderPizza; define PizzaFactory (CreatePizza(kind string) (Pizza, error)) with NYPizzaFactory and ChicagoPizzaFactory injected into PizzaStore")
}
