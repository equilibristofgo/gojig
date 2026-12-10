package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildRulePromptContext_AllModes(t *testing.T) {
	tmpDir := t.TempDir()
	_, err := AddStyleRule(tmpDir, StyleRuleRequest{
		RuleguardName:    "noDirectTimeNow",
		RuleguardPattern: "time.Now()",
		RuleguardMessage: "inject Clock interface instead of calling time.Now()",
		CanonicalExample: "internal/clock/clock.go",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Mode A: zero-token -> 0 bytes
	if got := BuildRulePromptContext(tmpDir, RuleModeZeroToken); got != "" {
		t.Fatalf("expected empty prompt context for zero-token, got %q", got)
	}

	// Mode B: full-dsl -> contains DSL syntax
	fullDSL := BuildRulePromptContext(tmpDir, RuleModeFullDSL)
	if !strings.Contains(fullDSL, "dsl.Matcher") || !strings.Contains(fullDSL, `m.Match("time.Now()")`) {
		t.Fatalf("expected full DSL in full-dsl mode, got:\n%s", fullDSL)
	}

	// Mode C: one-liner -> compact natural language, NO DSL syntax, NO Canonical example suffix
	oneLiner := BuildRulePromptContext(tmpDir, RuleModeOneLiner)
	if !strings.Contains(oneLiner, "noDirectTimeNow: inject Clock interface") {
		t.Fatalf("expected one-liner rule summary, got:\n%s", oneLiner)
	}
	if strings.Contains(oneLiner, "dsl.Matcher") || strings.Contains(oneLiner, "Canonical example:") {
		t.Fatalf("one-liner should exclude DSL and canonical example suffix, got:\n%s", oneLiner)
	}
	if len(oneLiner) >= len(fullDSL) {
		t.Fatalf("expected one-liner (%d bytes) to be shorter than full-dsl (%d bytes)", len(oneLiner), len(fullDSL))
	}
}

func TestSummarizeTracesJSONL(t *testing.T) {
	tmpDir := t.TempDir()
	tracePath := filepath.Join(tmpDir, "ab_traces.jsonl")

	tr1 := InitTrace("neuro-symbolic", "goal 1", tmpDir, tracePath)
	tr1.RuleInjectionMode = string(RuleModeZeroToken)
	tr1.TotalPromptTokens = 800
	tr1.TotalOutputTokens = 150
	tr1.VerificationRounds = 1
	tr1.FirstPassSuccess = true
	tr1.Timestamp = time.Now().Add(-2 * time.Second)
	if err := tr1.Finish(true, ""); err != nil {
		t.Fatal(err)
	}

	tr2 := InitTrace("neuro-symbolic", "goal 1", tmpDir, tracePath)
	tr2.RuleInjectionMode = string(RuleModeFullDSL)
	tr2.TotalPromptTokens = 1600
	tr2.TotalOutputTokens = 200
	tr2.VerificationRounds = 2
	tr2.FirstPassSuccess = false
	tr2.Timestamp = time.Now().Add(-4 * time.Second)
	if err := tr2.Finish(true, ""); err != nil {
		t.Fatal(err)
	}

	tr3 := InitTrace("neuro-symbolic", "goal 1", tmpDir, tracePath)
	tr3.RuleInjectionMode = string(RuleModeOneLiner)
	tr3.TotalPromptTokens = 860
	tr3.TotalOutputTokens = 140
	tr3.VerificationRounds = 1
	tr3.FirstPassSuccess = true
	tr3.Timestamp = time.Now().Add(-1500 * time.Millisecond)
	if err := tr3.Finish(true, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(tracePath); err != nil {
		t.Fatal(err)
	}
	summaries, err := SummarizeTracesJSONL(tracePath)
	if err != nil {
		t.Fatalf("SummarizeTracesJSONL failed: %v", err)
	}
	if len(summaries) != 3 {
		t.Fatalf("expected 3 modes summarized, got %d", len(summaries))
	}
	md := FormatABSummaryMarkdown(summaries)
	for _, mode := range []string{"zero-token", "full-dsl", "one-liner"} {
		if !strings.Contains(md, mode) {
			t.Fatalf("expected %q in markdown table:\n%s", mode, md)
		}
	}
}
