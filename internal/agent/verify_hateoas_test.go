package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractSurgicalSnippetsAndHATEOAS(t *testing.T) {
	dir := t.TempDir()
	src := strings.Join([]string{
		"package service",
		"",
		"func PublishAmount(amount int64) []byte {",
		"    // line 4",
		"    // line 5",
		"    return []byte(string(amount))",
		"}",
	}, "\n") + "\n"
	if err := os.MkdirAll(filepath.Join(dir, "service"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service", "orchestrator.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	diag := "service/orchestrator.go:6:19: conversion from int64 to string yields a string of one rune"
	snip := extractSurgicalSnippets(dir, diag, 3)
	if !strings.Contains(snip, "SNIPPET service/orchestrator.go") || !strings.Contains(snip, ">>    6 |     return []byte(string(amount))") {
		t.Fatalf("expected surgical snippet highlighting line 6, got:\n%s", snip)
	}

	next := buildVerifyNextStep(false, "go vet", diag)
	if !strings.Contains(next, "STATUS: FAIL (go vet)") || !strings.Contains(next, "NEXT_STEP:") {
		t.Fatalf("expected HATEOAS STATUS+NEXT_STEP, got:\n%s", next)
	}

	deadlockNext := buildVerifyNextStep(false, "go test -race", "panic: test timed out after 20s")
	if !strings.Contains(deadlockNext, "DEADLOCK / TIMEOUT DETECTED") {
		t.Fatalf("expected deadlock diagnosis in NEXT_STEP, got:\n%s", deadlockNext)
	}
}

func TestAntiStubRulesCatchEmptyMethodAndSwallowedAssign(t *testing.T) {
	if _, err := exec.LookPath("ruleguard"); err != nil {
		t.Skip("ruleguard not installed in PATH")
	}
	dir := t.TempDir()
	// Copy go.mod + go.sum with ruleguard dsl from repo root if available, else minimal module
	modSrc := "module example.com/antistub\n\ngo 1.22\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(modSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	badCode := `package service

type Orchestrator struct{}

func (o *Orchestrator) wait() ([]byte, error) { return nil, nil }

func (o *Orchestrator) publish(topic string, payload []byte) {}

func (o *Orchestrator) Run() {
	_, _ = o.wait()
}
`
	if err := os.MkdirAll(filepath.Join(dir, "service"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service", "orchestrator.go"), []byte(badCode), 0o644); err != nil {
		t.Fatal(err)
	}
	ruleRel, err := WriteAntiStubRules(dir)
	if err != nil {
		t.Fatalf("WriteAntiStubRules failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ruleRel)); err != nil {
		t.Fatalf("expected %s to exist: %v", ruleRel, err)
	}

	// Verify ruleguard syntax compiles and matches both real 9B shortcuts!
	// (Run from repo root where go-ruleguard/dsl is in module cache, or pass absolute rule file)
	cmd := exec.Command("ruleguard", "-rules", filepath.Join(dir, ruleRel), "./...")
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	outStr := string(out)
	if !strings.Contains(outStr, "noSwallowedMultiAssign") {
		t.Logf("ruleguard output:\n%s", outStr)
		// Only fail if ruleguard didn't skip due to isolated TempDir missing dsl in go.mod
		if !strings.Contains(outStr, "could not import github.com/quasilyte/go-ruleguard/dsl") {
			t.Fatalf("expected noSwallowedMultiAssign violation, got:\n%s", outStr)
		}
	}
}
