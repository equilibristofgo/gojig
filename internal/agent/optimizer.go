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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// EscapeAnalysisItem represents an allocation escaping to the heap
type EscapeAnalysisItem struct {
	File   string
	Line   int
	Reason string
}

// BenchmarkResult represents memory and execution speed per operation
type BenchmarkResult struct {
	Name        string
	NsPerOp     float64
	BytesPerOp  int64
	AllocsPerOp int64
}

var benchRegex = regexp.MustCompile(`(?m)^\s*([^\s]+)\s+(\d+)\s+([0-9\.]+)\s+ns/op\s+(\d+)\s+B/op\s+(\d+)\s+allocs/op`)

// RunEscapeAnalysis runs 'go build -gcflags="-m"' to pinpoint heap escapes
func RunEscapeAnalysis(ctx context.Context, targetDir string) ([]EscapeAnalysisItem, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "go", "build", "-gcflags=-m", ".")
	cmd.Dir = targetDir
	out, _ := cmd.CombinedOutput()

	var items []EscapeAnalysisItem
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "escapes to heap") || strings.Contains(line, "moved to heap") {
			parts := strings.Split(line, ":")
			if len(parts) >= 3 {
				file := filepath.Base(parts[0])
				lineNum, _ := strconv.Atoi(parts[1])
				reason := strings.TrimSpace(strings.Join(parts[2:], ":"))
				items = append(items, EscapeAnalysisItem{
					File:   file,
					Line:   lineNum,
					Reason: reason,
				})
			}
		}
	}

	return items, nil
}

// RunBenchmarks runs 'go test -bench=. -benchmem' to evaluate allocations
func RunBenchmarks(ctx context.Context, targetDir string) ([]BenchmarkResult, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "go", "test", "-bench=.", "-benchmem", ".")
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("benchmark execution failed: %v, output: %s", err, string(out))
	}

	matches := benchRegex.FindAllStringSubmatch(string(out), -1)
	var results []BenchmarkResult
	for _, m := range matches {
		if len(m) >= 6 {
			ns, _ := strconv.ParseFloat(m[3], 64)
			bytesOp, _ := strconv.ParseInt(m[4], 10, 64)
			allocsOp, _ := strconv.ParseInt(m[5], 10, 64)
			results = append(results, BenchmarkResult{
				Name:        m[1],
				NsPerOp:     ns,
				BytesPerOp:  bytesOp,
				AllocsPerOp: allocsOp,
			})
		}
	}

	return results, nil
}

// DiscoverBenchmarks scans *_test.go files in targetDir for Go benchmarks (func BenchmarkXxx(*testing.B)).
func DiscoverBenchmarks(targetDir string) ([]string, error) {
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var benches []string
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
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Benchmark") || len(fn.Name.Name) <= 9 {
				continue
			}
			if fn.Type.Params != nil && len(fn.Type.Params.List) == 1 {
				benches = append(benches, fn.Name.Name)
			}
		}
	}
	sort.Strings(benches)
	return benches, nil
}

// RunQuickBenchmarks executes package benchmarks with a short -benchtime=100ms budget for Phase 3 telemetry.
func RunQuickBenchmarks(ctx context.Context, targetDir string) ([]BenchmarkResult, error) {
	benches, err := DiscoverBenchmarks(targetDir)
	if err != nil || len(benches) == 0 {
		return nil, nil
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "go", "test", "-run=^$", "-bench=.", "-benchmem", "-benchtime=100ms", ".")
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("quick benchmark failed: %v, output: %s", err, string(out))
	}

	matches := benchRegex.FindAllStringSubmatch(string(out), -1)
	var results []BenchmarkResult
	for _, m := range matches {
		if len(m) >= 6 {
			ns, _ := strconv.ParseFloat(m[3], 64)
			bytesOp, _ := strconv.ParseInt(m[4], 10, 64)
			allocsOp, _ := strconv.ParseInt(m[5], 10, 64)
			results = append(results, BenchmarkResult{
				Name:        m[1],
				NsPerOp:     ns,
				BytesPerOp:  bytesOp,
				AllocsPerOp: allocsOp,
			})
		}
	}
	return results, nil
}

// FormatEscapeSummary produces a concise 1-line summary of heap escapes, scoped to touchedFiles when provided.
func FormatEscapeSummary(items []EscapeAnalysisItem, touchedFiles []string) string {
	filter := make(map[string]bool, len(touchedFiles))
	for _, f := range touchedFiles {
		filter[filepath.Base(f)] = true
	}

	var matched []EscapeAnalysisItem
	for _, item := range items {
		if len(filter) == 0 || filter[filepath.Base(item.File)] {
			matched = append(matched, item)
		}
	}

	if len(matched) == 0 {
		return "0 heap escapes"
	}

	sample := matched[0]
	if len(matched) == 1 {
		return fmt.Sprintf("1 heap escape (%s:%d)", sample.File, sample.Line)
	}
	return fmt.Sprintf("%d heap escapes (e.g. %s:%d)", len(matched), sample.File, sample.Line)
}

// FormatBenchmarkSummary produces a concise 1-line summary of benchmark results.
func FormatBenchmarkSummary(results []BenchmarkResult) string {
	if len(results) == 0 {
		return ""
	}
	parts := make([]string, 0, len(results))
	for i, r := range results {
		if i >= 3 {
			parts = append(parts, fmt.Sprintf("+%d more", len(results)-3))
			break
		}
		parts = append(parts, fmt.Sprintf("%s: %.0fns/op %dB %dallocs", r.Name, r.NsPerOp, r.BytesPerOp, r.AllocsPerOp))
	}
	return strings.Join(parts, "; ")
}

