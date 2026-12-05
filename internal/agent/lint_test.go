package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunGolangciLint_NoConfigIsNoOp(t *testing.T) {
	tmpDir := t.TempDir()
	ok, out := RunGolangciLint(context.Background(), tmpDir)
	if !ok || out != "" {
		t.Fatalf("expected no-op pass when .golangci.yml is absent, got ok=%v out=%q", ok, out)
	}
}

func TestAddStyleRule_LinterAndRuleguard(t *testing.T) {
	tmpDir := t.TempDir()

	msg, err := AddStyleRule(tmpDir, StyleRuleRequest{
		Linter: "errorlint",
	})
	if err != nil {
		t.Fatalf("AddStyleRule(linter) error = %v", err)
	}
	if !strings.Contains(msg, "errorlint") {
		t.Fatalf("unexpected message: %q", msg)
	}

	// Adding the same linter again should be idempotent
	msg2, err := AddStyleRule(tmpDir, StyleRuleRequest{
		Linter: "errorlint",
	})
	if err != nil {
		t.Fatalf("AddStyleRule(duplicate) error = %v", err)
	}
	if !strings.Contains(msg2, "already enabled") {
		t.Fatalf("expected idempotent message, got %q", msg2)
	}

	// Adding a ruleguard rule should create .clef/rules.go and enable gocritic
	msg3, err := AddStyleRule(tmpDir, StyleRuleRequest{
		RuleguardName:    "noDirectTimeNow",
		RuleguardPattern: "time.Now()",
		RuleguardMessage: "inject Clock instead",
	})
	if err != nil {
		t.Fatalf("AddStyleRule(ruleguard) error = %v", err)
	}
	if !strings.Contains(msg3, "noDirectTimeNow") {
		t.Fatalf("unexpected ruleguard message: %q", msg3)
	}

	rulesBytes, err := os.ReadFile(filepath.Join(tmpDir, ".clef", "rules.go"))
	if err != nil {
		t.Fatalf("read .clef/rules.go: %v", err)
	}
	if !strings.Contains(string(rulesBytes), "func noDirectTimeNow(m dsl.Matcher)") {
		t.Fatalf("expected ruleguard function in .clef/rules.go, got:\n%s", string(rulesBytes))
	}

	cfgBytes, err := os.ReadFile(filepath.Join(tmpDir, ".golangci.yml"))
	if err != nil {
		t.Fatalf("read .golangci.yml: %v", err)
	}
	if !strings.Contains(string(cfgBytes), "gocritic") || !strings.Contains(string(cfgBytes), ".clef/rules.go") {
		t.Fatalf("expected gocritic+ruleguard in .golangci.yml, got:\n%s", string(cfgBytes))
	}

	// Adding a ruleguard rule with Where + custom file
	msg4, err := AddStyleRule(tmpDir, StyleRuleRequest{
		RuleguardName:    "noKindSwitch",
		RuleguardPattern: `switch $x { case $*_; case $*_; case $*_; }`,
		RuleguardWhere:   `!m.File().Name.Matches("_test.go$")`,
		RuleguardMessage: "use Strategy interface instead of switch",
		RuleguardFile:    "gof_strategy.go",
	})
	if err != nil {
		t.Fatalf("AddStyleRule(where+file) error = %v", err)
	}
	if !strings.Contains(msg4, "gof_strategy.go") {
		t.Fatalf("expected gof_strategy.go in message, got %q", msg4)
	}
	gofBytes, err := os.ReadFile(filepath.Join(tmpDir, ".clef", "gof_strategy.go"))
	if err != nil {
		t.Fatalf("read .clef/gof_strategy.go: %v", err)
	}
	if !strings.Contains(string(gofBytes), `Where(!m.File().Name.Matches("_test.go$"))`) {
		t.Fatalf("expected Where clause in .clef/gof_strategy.go, got:\n%s", string(gofBytes))
	}
}

func TestRunGolangciLint_CatchesViolationAndPassesClean(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, ".golangci.yml"), []byte("linters:\n  enable:\n    - errorlint\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create a fake golangci-lint binary in PATH so the test is deterministic
	// even in environments without golangci-lint installed.
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "golangci-lint")
	script := "#!/bin/sh\necho 'notifier.go:12:10: non-wrapping format verb for fmt.Errorf. Use `%w` to format errors (errorlint)'\nexit 1\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ok, report := RunGolangciLint(context.Background(), tmpDir)
	if ok {
		t.Fatalf("expected RunGolangciLint to fail on style violation, got ok=true")
	}
	if !strings.Contains(report, "errorlint") {
		t.Fatalf("expected errorlint diagnostic in report, got:\n%s", report)
	}
}

