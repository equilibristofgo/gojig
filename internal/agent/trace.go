package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// TraceStep records an interaction or code transformation step
type TraceStep struct {
	Phase         string        `json:"phase"`
	Actor         string        `json:"actor"` // "human" vs "qwen2.5-coder:7b" vs "clef-flash"
	File          string        `json:"file,omitempty"`
	Prompt        string        `json:"prompt,omitempty"`
	BeforeCode    string        `json:"before_code,omitempty"`
	DiffOrOutput  string        `json:"diff_or_output,omitempty"`
	AfterCode     string        `json:"after_code,omitempty"`
	Duration      time.Duration `json:"duration_ms"`
	TokensPrompt  int           `json:"tokens_prompt,omitempty"`
	TokensOutput  int           `json:"tokens_output,omitempty"`
	Error         string        `json:"error,omitempty"`
}

// VerificationRecord records a single round of static/semantic verification
type VerificationRecord struct {
	Round             int      `json:"round"`
	DiagnosticsClean  bool     `json:"diagnostics_clean"`
	GoVetClean        bool     `json:"go_vet_clean"`
	SSANilnessClean   bool     `json:"ssa_nilness_clean"`
	TestsPassed       bool     `json:"tests_passed"`
	RaceClean         bool     `json:"race_clean"`
	LeaksClean        bool     `json:"leaks_clean"`
	FailingTestNames  []string `json:"failing_tests,omitempty"`
	DelveSnapshotUsed bool     `json:"delve_snapshot_used,omitempty"`
}

// ExecutionTrace represents a complete flight recorder trace of an agent run
type ExecutionTrace struct {
	Timestamp          time.Time            `json:"timestamp"`
	Mode               string               `json:"mode"` // "human", "neuro-symbolic", "vanilla"
	RuleInjectionMode  string               `json:"rule_injection_mode,omitempty"`
	Goal               string               `json:"goal"`
	WorkspaceDir       string               `json:"workspace_dir"`
	TargetFile         string               `json:"target_file"`
	TopologicalDAG     []string             `json:"topological_dag,omitempty"`
	Steps              []TraceStep          `json:"steps"`
	Verifications      []VerificationRecord `json:"verifications"`
	VerificationRounds int                  `json:"verification_rounds,omitempty"`
	FirstPassSuccess   bool                 `json:"first_pass_success,omitempty"`
	TotalPromptTokens  int                  `json:"total_prompt_tokens,omitempty"`
	TotalOutputTokens  int                  `json:"total_output_tokens,omitempty"`
	TotalDuration      time.Duration        `json:"total_duration_ms"`
	Success            bool                 `json:"success"`
	ErrorMessage       string               `json:"error_message,omitempty"`
	mu                 sync.Mutex           `json:"-"`
}

var currentTrace *ExecutionTrace
var traceFilePath string

// InitTrace initializes the global execution trace
func InitTrace(mode, goal, workspaceDir, tracePath string) *ExecutionTrace {
	traceFilePath = tracePath
	currentTrace = &ExecutionTrace{
		Timestamp:    time.Now(),
		Mode:         mode,
		Goal:         goal,
		WorkspaceDir: workspaceDir,
		Steps:        make([]TraceStep, 0),
		Verifications: make([]VerificationRecord, 0),
	}
	return currentTrace
}

// GetCurrentTrace returns the active trace
func GetCurrentTrace() *ExecutionTrace {
	return currentTrace
}

// RecordStep records a new step in the trace
func (t *ExecutionTrace) RecordStep(step TraceStep) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Steps = append(t.Steps, step)
}

// RecordVerification records a verification round
func (t *ExecutionTrace) RecordVerification(v VerificationRecord) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Verifications = append(t.Verifications, v)
}

// Finish marks the trace as completed and persists it if a trace file was configured
func (t *ExecutionTrace) Finish(success bool, errMsg string) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	t.Success = success
	t.ErrorMessage = errMsg
	t.TotalDuration = time.Since(t.Timestamp)

	if traceFilePath == "" {
		return nil
	}

	data, err := json.Marshal(t)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(traceFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("failed to open trace file %s: %w", traceFilePath, err)
	}
	defer f.Close()

	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}

	return nil
}

// SimpleLineDiff computes a unified diff-like string between before and after
func SimpleLineDiff(fileName, before, after string) string {
	if before == after {
		return "--- No changes ---"
	}
	bLines := strings.Split(before, "\n")
	aLines := strings.Split(after, "\n")

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("--- a/%s\n+++ b/%s\n", fileName, fileName))

	maxLen := len(bLines)
	if len(aLines) > maxLen {
		maxLen = len(aLines)
	}

	for i := 0; i < maxLen; i++ {
		var bLine, aLine string
		hasB := i < len(bLines)
		hasA := i < len(aLines)
		if hasB {
			bLine = bLines[i]
		}
		if hasA {
			aLine = aLines[i]
		}

		if hasB && hasA && bLine == aLine {
			continue
		}
		if hasB && (!hasA || bLine != aLine) {
			sb.WriteString(fmt.Sprintf("-%d: %s\n", i+1, bLine))
		}
		if hasA && (!hasB || bLine != aLine) {
			sb.WriteString(fmt.Sprintf("+%d: %s\n", i+1, aLine))
		}
	}

	return sb.String()
}

