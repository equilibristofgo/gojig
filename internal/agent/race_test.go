package agent_test

import (
	"testing"

	"github.com/equilibristofgo/gojig/internal/agent"
)

func TestParseRaceReport(t *testing.T) {
	sampleReport := `==================
WARNING: DATA RACE
Write at 0x00c000122108 by goroutine 8:
  github.com/equilibristofgo/gojig/sandboxes/03_concurrency.(*Counter).Increment()
      /workspace/gojig/sandboxes/03_concurrency/counter.go:18 +0x38

Previous read at 0x00c000122108 by goroutine 7:
  github.com/equilibristofgo/gojig/sandboxes/03_concurrency.(*Counter).Value()
      /workspace/gojig/sandboxes/03_concurrency/counter.go:24 +0x2e
==================`

	detail := agent.ParseRaceReport(sampleReport)
	if detail == nil {
		t.Fatalf("expected non-nil race report detail")
	}

	if detail.WriteFile != "counter.go" || detail.WriteLine != 18 {
		t.Errorf("expected write at counter.go:18, got %s:%d", detail.WriteFile, detail.WriteLine)
	}
	if detail.ReadFile != "counter.go" || detail.ReadLine != 24 {
		t.Errorf("expected read at counter.go:24, got %s:%d", detail.ReadFile, detail.ReadLine)
	}

	prompt := detail.BuildRaceFixPrompt("package main", "counter.go")
	t.Logf("Generated Race Fix Prompt:\n%s", prompt)
}

