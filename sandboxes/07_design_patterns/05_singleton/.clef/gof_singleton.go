//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func preferSyncOnceForSingleton(m dsl.Matcher) {
	m.Match("if $inst == nil { $inst = &$T{$*_} }").
		Where(m["inst"].Text.Matches("(?i)(instance|singleton|global|default)") && !m.File().Name.Matches("_test\\.go$")).
		Report("GoF Singleton: non-thread-safe lazy init on $inst; use sync.Once to initialize the singleton safely")
}
