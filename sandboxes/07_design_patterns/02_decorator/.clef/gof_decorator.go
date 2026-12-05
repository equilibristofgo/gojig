//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noStringlyTypedCondiments(m dsl.Matcher) {
	m.Match("for _, $c := range $o.Condiments { $*_ }").
		Where(!m.File().Name.Matches("_test.go$")).
		Report("GoF Decorator: avoid stringly-typed Condiments slice; define a Beverage interface (Description() string, Cost() int), concrete bases Espresso (199) and HouseBlend (89), and composable decorator wrappers Milk (+20), Mocha (+30), Whip (+15) wrapping a Beverage")
}
