package agent_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/equilibristofgo/gojig/internal/agent"
)

func TestParseTestFailuresSurgical(t *testing.T) {
	sampleReport := `=== RUN   TestCreateAndGetTask
--- PASS: TestCreateAndGetTask (0.00s)
=== RUN   TestCreateTaskEmptyTitle
    service_test.go:34: expected ErrEmptyTitle, got nil
--- FAIL: TestCreateTaskEmptyTitle (0.00s)
FAIL
FAIL	github.com/equilibristofgo/gojig/sandboxes/01_task_service	0.002s
FAIL`

	targetDir, err := filepath.Abs(filepath.Join("..", "..", "sandboxes", "01_task_service"))
	if err != nil {
		t.Fatalf("failed to resolve sandbox dir: %v", err)
	}
	failures := agent.ParseTestFailures(sampleReport, targetDir)

	if len(failures) != 1 {
		t.Fatalf("expected 1 failure extracted, got %d", len(failures))
	}

	f := failures[0]
	if f.TestName != "TestCreateTaskEmptyTitle" {
		t.Errorf("expected TestName 'TestCreateTaskEmptyTitle', got '%s'", f.TestName)
	}
	if f.TestFile != "service_test.go" {
		t.Errorf("expected TestFile 'service_test.go', got '%s'", f.TestFile)
	}
	if f.LineNumber != 34 {
		t.Errorf("expected LineNumber 34, got %d", f.LineNumber)
	}
	if f.FailureMessage != "expected ErrEmptyTitle, got nil" {
		t.Errorf("expected FailureMessage 'expected ErrEmptyTitle, got nil', got '%s'", f.FailureMessage)
	}
	if !strings.Contains(f.TestCodeSnippet, "func TestCreateTaskEmptyTitle") {
		t.Errorf("expected TestCodeSnippet to contain func declaration, got:\n%s", f.TestCodeSnippet)
	}
	if !strings.Contains(f.TestedFuncSnippet, "CreateTask") {
		t.Errorf("expected TestedFuncSnippet to contain CreateTask function, got:\n%s", f.TestedFuncSnippet)
	}

	prompt := agent.BuildSurgicalTestPrompt("Validate empty title", failures, "service.go", "package baseproject...")
	if !strings.Contains(prompt, "expected ErrEmptyTitle, got nil") {
		t.Errorf("prompt missing assertion error")
	}
	if !strings.Contains(prompt, "service_test.go:34") {
		t.Errorf("prompt missing file/line location")
	}

	t.Logf("✓ Surgical Test Failure Filter successfully verified!\nExtracted Snippet:\n%s\nTarget Func Snippet:\n%s", f.TestCodeSnippet, f.TestedFuncSnippet)
}
