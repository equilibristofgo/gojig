package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// UncoveredBlock represents a contiguous code block with 0 executions
type UncoveredBlock struct {
	File      string
	StartLine int
	StartCol  int
	EndLine   int
	EndCol    int
	NumStmt   int
	Snippet   string
}

// AnalyzeCoverage runs 'go test -coverprofile' and returns uncovered blocks
func AnalyzeCoverage(ctx context.Context, targetDir string) ([]UncoveredBlock, error) {
	covFile := filepath.Join(targetDir, "coverage.out")
	defer func() {
		_ = os.Remove(covFile)
	}()

	cmdCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "go", "test", "-coverprofile="+covFile, ".")
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("coverage run failed: %v, output: %s", err, string(out))
	}

	data, err := os.ReadFile(covFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read coverage.out: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	var uncovered []UncoveredBlock

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}

		// Format: filename:startLine.startCol,endLine.endCol numStmt count
		// e.g.: github.com/equilibristofgo/gojig/sandboxes/02_http_api/server.go:45.2,47.3 2 0
		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}

		count, _ := strconv.Atoi(parts[2])
		if count > 0 {
			continue // Covered!
		}

		locParts := strings.Split(parts[0], ":")
		if len(locParts) < 2 {
			continue
		}
		rawFile := locParts[0]
		rangeParts := strings.Split(locParts[1], ",")
		if len(rangeParts) < 2 {
			continue
		}

		startParts := strings.Split(rangeParts[0], ".")
		endParts := strings.Split(rangeParts[1], ".")
		startLine, _ := strconv.Atoi(startParts[0])
		startCol, _ := strconv.Atoi(startParts[1])
		endLine, _ := strconv.Atoi(endParts[0])
		endCol, _ := strconv.Atoi(endParts[1])
		numStmt, _ := strconv.Atoi(parts[1])

		fileName := filepath.Base(rawFile)
		fullPath := filepath.Join(targetDir, fileName)

		snippet := ""
		if fileBytes, err := os.ReadFile(fullPath); err == nil {
			fLines := strings.Split(string(fileBytes), "\n")
			sIdx := startLine - 1
			if sIdx < 0 {
				sIdx = 0
			}
			eIdx := endLine
			if eIdx > len(fLines) {
				eIdx = len(fLines)
			}
			if sIdx <= eIdx && sIdx < len(fLines) {
				snippet = strings.Join(fLines[sIdx:eIdx], "\n")
			}
		}

		uncovered = append(uncovered, UncoveredBlock{
			File:      fileName,
			StartLine: startLine,
			StartCol:  startCol,
			EndLine:   endLine,
			EndCol:    endCol,
			NumStmt:   numStmt,
			Snippet:   snippet,
		})
	}

	return uncovered, nil
}

// FormatUncoveredPrompt formats the uncovered blocks into a concise instruction for Qwen-Coder
func FormatUncoveredPrompt(blocks []UncoveredBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("🎯 UNCOVERED CODE BRANCHES (0% Coverage):\n")
	for _, b := range blocks {
		sb.WriteString(fmt.Sprintf("• %s:%d-%d (%d statements):\n", b.File, b.StartLine, b.EndLine, b.NumStmt))
		if b.Snippet != "" {
			sb.WriteString(fmt.Sprintf("  ```go\n%s\n  ```\n", b.Snippet))
		}
	}
	sb.WriteString("Write unit tests that specifically trigger and exercise these uncovered branches.\n")
	return sb.String()
}

