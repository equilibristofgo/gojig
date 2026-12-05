//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noManualTheaterOrchestration(m dsl.Matcher) {
	m.Match("func StartMovieManually($*_) $_ { $*_ }").
		Where(!m.File().Name.Matches("_test\\.go$")).
		Report("GoF Facade: encapsulate subsystem coordination inside HomeTheaterFacade (NewHomeTheaterFacade, WatchMovie, EndMovie) instead of free-standing StartMovieManually")
}
