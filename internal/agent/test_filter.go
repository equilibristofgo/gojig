package agent

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// FailedTestDetail encapsulates surgical information about a failing unit test
type FailedTestDetail struct {
	TestName          string
	TestFile          string
	LineNumber        int
	FailureMessage    string
	TestCodeSnippet   string
	TestedFuncSnippet string
	RuntimeSnapshot   string // Formatted runtime debug snapshot from Delve
}

var (
	failLineRegex = regexp.MustCompile(`(?m)^\s*--- FAIL:\s+([^\s]+)\s+\(`)
	fileLineRegex = regexp.MustCompile(`(?m)^\s*([a-zA-Z0-9_\-\./]+_test\.go):(\d+):\s*(.*)$`)
)

// ParseTestFailures extracts surgical failure details from a 'go test -v' report
func ParseTestFailures(testReport string, targetDir string) []FailedTestDetail {
	var failures []FailedTestDetail
	lines := strings.Split(testReport, "\n")

	var currentTestName string
	testFailuresMap := make(map[string][]string)

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "=== RUN") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 3 {
				currentTestName = parts[2]
			}
		} else if strings.HasPrefix(trimmed, "--- FAIL:") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 3 {
				failName := parts[2]
				testFailuresMap[failName] = append(testFailuresMap[failName], trimmed)
			}
		} else if currentTestName != "" {
			if strings.Contains(line, "_test.go:") {
				testFailuresMap[currentTestName] = append(testFailuresMap[currentTestName], line)
			}
		}
	}

	for testName, logLines := range testFailuresMap {
		detail := FailedTestDetail{
			TestName: testName,
		}

		for _, l := range logLines {
			match := fileLineRegex.FindStringSubmatch(l)
			if len(match) >= 4 {
				detail.TestFile = match[1]
				lineNum, _ := strconv.Atoi(match[2])
				detail.LineNumber = lineNum
				detail.FailureMessage = strings.TrimSpace(match[3])
				break
			}
		}

		// If test file path is relative, resolve it within targetDir
		fullTestPath := detail.TestFile
		if !filepath.IsAbs(fullTestPath) && targetDir != "" {
			fullTestPath = filepath.Join(targetDir, detail.TestFile)
		}

		// Extract test function AST snippet
		if detail.TestFile != "" && fullTestPath != "" {
			snippet := extractFuncDeclAST(fullTestPath, detail.TestName, detail.LineNumber)
			if snippet != "" {
				detail.TestCodeSnippet = snippet
			}
		}

		// Attempt to discover implementation function under test
		if detail.TestName != "" && targetDir != "" {
			candidateFunc := inferTestedFunctionName(detail.TestName)
			if candidateFunc != "" {
				implSnippet := findFuncInDir(targetDir, candidateFunc)
				if implSnippet != "" {
					detail.TestedFuncSnippet = implSnippet
				}
			}
		}

		failures = append(failures, detail)
	}

	return failures
}

// extractFuncDeclAST parses the file and extracts the exact function declaration
func extractFuncDeclAST(filePath string, funcName string, lineNum int) string {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}

	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, filePath, content, parser.ParseComments)
	if err != nil {
		return extractLinesAround(string(content), lineNum, 6)
	}

	var foundDecl *ast.FuncDecl
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Name.Name == funcName {
			foundDecl = fn
			break
		}
		// Or check if lineNum falls within this function
		startLine := fset.Position(fn.Pos()).Line
		endLine := fset.Position(fn.End()).Line
		if lineNum >= startLine && lineNum <= endLine {
			foundDecl = fn
			break
		}
	}

	if foundDecl != nil {
		start := fset.Position(foundDecl.Pos()).Offset
		end := fset.Position(foundDecl.End()).Offset
		if start >= 0 && end <= len(content) && start < end {
			return strings.TrimSpace(string(content[start:end]))
		}
	}

	return extractLinesAround(string(content), lineNum, 6)
}

func extractLinesAround(content string, targetLine int, radius int) string {
	if targetLine <= 0 {
		return ""
	}
	lines := strings.Split(content, "\n")
	start := targetLine - radius - 1
	if start < 0 {
		start = 0
	}
	end := targetLine + radius
	if end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[start:end], "\n")
}

func inferTestedFunctionName(testName string) string {
	trimmed := strings.TrimPrefix(testName, "Test")
	if idx := strings.Index(trimmed, "/"); idx != -1 {
		trimmed = trimmed[:idx]
	}
	if len(trimmed) == 0 {
		return ""
	}
	return trimmed
}

func findFuncInDir(dir string, targetFunc string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		fullPath := filepath.Join(dir, e.Name())
		content, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}

		node, err := parser.ParseFile(fset, fullPath, content, parser.ParseComments)
		if err != nil {
			continue
		}

		for _, decl := range node.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			// Match exact name or prefix
			if fn.Name.Name == targetFunc || strings.HasPrefix(targetFunc, fn.Name.Name) {
				start := fset.Position(fn.Pos()).Offset
				end := fset.Position(fn.End()).Offset
				if start >= 0 && end <= len(content) && start < end {
					return fmt.Sprintf("// Found in %s:\n%s", e.Name(), strings.TrimSpace(string(content[start:end])))
				}
			}
		}
	}
	return ""
}

// BuildSurgicalTestPrompt creates a compact, focused prompt for Qwen-Coder
func BuildSurgicalTestPrompt(goal string, failures []FailedTestDetail, targetFile string, currentContent string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Goal to achieve: %s\n\n", goal))

	if len(failures) > 0 {
		b.WriteString("🚨 SURGICAL TEST FAILURE TRACE:\n")
		for _, f := range failures {
			b.WriteString(fmt.Sprintf("• Test: %s\n", f.TestName))
			if f.TestFile != "" && f.LineNumber > 0 {
				b.WriteString(fmt.Sprintf("  Location: %s:%d\n", f.TestFile, f.LineNumber))
			}
			if f.FailureMessage != "" {
				b.WriteString(fmt.Sprintf("  Assertion Error: %s\n", f.FailureMessage))
			}
			if f.TestCodeSnippet != "" {
				b.WriteString(fmt.Sprintf("\n  Failing Test Code:\n  ```go\n%s\n  ```\n", f.TestCodeSnippet))
			}
			if f.TestedFuncSnippet != "" {
				b.WriteString(fmt.Sprintf("\n  Tested Implementation:\n  ```go\n%s\n  ```\n", f.TestedFuncSnippet))
			}
			if f.RuntimeSnapshot != "" {
				b.WriteString(fmt.Sprintf("\n  %s\n", f.RuntimeSnapshot))
			}
		}
	}

	b.WriteString(fmt.Sprintf("\nFile to fix: %s\n", filepath.Base(targetFile)))
	b.WriteString(fmt.Sprintf("Current content of %s:\n%s\n\n", filepath.Base(targetFile), currentContent))
	b.WriteString(fmt.Sprintf("Fix the exact logical discrepancy so the unit tests pass.\nOutput the complete corrected Go code for %s ONLY, without markdown fences or explanations:", filepath.Base(targetFile)))

	return b.String()
}
