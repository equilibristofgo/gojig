package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTraceRecorder(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "trace_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	traceFile := filepath.Join(tempDir, "trace.jsonl")
	trace := InitTrace("human", "Test goal", tempDir, traceFile)

	step := TraceStep{
		Phase:        "phase2_apply",
		Actor:        "human",
		File:         "service.go",
		BeforeCode:   "func A() {}",
		AfterCode:    "func A() { println(1) }",
		DiffOrOutput: SimpleLineDiff("service.go", "func A() {}", "func A() { println(1) }"),
	}
	trace.RecordStep(step)

	if err := trace.Finish(true, ""); err != nil {
		t.Fatalf("failed to finish trace: %v", err)
	}

	data, err := os.ReadFile(traceFile)
	if err != nil {
		t.Fatalf("failed to read trace file: %v", err)
	}

	traceStr := string(data)
	if !strings.Contains(traceStr, `"actor":"human"`) {
		t.Errorf("trace missing human actor:\n%s", traceStr)
	}
	if !strings.Contains(traceStr, `"goal":"Test goal"`) {
		t.Errorf("trace missing goal:\n%s", traceStr)
	}
	t.Logf("✓ Trace JSONL written successfully (%d bytes)", len(data))
}

func TestHumanPromptGeneration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "human_prompt_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	ctx := HumanPromptContext{
		Goal:           "Add priority validation",
		TargetFile:     filepath.Join(tempDir, "model.go"),
		TargetSymbol:   "Task",
		TopologicalDAG: []string{"model", "service"},
		InterfaceGaps: []MissingInterfaceMethod{
			{
				ConcreteTypeName: "MemoryService",
				InterfaceName:    "Service",
				MethodName:       "Validate",
				StubCode:         "func (m *MemoryService) Validate() error { return nil }",
			},
		},
	}

	path, err := GenerateHumanPromptFile(tempDir, ctx)
	if err != nil {
		t.Fatalf("failed to generate prompt file: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read generated prompt file: %v", err)
	}

	s := string(content)
	if !strings.Contains(s, "Human LLM Surgical Context") || !strings.Contains(s, "Validate") {
		t.Errorf("prompt file content unexpected:\n%s", s)
	}
	t.Logf("✓ .clef_human_prompt.md generated with accurate surgical context (%d bytes)", len(content))
}

