//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noSwitchOnDuckKind(m dsl.Matcher) {
	m.Match("switch $d.Kind { $*_ }").
		Where(!m.File().Name.Matches("_test.go$")).
		Report("GoF Strategy: avoid switch on $d.Kind; inject FlyBehavior and QuackBehavior interfaces into Duck (delegating Fly() and Quack() to them, plus NewMallardDuck/NewRubberDuck/NewDecoyDuck constructors and SetFlyBehavior)")
}
