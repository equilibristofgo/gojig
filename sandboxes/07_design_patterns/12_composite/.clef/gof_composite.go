//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noTypeSwitchTreeTraversal(m dsl.Matcher) {
	m.Match("switch $v := $n.(type) { $*_ }").
		Where(!m.File().Name.Matches("_test\\.go$")).
		Report("GoF Composite: avoid type-switching on []any to traverse trees; define MenuComponent (Name() string, TotalPrice() int, ListNames() []string) implemented uniformly by leaf MenuItem and composite Menu")
}
