//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noSwitchOnMachineState(m dsl.Matcher) {
	m.Match("switch $m.StateName { $*_ }").
		Where(!m.File().Name.Matches("_test.go$")).
		Report("GoF State: avoid switch on $m.StateName; define a State interface (InsertQuarter() string, EjectQuarter() string, TurnCrank() string, Name() string) with concrete NoQuarterState, HasQuarterState, and SoldOutState structs, and delegate GumballMachine methods to m.state")
}
