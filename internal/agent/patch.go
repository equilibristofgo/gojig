package agent

import (
	"bytes"
	"fmt"
	"go/format"
	"regexp"
	"strings"

	"golang.org/x/tools/imports"
)

// SearchReplaceBlock represents a surgical edit
type SearchReplaceBlock struct {
	Search  string
	Replace string
}

// Regex to detect SEARCH / REPLACE blocks
var searchReplaceRegex = regexp.MustCompile(`(?s)<<<{3,}\s*(?:SEARCH|ORIGINAL)?\s*\r?\n(.*?)\r?\n={3,}\s*\r?\n(.*?)\r?\n>{3,}\s*(?:REPLACE|MODIFIED)?`)

// ParseSearchReplaceBlocks extracts all search/replace blocks from generated text
func ParseSearchReplaceBlocks(generatedText string) []SearchReplaceBlock {
	matches := searchReplaceRegex.FindAllStringSubmatch(generatedText, -1)
	if len(matches) == 0 {
		return nil
	}

	var blocks []SearchReplaceBlock
	for _, match := range matches {
		if len(match) >= 3 {
			blocks = append(blocks, SearchReplaceBlock{
				Search:  match[1],
				Replace: match[2],
			})
		}
	}
	return blocks
}

// ParseUnifiedDiffBlocks converts git unified diff hunks (@@ ... @@) into SearchReplaceBlocks
func ParseUnifiedDiffBlocks(generatedText string) []SearchReplaceBlock {
	lines := strings.Split(generatedText, "\n")
	var blocks []SearchReplaceBlock
	var inHunk bool
	var searchLines, replaceLines []string

	flushHunk := func() {
		if inHunk && (len(searchLines) > 0 || len(replaceLines) > 0) {
			s := strings.Join(searchLines, "\n")
			r := strings.Join(replaceLines, "\n")
			if strings.TrimSpace(s) != "" || strings.TrimSpace(r) != "" {
				blocks = append(blocks, SearchReplaceBlock{
					Search:  s,
					Replace: r,
				})
			}
		}
		searchLines = nil
		replaceLines = nil
		inHunk = false
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "@@") {
			flushHunk()
			inHunk = true
			continue
		}
		if !inHunk {
			continue
		}
		if strings.HasPrefix(line, "diff --git") || strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
			flushHunk()
			continue
		}

		if strings.HasPrefix(line, "-") {
			searchLines = append(searchLines, strings.TrimPrefix(line, "-"))
		} else if strings.HasPrefix(line, "+") {
			replaceLines = append(replaceLines, strings.TrimPrefix(line, "+"))
		} else if strings.HasPrefix(line, " ") {
			content := strings.TrimPrefix(line, " ")
			searchLines = append(searchLines, content)
			replaceLines = append(replaceLines, content)
		} else if line == "" {
			searchLines = append(searchLines, "")
			replaceLines = append(replaceLines, "")
		} else {
			// Some LLMs omit the leading space on context lines
			searchLines = append(searchLines, line)
			replaceLines = append(replaceLines, line)
		}
	}
	flushHunk()
	return blocks
}

// ApplyPatchOrFullCode applies surgical search-and-replace blocks if present,
// or falls back to using generatedText as the complete file content.
// It automatically resolves missing/unused imports with goimports and formats the final Go code.
func ApplyPatchOrFullCode(originalContent []byte, generatedText string) ([]byte, bool, error) {
	return ApplyPatchOrFullCodeForFile("", originalContent, generatedText)
}

// ApplyPatchOrFullCodeForFile applies surgical search-and-replace blocks and resolves imports
// considering the specific target file path (useful for resolving package-local imports).
func ApplyPatchOrFullCodeForFile(filename string, originalContent []byte, generatedText string) ([]byte, bool, error) {
	cleanGenerated := strings.TrimSpace(generatedText)
	// Strip outer markdown fences if present (```go, ```diff, ```text, or just ```)
	if strings.HasPrefix(cleanGenerated, "```") {
		if newlineIdx := strings.Index(cleanGenerated, "\n"); newlineIdx != -1 {
			cleanGenerated = cleanGenerated[newlineIdx+1:]
		} else {
			cleanGenerated = strings.TrimPrefix(cleanGenerated, "```")
		}
	}
	if lastFenceIdx := strings.LastIndex(cleanGenerated, "```"); lastFenceIdx != -1 {
		cleanGenerated = cleanGenerated[:lastFenceIdx]
	}
	cleanGenerated = strings.TrimSpace(cleanGenerated)

	blocks := ParseSearchReplaceBlocks(cleanGenerated)
	if len(blocks) == 0 {
		blocks = ParseUnifiedDiffBlocks(cleanGenerated)
	}

	cleanPreambleBeforePackage := func(src string) string {
		if pkgIdx := strings.Index(src, "package "); pkgIdx != -1 {
			prefix := src[:pkgIdx]
			lines := strings.Split(prefix, "\n")
			cleanPrefix := true
			for _, line := range lines {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, "/*") && !strings.HasPrefix(trimmed, "*") {
					cleanPrefix = false
					break
				}
			}
			if !cleanPrefix {
				return strings.TrimSpace(src[pkgIdx:])
			}
		}
		return src
	}

	var finalBytes []byte
	isSurgical := false

	if len(blocks) > 0 && len(originalContent) > 0 {
		currentText := string(originalContent)
		appliedCount := 0

		for _, block := range blocks {
			newText, ok := replaceBlock(currentText, block.Search, block.Replace)
			if ok {
				currentText = newText
				appliedCount++
			}
		}

		if appliedCount > 0 {
			finalBytes = []byte(currentText)
			isSurgical = true
		} else if strings.Contains(cleanGenerated, "package ") {
			// If surgical blocks failed but cleanGenerated is a complete Go file, use full content
			finalBytes = []byte(cleanPreambleBeforePackage(cleanGenerated))
		} else {
			// Do not corrupt original file if search blocks failed to match
			return originalContent, false, fmt.Errorf("surgical patch failed: none of the %d search blocks matched the target content", len(blocks))
		}
	} else if len(originalContent) > 0 && !strings.Contains(cleanGenerated, "package ") {
		// Guard against overwriting an entire existing Go file when an SLM outputs only a new
		// top-level declaration snippet (e.g., `func NewJetDuck(...) { ... }`) without SEARCH/REPLACE markers.
		if strings.HasPrefix(cleanGenerated, "func ") || strings.HasPrefix(cleanGenerated, "type ") || strings.HasPrefix(cleanGenerated, "var ") || strings.HasPrefix(cleanGenerated, "const ") || strings.HasPrefix(cleanGenerated, "//") {
			finalBytes = []byte(strings.TrimRight(string(originalContent), "\n") + "\n\n" + cleanGenerated + "\n")
			isSurgical = true
		} else {
			return originalContent, false, fmt.Errorf("refusing to overwrite existing file with partial snippet missing 'package' declaration")
		}
	} else {
		// If not surgical, clean any non-comment diff headers or conversational preamble before 'package '
		finalBytes = []byte(cleanPreambleBeforePackage(cleanGenerated))
	}

	// 1. Resolve imports automatically and format canonically with goimports
	imported, err := imports.Process(filename, finalBytes, &imports.Options{
		Comments:   true,
		TabIndent:  true,
		TabWidth:   8,
		FormatOnly: false,
	})
	if err == nil {
		return imported, isSurgical, nil
	}

	// 2. Fallback to standard go/format.Source if goimports fails (e.g. syntax error in generated code)
	formatted, fmtErr := format.Source(finalBytes)
	if fmtErr == nil {
		return formatted, isSurgical, nil
	}

	// AST safety guard: if a surgical patch corrupted a previously valid Go file
	// (e.g., stray '>>>>>>> REPLACE' marker or unbalanced braces), reject the patch
	// and preserve the original valid content instead of poisoning subsequent rounds.
	if isSurgical && len(originalContent) > 0 {
		if _, origErr := format.Source(originalContent); origErr == nil {
			return originalContent, false, fmt.Errorf("surgical patch produced invalid Go syntax (reverted to preserve valid file): %w", fmtErr)
		}
	}

	// If formatting fails, return unformatted code so compiler diagnostics can pinpoint errors
	return finalBytes, isSurgical, fmt.Errorf("goimports warning: %v (gofmt: %v)", err, fmtErr)
}

// replaceBlock attempts to replace searchTarget with replaceText in content.
// It uses a tiered matching strategy:
// 1. Exact string match
// 2. Normalized line endings (\r\n -> \n)
// 3. Line-by-line trimmed whitespace matching (tolerating tab vs space and indentation mismatches)
func replaceBlock(content, searchTarget, replaceText string) (string, bool) {
	if searchTarget == "" {
		return content, false
	}

	// Tier 1: Exact match
	if strings.Contains(content, searchTarget) {
		return strings.Replace(content, searchTarget, replaceText, 1), true
	}

	// Tier 2: Normalized line endings
	normContent := strings.ReplaceAll(content, "\r\n", "\n")
	normSearch := strings.ReplaceAll(searchTarget, "\r\n", "\n")
	normReplace := strings.ReplaceAll(replaceText, "\r\n", "\n")

	if strings.Contains(normContent, normSearch) {
		return strings.Replace(normContent, normSearch, normReplace, 1), true
	}

	// Tier 3: Line-by-line whitespace-trimmed matching
	contentLines := strings.Split(normContent, "\n")
	searchLines := strings.Split(normSearch, "\n")

	// Trim leading and trailing empty lines from search block
	for len(searchLines) > 0 && strings.TrimSpace(searchLines[0]) == "" {
		searchLines = searchLines[1:]
	}
	for len(searchLines) > 0 && strings.TrimSpace(searchLines[len(searchLines)-1]) == "" {
		searchLines = searchLines[:len(searchLines)-1]
	}

	if len(searchLines) == 0 {
		return content, false
	}

	numSearchLines := len(searchLines)
	var matches []int

	for i := 0; i <= len(contentLines)-numSearchLines; i++ {
		matched := true
		for j := 0; j < numSearchLines; j++ {
			if normalizeLine(contentLines[i+j]) != normalizeLine(searchLines[j]) {
				matched = false
				break
			}
		}
		if matched {
			matches = append(matches, i)
		}
	}

	if len(matches) == 1 || (len(matches) > 1 && numSearchLines >= 2) {
		chosenIdx := matches[0]
		replaceLines := strings.Split(normReplace, "\n")
		var resultLines []string
		resultLines = append(resultLines, contentLines[:chosenIdx]...)
		resultLines = append(resultLines, replaceLines...)
		resultLines = append(resultLines, contentLines[chosenIdx+numSearchLines:]...)
		return strings.Join(resultLines, "\n"), true
	}

	return content, false
}

// normalizeLine collapses all consecutive whitespace and trims ends
func normalizeLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Helper to normalize byte slices for comparison
func EqualCode(a, b []byte) bool {
	return bytes.Equal(bytes.TrimSpace(a), bytes.TrimSpace(b))
}
