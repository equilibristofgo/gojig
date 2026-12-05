//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noTypeSwitchAdapterHack(m dsl.Matcher) {
	m.Match("switch $v := $b.(type) { $*_ }").
		Where(!m.File().Name.Matches("_test\\.go$")).
		Report("GoF Adapter: avoid type-switching on any to support incompatible types; define TurkeyAdapter wrapping Turkey and implementing Duck (with var _ Duck = (*TurkeyAdapter)(nil)) so DescribeDuck accepts only Duck")
}
