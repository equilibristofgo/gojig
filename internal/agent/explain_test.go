package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExplainHarnessLiveProbeAndFormats(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a minimal Go module with a Fuzz target, Benchmark, .clef rule, and baseline
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(tmpDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("go.mod", "module example.com/demo\n\ngo 1.24\n")
	write("calc.go", "package demo\n\nfunc Add(a, b int) int { return a + b }\n")
	write("calc_test.go", `package demo

import "testing"

func FuzzAdd(f *testing.F) {
	f.Add(1, 2)
	f.Fuzz(func(t *testing.T, a, b int) {
		if Add(a, b) != a+b {
			t.Fatalf("mismatch")
		}
	})
}

func BenchmarkAdd(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = Add(1, 2)
	}
}
`)
	write(".clef/rules.go", `package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noFmtPrintln(m dsl.Matcher) {
	m.Match("fmt.Println($*_)").Report("use structured logging instead of fmt.Println. Canonical example: calc.go")
}
`)
	write(".clef/baseline.json", `{"version":1,"entries":[{"file":"calc.go","linter":"revive","fingerprint":"abc123"}]}`)

	receipt := &VerificationReceipt{
		Goal:      "Add Add()",
		Rounds:    2,
		Succeeded: true,
		Timestamp: time.Now(),
	}
	receipt.Record("gopls", "gopls", ReceiptHealed, "repaired compile errors")
	receipt.Record("gopls", "gopls", ReceiptPassed, "") // must preserve ReceiptHealed
	receipt.Record("go_vet", "go vet", ReceiptPassed, "")
	receipt.Record("gremlins", "gremlins", ReceiptSkipped, "not in PATH")

	ctx := context.Background()
	opts := ExplainOptions{
		Scope:       "all",
		Format:      "markdown",
		RuleMode:    RuleModeZeroToken,
		LastReceipt: receipt,
	}

	// 1. Markdown output
	md, err := ExplainHarness(ctx, tmpDir, opts)
	if err != nil {
		t.Fatalf("ExplainHarness markdown failed: %v", err)
	}
	for _, want := range []string{
		"Live Harness & Guardrails Report",
		"noFmtPrintln",
		".clef/baseline.json",
		"1 frozen legacy violation(s)",
		"1 `Fuzz*` · 1 `Benchmark*`",
		"go_explain_harness",
		"Ideal MCP Tool Workflows",
		"Step 3.6 — Short Fuzz Testing",
		"Step 3.7 — Escape Analysis & Quick Benchmarks",
		"healed",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown output missing %q", want)
		}
	}

	// 2. JSON output
	opts.Format = "json"
	rawJSON, err := ExplainHarness(ctx, tmpDir, opts)
	if err != nil {
		t.Fatalf("ExplainHarness json failed: %v", err)
	}
	var report HarnessReport
	if err := json.Unmarshal([]byte(rawJSON), &report); err != nil {
		t.Fatalf("invalid json report: %v", err)
	}
	if report.Environment.FuzzTargetCount != 1 {
		t.Errorf("expected FuzzTargetCount=1, got %d", report.Environment.FuzzTargetCount)
	}
	if report.Environment.BenchmarkCount != 1 {
		t.Errorf("expected BenchmarkCount=1, got %d", report.Environment.BenchmarkCount)
	}
	if !report.Environment.BaselinePresent || report.Environment.BaselineCount != 1 {
		t.Errorf("expected baseline present with 1 entry, got present=%v count=%d", report.Environment.BaselinePresent, report.Environment.BaselineCount)
	}
	if len(report.Guardrails) < 15 {
		t.Errorf("expected at least 15 guardrails, got %d", len(report.Guardrails))
	}
	if len(report.Workflows) < 6 {
		t.Errorf("expected at least 6 workflow playbooks, got %d", len(report.Workflows))
	}

	// 3. Compact output
	opts.Format = "compact"
	compact, err := ExplainHarness(ctx, tmpDir, opts)
	if err != nil {
		t.Fatalf("ExplainHarness compact failed: %v", err)
	}
	if !strings.Contains(compact, "Guardrail Receipt (2 round(s))") {
		t.Errorf("compact output missing receipt summary: %s", compact)
	}
	if !strings.Contains(compact, "gopls ✓(healed)") {
		t.Errorf("expected healed status preserved for gopls: %s", compact)
	}

	// 4. Invalid scope/format validation
	if _, err := ExplainHarness(ctx, tmpDir, ExplainOptions{Scope: "bogus"}); err == nil {
		t.Errorf("expected error for invalid scope")
	}
	if _, err := ExplainHarness(ctx, tmpDir, ExplainOptions{Format: "xml"}); err == nil {
		t.Errorf("expected error for invalid format")
	}
}

func TestFuzzAndOptimizerDiscoveryAndFormatting(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/fuzzopt\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "math.go"), []byte("package fuzzopt\n\nfunc Double(x int) int { return x * 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "math_test.go"), []byte(`package fuzzopt

import "testing"

func FuzzDouble(f *testing.F) {
	f.Add(5)
	f.Fuzz(func(t *testing.T, x int) {
		if Double(x) != x*2 {
			t.Fatalf("bad double")
		}
	})
}

func BenchmarkDouble(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = Double(i)
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	fuzzTargets, err := DiscoverFuzzTargets(tmpDir)
	if err != nil || len(fuzzTargets) != 1 || fuzzTargets[0] != "FuzzDouble" {
		t.Fatalf("unexpected fuzz targets: %v (err=%v)", fuzzTargets, err)
	}

	benches, err := DiscoverBenchmarks(tmpDir)
	if err != nil || len(benches) != 1 || benches[0] != "BenchmarkDouble" {
		t.Fatalf("unexpected benchmarks: %v (err=%v)", benches, err)
	}

	ran, failed, summary := RunPackageShortFuzz(context.Background(), tmpDir, 500*time.Millisecond)
	if ran != 1 || len(failed) != 0 || !strings.Contains(summary, "1 target(s) fuzzed cleanly") {
		t.Fatalf("unexpected fuzz run result: ran=%d failed=%d summary=%q", ran, len(failed), summary)
	}

	escSummary := FormatEscapeSummary([]EscapeAnalysisItem{
		{File: "math.go", Line: 3, Reason: "x escapes to heap"},
		{File: "other.go", Line: 10, Reason: "y escapes to heap"},
	}, []string{filepath.Join(tmpDir, "math.go")})
	if escSummary != "1 heap escape (math.go:3)" {
		t.Errorf("unexpected escape summary: %q", escSummary)
	}

	benchSummary := FormatBenchmarkSummary([]BenchmarkResult{
		{Name: "BenchmarkDouble-8", NsPerOp: 1.5, BytesPerOp: 0, AllocsPerOp: 0},
	})
	if !strings.Contains(benchSummary, "BenchmarkDouble-8") {
		t.Errorf("unexpected benchmark summary: %q", benchSummary)
	}
}

func TestExplainHarnessVisualFormatsAndCustomRegistration(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/vis\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Register a future Part 3 guardrail between Order 40 and 50 in PhaseVerify, then clean up
	RegisterGuardrail(GuardrailSpec{
		ID:             "test_future_govulncheck",
		Phase:          PhaseVerify,
		Order:          45,
		Category:       "security",
		Name:           "Step 1.7 — Reachability Vulnerability Check (govulncheck)",
		FlowLabel:      "1.7 govulncheck",
		WhatItProtects: "Alerts only on reachable vulnerable symbols in the call graph.",
		Explanation:    "Runs Go's official call-graph reachability scanner so transitive CVEs that are never called do not create noise.",
		ZeroToken:      true,
		Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
			return GuardrailActive, "custom test probe ok"
		},
	})
	defer func() {
		customGuardrailsMu.Lock()
		customGuardrails = nil
		customGuardrailsMu.Unlock()
	}()

	ctx := context.Background()

	// 1. Mermaid format
	mmd, err := ExplainHarness(ctx, tmpDir, ExplainOptions{Scope: "all", Format: "mermaid"})
	if err != nil {
		t.Fatalf("ExplainHarness mermaid failed: %v", err)
	}
	for _, want := range []string{
		"flowchart TD",
		"G_test_future_govulncheck[\"1.7 govulncheck\"]:::active",
		"G_ssa_nilness_alignment --> G_test_future_govulncheck",
		"G_test_future_govulncheck --> G_tdd_coverage",
	} {
		if !strings.Contains(mmd, want) {
			t.Errorf("mermaid output missing %q\nGot:\n%s", want, mmd)
		}
	}

	// 2. HTML format (self-contained)
	htmlOut, err := ExplainHarness(ctx, tmpDir, ExplainOptions{Scope: "all", Format: "html"})
	if err != nil {
		t.Fatalf("ExplainHarness html failed: %v", err)
	}
	for _, want := range []string{
		"<!DOCTYPE html>",
		"gojig — Visual Harness &amp; Guardrails Guide",
		"Step 1.7 — Reachability Vulnerability Check (govulncheck)",
		"call-graph reachability scanner",
		"filterCards('security', this)",
		"G_test_future_govulncheck",
	} {
		if !strings.Contains(htmlOut, want) {
			t.Errorf("html output missing %q", want)
		}
	}

	// 3. Markdown embeds live Mermaid automatically
	mdOut, err := ExplainHarness(ctx, tmpDir, ExplainOptions{Scope: "pipeline", Format: "markdown"})
	if err != nil {
		t.Fatalf("ExplainHarness markdown failed: %v", err)
	}
	if !strings.Contains(mdOut, "```mermaid\nflowchart TD") {
		t.Errorf("markdown pipeline output should embed live Mermaid diagram")
	}
}

func TestHarnessSelfConsistency(t *testing.T) {
	seenIDs := map[string]bool{}
	for _, g := range DefaultGuardrailRegistry() {
		if g.ID == "" {
			t.Errorf("GuardrailSpec has empty ID: %+v", g)
		}
		if seenIDs[g.ID] {
			t.Errorf("duplicate GuardrailSpec ID: %q", g.ID)
		}
		seenIDs[g.ID] = true
		if g.Phase == "" {
			t.Errorf("GuardrailSpec %q missing Phase", g.ID)
		}
		if g.Category == "" {
			t.Errorf("GuardrailSpec %q missing Category", g.ID)
		}
		if g.FlowLabel == "" {
			t.Errorf("GuardrailSpec %q missing FlowLabel", g.ID)
		}
		if g.WhatItProtects == "" {
			t.Errorf("GuardrailSpec %q missing WhatItProtects", g.ID)
		}
		if g.Explanation == "" {
			t.Errorf("GuardrailSpec %q missing free-text Explanation", g.ID)
		}
		if g.Probe == nil {
			t.Errorf("GuardrailSpec %q missing Probe function", g.ID)
		}
	}

	toolSet := map[string]bool{}
	for _, entry := range DefaultToolCatalog() {
		if entry.Name == "" || entry.Category == "" || entry.Purpose == "" {
			t.Errorf("incomplete ToolCatalogEntry: %+v", entry)
		}
		toolSet[entry.Name] = true
	}

	for _, wf := range DefaultWorkflowPlaybooks() {
		if wf.ID == "" || wf.Scenario == "" || wf.Why == "" || len(wf.ToolChain) == 0 {
			t.Errorf("incomplete WorkflowPlaybook: %+v", wf)
		}
		if wf.CLIExample == "" {
			t.Errorf("WorkflowPlaybook %q missing CLIExample", wf.ID)
		}
		if wf.MCPExample == "" {
			t.Errorf("WorkflowPlaybook %q missing MCPExample", wf.ID)
		}
		for _, step := range wf.ToolChain {
			toolName := strings.Fields(step)[0]
			if !toolSet[toolName] {
				t.Errorf("WorkflowPlaybook %q references unknown MCP tool %q (not in DefaultToolCatalog)", wf.ID, toolName)
			}
		}
	}
}
