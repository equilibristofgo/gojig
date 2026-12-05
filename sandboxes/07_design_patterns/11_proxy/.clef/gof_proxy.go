//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noAuthInsideRealService(m dsl.Matcher) {
	m.Match("func ($s *RealReportService) Fetch($role, $id string) (string, error) { $*_ }").
		Where(!m.File().Name.Matches("_test\\.go$")).
		Report("GoF Proxy: keep RealReportService focused on Fetch(id string) (string, error); move authorization and caching into AuthReportProxy implementing ReportFetcher")
}
