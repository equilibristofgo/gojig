package metrics

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTrackerRecordSummaryAndReset(t *testing.T) {
	tr := NewTracker()
	tr.Record("clef", "plan", 120, 30, 50*time.Millisecond)
	tr.Record("qwen", "code_gen", 1000, 400, 500*time.Millisecond)
	tr.Record("qwen", "autofix", 500, 100, 200*time.Millisecond)

	s := tr.GetSummary()
	if s.TotalCalls != 3 {
		t.Fatalf("expected 3 calls, got %d", s.TotalCalls)
	}
	if s.ClefTokens != 150 {
		t.Fatalf("expected 150 clef tokens, got %d", s.ClefTokens)
	}
	if s.QwenPromptToks != 1500 || s.QwenOutputToks != 500 || s.QwenTotalToks != 2000 {
		t.Fatalf("unexpected qwen tokens: %+v", s)
	}
	if s.TotalTokens != 2150 {
		t.Fatalf("expected 2150 total tokens, got %d", s.TotalTokens)
	}

	report := tr.FormatSummary()
	if !strings.Contains(report, "2150 TOKENS") || !strings.Contains(report, "3 calls") {
		t.Fatalf("unexpected FormatSummary output:\n%s", report)
	}

	tr.Reset()
	if got := tr.GetSummary().TotalCalls; got != 0 {
		t.Fatalf("expected 0 calls after Reset, got %d", got)
	}
}

func TestTrackerConcurrentAccess(t *testing.T) {
	tr := NewTracker()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if id%2 == 0 {
				tr.Record("qwen", "gen", 100, 50, 10*time.Millisecond)
			} else {
				tr.Record("clef", "route", 20, 5, 2*time.Millisecond)
			}
			_ = tr.GetSummary()
		}(i)
	}
	wg.Wait()
	if got := tr.GetSummary().TotalCalls; got != 8 {
		t.Fatalf("expected 8 concurrent calls, got %d", got)
	}
}
