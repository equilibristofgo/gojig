package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLintPresetsAndPackagePatterns(t *testing.T) {
	if got := PresetLinters(LintPresetMinimal); len(got) != 3 {
		t.Fatalf("expected 3 minimal linters, got %v", got)
	}
	if got := PresetLinters(LintPresetStandard); len(got) != 8 {
		t.Fatalf("expected 8 standard linters, got %v", got)
	}
	if got := PresetLinters(LintPresetStrict); len(got) <= 8 {
		t.Fatalf("expected >8 strict linters, got %v", got)
	}
	if got := PresetLinters(LintPresetOff); len(got) != 0 {
		t.Fatalf("expected 0 off linters, got %v", got)
	}

	tmpDir := t.TempDir()
	msg, err := SetLintPreset(tmpDir, "minimal", true)
	if err != nil {
		t.Fatalf("SetLintPreset failed: %v", err)
	}
	if !strings.Contains(msg, "minimal") {
		t.Fatalf("unexpected message: %s", msg)
	}
	if got := ResolveLintPreset(tmpDir); got != LintPresetMinimal {
		t.Fatalf("expected resolved preset minimal, got %q", got)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(tmpDir, ".golangci.yml"))
	if err != nil {
		t.Fatalf("expected .golangci.yml written: %v", err)
	}
	if !strings.Contains(string(cfgBytes), `version: "2"`) {
		t.Fatalf("expected v2 config, got:\n%s", string(cfgBytes))
	}

	patterns := PackagePatternsForFiles(tmpDir, []string{
		filepath.Join(tmpDir, "domain", "user.go"),
		filepath.Join(tmpDir, "domain", "user_test.go"),
		filepath.Join(tmpDir, "service", "svc.go"),
		filepath.Join(tmpDir, "main.go"),
	})
	want := []string{".", "./domain", "./service"}
	if strings.Join(patterns, ",") != strings.Join(want, ",") {
		t.Fatalf("PackagePatternsForFiles = %v, want %v", patterns, want)
	}
}

func TestCanonicalExampleExtractionAndContext(t *testing.T) {
	tmpDir := t.TempDir()
	exDir := filepath.Join(tmpDir, "alerting", "provider", "slack")
	if err := os.MkdirAll(exDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exFile := filepath.Join(exDir, "slack.go")
	exCode := "package slack\n\n// AlertProvider is the canonical example.\ntype AlertProvider struct{}\n\nfunc (p *AlertProvider) IsValid() bool { return true }\n"
	if err := os.WriteFile(exFile, []byte(exCode), 0o644); err != nil {
		t.Fatal(err)
	}

	msg, err := AddStyleRule(tmpDir, StyleRuleRequest{
		RuleguardName:    "requireContext",
		RuleguardPattern: "http.NewRequest($m, $u, $b)",
		RuleguardMessage: "use http.NewRequestWithContext instead",
		CanonicalExample: "alerting/provider/slack/slack.go",
	})
	if err != nil {
		t.Fatalf("AddStyleRule failed: %v", err)
	}
	if !strings.Contains(msg, "canonical example") {
		t.Fatalf("expected canonical example in message, got %q", msg)
	}

	rulesBytes, err := os.ReadFile(filepath.Join(tmpDir, ".clef", "rules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rulesBytes), "Canonical example: alerting/provider/slack/slack.go") {
		t.Fatalf("expected Canonical example in rules.go, got:\n%s", string(rulesBytes))
	}

	diag := "alerting/provider/discord/discord.go:42:10: requireContext: use http.NewRequestWithContext instead | Canonical example: alerting/provider/slack/slack.go"
	paths := ExtractCanonicalExamples(diag)
	if len(paths) != 1 || paths[0] != "alerting/provider/slack/slack.go" {
		t.Fatalf("ExtractCanonicalExamples = %v", paths)
	}

	ctxBlock := BuildCanonicalExampleContext(tmpDir, diag, 2000)
	if !strings.Contains(ctxBlock, "Canonical Example (alerting/provider/slack/slack.go)") || !strings.Contains(ctxBlock, "AlertProvider") {
		t.Fatalf("unexpected canonical example context:\n%s", ctxBlock)
	}
}

func TestShrinkingBaseline_FreezeBlockAndShrink(t *testing.T) {
	tmpDir := t.TempDir()
	pkgA := filepath.Join(tmpDir, "pkga")
	pkgB := filepath.Join(tmpDir, "pkgb")
	if err := os.MkdirAll(pkgA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pkgB, 0o755); err != nil {
		t.Fatal(err)
	}

	fileA := filepath.Join(pkgA, "a.go")
	fileB := filepath.Join(pkgB, "b.go")
	_ = os.WriteFile(fileA, []byte("package pkga\n\nfunc LegacyA() {\n\t_ = oldCall()\n}\n"), 0o644)
	_ = os.WriteFile(fileB, []byte("package pkgb\n\nfunc LegacyB() {\n\t_ = oldCall()\n}\n"), 0o644)

	// 1. Seed baseline with 2 legacy violations (one in pkga, one in pkgb)
	initial := parseLintDiagnostics(tmpDir, []string{
		"pkga/a.go:4:6: do not use oldCall (revive)",
		"pkgb/b.go:4:6: do not use oldCall (revive)",
	})
	if len(initial) != 2 {
		t.Fatalf("expected 2 parsed diagnostics, got %d", len(initial))
	}
	entries := make([]BaselineEntry, 0, len(initial))
	for _, d := range initial {
		entries = append(entries, BaselineEntry{
			File:        d.File,
			Rule:        d.Rule,
			Fingerprint: d.Fingerprint,
			Message:     d.Message,
		})
	}
	if err := SaveBaseline(tmpDir, &LintBaseline{Version: 1, Entries: entries}); err != nil {
		t.Fatalf("SaveBaseline failed: %v", err)
	}

	// 2. Shift line numbers in pkga/a.go by inserting comments at top — fingerprint MUST still match!
	_ = os.WriteFile(fileA, []byte("package pkga\n// comment 1\n// comment 2\n\nfunc LegacyA() {\n\t_ = oldCall()\n}\n"), 0o644)
	shifted := parseLintDiagnostics(tmpDir, []string{
		"pkga/a.go:6:6: do not use oldCall (revive)",
	})
	newViols, shrunk, err := FilterAndShrinkBaseline(tmpDir, shifted, []string{"./pkga"})
	if err != nil {
		t.Fatalf("FilterAndShrinkBaseline failed: %v", err)
	}
	if len(newViols) != 0 || shrunk != 0 {
		t.Fatalf("expected 0 new violations and 0 shrunk after line shift, got new=%d shrunk=%d", len(newViols), shrunk)
	}

	// 3. Introduce a NEW violation in pkga -> MUST be blocked, while legacy in pkga is ignored and pkgb is untouched
	withNew := parseLintDiagnostics(tmpDir, []string{
		"pkga/a.go:6:6: do not use oldCall (revive)",
		"pkga/a.go:7:2: non-wrapping format verb (errorlint)",
	})
	newViols, shrunk, err = FilterAndShrinkBaseline(tmpDir, withNew, []string{"./pkga"})
	if err != nil {
		t.Fatalf("FilterAndShrinkBaseline failed: %v", err)
	}
	if len(newViols) != 1 || newViols[0].Rule != "errorlint" {
		t.Fatalf("expected 1 new errorlint violation, got %+v", newViols)
	}

	// 4. Clean pkga completely -> baseline MUST shrink by 1 (pkga removed, pkgb preserved!)
	newViols, shrunk, err = FilterAndShrinkBaseline(tmpDir, nil, []string{"./pkga"})
	if err != nil {
		t.Fatalf("FilterAndShrinkBaseline(clean) failed: %v", err)
	}
	if len(newViols) != 0 || shrunk != 1 {
		t.Fatalf("expected 0 new violations and 1 shrunk, got new=%d shrunk=%d", len(newViols), shrunk)
	}
	b, err := LoadBaseline(tmpDir)
	if err != nil {
		t.Fatalf("LoadBaseline failed: %v", err)
	}
	if len(b.Entries) != 1 || b.Entries[0].File != "pkgb/b.go" {
		t.Fatalf("expected only pkgb/b.go remaining in baseline, got %+v", b.Entries)
	}
}

func TestTranslateV1ConfigToV2_RealGolangciLint(t *testing.T) {
	// Verify v1 translation produces valid YAML accepted by golangci-lint v2
	tmpDir := t.TempDir()
	v1 := `linters:
  disable-all: true
  enable:
    - errorlint
    - revive
linters-settings:
  revive:
    rules:
      - name: indent-error-flow
`
	cfgPath := filepath.Join(tmpDir, ".golangci.yml")
	if err := os.WriteFile(cfgPath, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	v2Path, err := maybeTranslateV1ConfigToTempV2(cfgPath)
	if err != nil {
		t.Fatalf("maybeTranslateV1ConfigToTempV2 failed: %v", err)
	}
	if v2Path == "" {
		t.Fatalf("expected translated temp file path")
	}
	defer os.Remove(v2Path)

	data, err := os.ReadFile(v2Path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, `version: "2"`) || !strings.Contains(s, "default: none") || !strings.Contains(s, "settings:") {
		t.Fatalf("unexpected v2 translated config:\n%s", s)
	}

	// Also test running real RunGolangciLint on a clean Go module with no .golangci.yml (uses embedded preset!)
	modDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(modDir, "go.mod"), []byte("module example.com/clean\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(filepath.Join(modDir, "clean.go"), []byte("package clean\n\n// Add returns a + b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"), 0o644)
	ok, out := RunGolangciLint(context.Background(), modDir)
	if !ok {
		t.Fatalf("expected clean module to pass embedded community preset, got:\n%s", out)
	}
}
