package agent

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// HasConcurrentConstructs inspects all Go source files in dir and checks if goroutines ('go func()')
// or channels ('chan') are declared.
func HasConcurrentConstructs(dir string) bool {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}

	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") {
			fullPath := filepath.Join(dir, e.Name())
			node, err := parser.ParseFile(fset, fullPath, nil, 0)
			if err != nil {
				continue
			}

			hasConcur := false
			ast.Inspect(node, func(n ast.Node) bool {
				switch n.(type) {
				case *ast.GoStmt:
					hasConcur = true
					return false
				case *ast.ChanType:
					hasConcur = true
					return false
				}
				return true
			})

			if hasConcur {
				return true
			}
		}
	}
	return false
}

// LeakResult holds details about goroutine leaks detected during test execution
type LeakResult struct {
	LeakedCount int
	StackDump   string
}

// CheckGoroutineLeaks runs package tests with a test wrapper checking for lingering goroutines
func CheckGoroutineLeaks(ctx context.Context, dir string) (*LeakResult, error) {
	// Execute 'go test -v' looking for hanging goroutines by inspecting stack dumps or timeouts
	cmdCtx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "go", "test", "-v", "-timeout=60s", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	outStr := string(out)

	if strings.Contains(outStr, "panic: test timed out") || strings.Contains(outStr, "goroutine ") && strings.Contains(outStr, "[chan receive]") {
		// Goroutine leak causing hang/timeout or blocked chan receive detected
		stack := extractLeakStack(outStr)
		return &LeakResult{
			LeakedCount: strings.Count(outStr, "[chan receive]"),
			StackDump:   stack,
		}, nil
	}

	if err != nil && strings.Contains(outStr, "FAIL") {
		return nil, nil // normal test failure, not necessarily a leak
	}

	return nil, nil
}

func extractLeakStack(output string) string {
	lines := strings.Split(output, "\n")
	var stackLines []string
	capture := false
	for _, l := range lines {
		if strings.Contains(l, "goroutine ") && (strings.Contains(l, "[chan receive]") || strings.Contains(l, "[select]")) {
			capture = true
		}
		if capture {
			stackLines = append(stackLines, l)
			if len(stackLines) > 25 {
				break
			}
		}
	}
	return strings.Join(stackLines, "\n")
}

// FormatLeakPrompt formats goroutine leak trace into prompt for Qwen-Coder
func (l *LeakResult) FormatLeakPrompt() string {
	if l == nil || l.StackDump == "" {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("🚰 [GOROUTINE LEAK DETECTED] Goroutines remained blocked waiting on channels/mutexes after test completed:\n")
	sb.WriteString("```\n" + l.StackDump + "\n```\n")
	sb.WriteString("Ensure all worker goroutines terminate properly, channels are closed, or contexts are canceled when operations complete.\n")
	return sb.String()
}
