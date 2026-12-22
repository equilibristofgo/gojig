package agent

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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

// DiscoverFuzzTargets scans *_test.go files in targetDir for Go fuzz targets (func FuzzXxx(*testing.F)).
func DiscoverFuzzTargets(targetDir string) ([]string, error) {
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var targets []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(targetDir, entry.Name()), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Fuzz") || len(fn.Name.Name) <= 4 {
				continue
			}
			if fn.Type.Params != nil && len(fn.Type.Params.List) == 1 {
				targets = append(targets, fn.Name.Name)
			}
		}
	}
	sort.Strings(targets)
	return targets, nil
}

// RunShortFuzz executes fuzz tests for a very short duration (e.g. 2-3s) to catch panics or boundary bugs
func RunShortFuzz(ctx context.Context, targetDir, fuzzTarget string, duration time.Duration) (*FuzzResult, error) {
	if duration <= 0 {
		duration = 2 * time.Second
	}

	cmdCtx, cancel := context.WithTimeout(ctx, duration+30*time.Second)
	defer cancel()

	fuzzTimeArg := fmt.Sprintf("-fuzztime=%v", duration)
	args := []string{"test", "-run=^$", "-fuzz=" + fuzzTarget, fuzzTimeArg}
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
			trimmed := strings.TrimSpace(line)
			if strings.Contains(line, "Failing input") && res.CrashInput == "" {
				res.CrashInput = trimmed
			}
			if strings.Contains(line, "Failing input") || strings.Contains(line, "panic:") || strings.Contains(line, ".go:") || strings.HasPrefix(trimmed, "--- FAIL:") {
				trace = append(trace, line)
			}
		}
		res.PanicTrace = strings.Join(trace, "\n")
	}

	return res, nil
}

// RunPackageShortFuzz discovers Fuzz* targets in targetDir and runs short fuzzing (capped to 3 targets).
// Returns (ranCount, failedResults, summary). Clean no-op when no Fuzz* targets exist.
func RunPackageShortFuzz(ctx context.Context, targetDir string, duration time.Duration) (int, []*FuzzResult, string) {
	targets, err := DiscoverFuzzTargets(targetDir)
	if err != nil || len(targets) == 0 {
		return 0, nil, ""
	}
	if len(targets) > 3 {
		targets = targets[:3]
	}

	var failed []*FuzzResult
	for _, target := range targets {
		res, runErr := RunShortFuzz(ctx, targetDir, "^"+target+"$", duration)
		if runErr != nil {
			continue
		}
		if res != nil && res.Failed {
			failed = append(failed, res)
		}
	}
	if len(failed) > 0 {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Fuzzing detected %d crash(es) across %d target(s):\n", len(failed), len(targets)))
		for _, f := range failed {
			sb.WriteString(fmt.Sprintf("- %s: %s\n%s\n", f.FuzzTarget, f.CrashInput, f.PanicTrace))
		}
		return len(targets), failed, sb.String()
	}
	return len(targets), nil, fmt.Sprintf("%d target(s) fuzzed cleanly (%v each)", len(targets), duration)
}

