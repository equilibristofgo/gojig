package agent

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// FuzzResult holds details about any panic or crash found by 'go test -fuzz'
type FuzzResult struct {
	FuzzTarget string
	Failed     bool
	CrashInput string
	PanicTrace string
}

// RunShortFuzz executes fuzz tests for a very short duration (e.g. 2-3s) to catch panics or boundary bugs
func RunShortFuzz(ctx context.Context, targetDir, fuzzTarget string, duration time.Duration) (*FuzzResult, error) {
	if duration <= 0 {
		duration = 2 * time.Second
	}

	cmdCtx, cancel := context.WithTimeout(ctx, duration+5*time.Second)
	defer cancel()

	fuzzTimeArg := fmt.Sprintf("-fuzztime=%v", duration)
	args := []string{"test", "-fuzz=" + fuzzTarget, fuzzTimeArg}
	cmd := exec.CommandContext(cmdCtx, "go", args...)
	cmd.Dir = targetDir

	out, err := cmd.CombinedOutput()
	outputStr := string(out)

	res := &FuzzResult{
		FuzzTarget: fuzzTarget,
	}

	if err != nil || strings.Contains(outputStr, "Failing input") || strings.Contains(outputStr, "panic:") {
		res.Failed = true
		lines := strings.Split(outputStr, "\n")
		var trace []string
		for _, line := range lines {
			if strings.Contains(line, "Failing input") || strings.Contains(line, "panic:") || strings.Contains(line, ".go:") {
				trace = append(trace, line)
			}
		}
		res.PanicTrace = strings.Join(trace, "\n")
	}

	return res, nil
}

