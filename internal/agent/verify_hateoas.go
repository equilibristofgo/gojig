package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var diagFileLineRe = regexp.MustCompile(`([A-Za-z0-9_./-]+\.go):(\d+)(?::\d+)?:`)

// extractSurgicalSnippets parses Go compiler/vet/ruleguard/test diagnostics for file.go:line references
// and returns compact ±5 line code excerpts so small 9B models can patch with single_find_and_replace
// without burning ~2,000 extra tokens calling read_file on the entire file.
func extractSurgicalSnippets(workspaceDir, diagText string, maxSnippets int) string {
	if maxSnippets <= 0 {
		maxSnippets = 3
	}
	matches := diagFileLineRe.FindAllStringSubmatch(diagText, -1)
	if len(matches) == 0 {
		return ""
	}

	seen := make(map[string]bool)
	var blocks []string
	for _, m := range matches {
		if len(blocks) >= maxSnippets {
			break
		}
		rawFile := m[1]
		lineNum, err := strconv.Atoi(m[2])
		if err != nil || lineNum <= 0 {
			continue
		}
		absPath := rawFile
		if !filepath.IsAbs(absPath) {
			absPath = filepath.Join(workspaceDir, rawFile)
		}
		rel, rerr := filepath.Rel(workspaceDir, absPath)
		if rerr != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		key := fmt.Sprintf("%s:%d", rel, lineNum)
		if seen[key] {
			continue
		}
		seen[key] = true

		content, err := os.ReadFile(absPath)
		if err != nil {
			continue
		}
		lines := strings.Split(string(content), "\n")
		start := lineNum - 5
		if start < 1 {
			start = 1
		}
		end := lineNum + 5
		if end > len(lines) {
			end = len(lines)
		}

		var sb strings.Builder
		fmt.Fprintf(&sb, "SNIPPET %s (L%d-L%d):\n", filepath.ToSlash(rel), start, end)
		for ln := start; ln <= end; ln++ {
			marker := "  "
			if ln == lineNum {
				marker = ">>"
			}
			fmt.Fprintf(&sb, "%s %4d | %s\n", marker, ln, lines[ln-1])
		}
		blocks = append(blocks, strings.TrimRight(sb.String(), "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

// buildVerifyNextStep produces a compact HATEOAS directive telling a local SLM the exact next loop action.
func buildVerifyNextStep(allClean bool, failedStep, fullDiag string) string {
	if allClean {
		if strings.Contains(fullDiag, "[no test files]") {
			return "STATUS: PASS (0 build/vet/ruleguard errors, but some packages have [no test files])\n" +
				"NEXT_STEP: Add unit tests with -race (happy path + error/compensation) or run go_audit_contracts before delivery."
		}
		if strings.Contains(fullDiag, "[no tests to run]") {
			return "STATUS: PASS (0 build/vet/ruleguard errors, but [no tests to run] matched the filter)\n" +
				"NEXT_STEP: Re-run go_verify_and_autofix without test_run (or verify that test functions start with Test/Example)."
		}
		return "STATUS: PASS (go build, go vet, ruleguard, go test -race all clean)\n" +
			"NEXT_STEP: Run go_audit_contracts (and gremlins unleash if hardening) to complete verification."
	}

	if strings.Contains(fullDiag, "test timed out") || strings.Contains(fullDiag, "all goroutines are asleep - deadlock") {
		return fmt.Sprintf("STATUS: FAIL (%s — DEADLOCK / TIMEOUT DETECTED)\n", failedStep) +
			"NEXT_STEP: Inspect the goroutine lock/channel wait in the snippet above (release sync.Mutex before invoking callbacks or subscribe buffered channels before Publish), patch with single_find_and_replace, and call go_verify_and_autofix again."
	}

	return fmt.Sprintf("STATUS: FAIL (%s)\n", failedStep) +
		"NEXT_STEP: Fix ONLY the exact lines marked with '>>' above using single_find_and_replace (no need to read_file the whole file), then call go_verify_and_autofix again until STATUS: PASS."
}
