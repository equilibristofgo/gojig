package reportproxy

import "testing"

func TestAuthCachingReportProxy(t *testing.T) {
	var _ ReportFetcher = (*RealReportService)(nil)
	var _ ReportFetcher = (*AuthReportProxy)(nil)

	realSvc := &RealReportService{}
	guestProxy := NewAuthReportProxy(realSvc, "guest")
	if _, err := guestProxy.Fetch("Q4"); err == nil {
		t.Fatalf("expected guest to be denied")
	}
	if realSvc.LoadCalls != 0 {
		t.Fatalf("real service must not be called for denied guest: LoadCalls=%d", realSvc.LoadCalls)
	}

	adminProxy := NewAuthReportProxy(realSvc, "admin")
	first, err := adminProxy.Fetch("Q4")
	if err != nil || first != "report:Q4" {
		t.Fatalf("first Fetch = %q err=%v", first, err)
	}
	// Second call for same ID must hit cache (LoadCalls stays 1!)
	second, err := adminProxy.Fetch("Q4")
	if err != nil || second != "report:Q4" || realSvc.LoadCalls != 1 {
		t.Fatalf("expected cached Fetch: got %q err=%v LoadCalls=%d", second, err, realSvc.LoadCalls)
	}
}

