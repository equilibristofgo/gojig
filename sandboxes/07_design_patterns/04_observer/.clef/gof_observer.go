//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noDirectDisplayCoupling(m dsl.Matcher) {
	m.Match("$w.MaxTemp = $_").
		Where(!m.File().Name.Matches("_test.go$")).
		Report("GoF Observer: WeatherStation must not track display state directly; define an Observer interface (Update(temp, humidity float64)), Register/Remove methods on WeatherStation, and decoupled CurrentDisplay and MaxTempDisplay observers")
}
