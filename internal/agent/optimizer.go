package agent

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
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

