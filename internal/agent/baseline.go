package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const baselineRelPath = ".clef/baseline.json"

// LintDiagnostic represents a single parsed diagnostic from golangci-lint or ruleguard.
type LintDiagnostic struct {
	File        string `json:"file"`
	Line        int    `json:"line,omitempty"`
	Col         int    `json:"col,omitempty"`
	Rule        string `json:"rule"`
	Message     string `json:"message"`
	Fingerprint string `json:"fingerprint"`
	Raw         string `json:"-"`
}

// BaselineEntry is a single frozen legacy violation in .clef/baseline.json.
type BaselineEntry struct {
	File        string `json:"file"`
	Rule        string `json:"rule"`
	Fingerprint string `json:"fingerprint"`
	Message     string `json:"message,omitempty"`
}

// LintBaseline is the persisted format of .clef/baseline.json.
type LintBaseline struct {
	Version     int             `json:"version"`
	GeneratedAt time.Time       `json:"generated_at"`
	Entries     []BaselineEntry `json:"entries"`
}

// Matches standard Go tool diagnostic format: path/to/file.go:12:5: message (linter)
var (
	diagLineRe     = regexp.MustCompile(`^([^:\s][^:]*\.go):(\d+)(?::(\d+))?:\s*(.+)$`)
	trailingRuleRe = regexp.MustCompile(`\(([a-zA-Z0-9_./:-]+)\)\s*$`)
	ruleguardTagRe = regexp.MustCompile(`^([a-zA-Z0-9_]+):\s*(.+)$`)
)

// HasBaseline returns true when .clef/baseline.json exists in workspaceDir.
func HasBaseline(workspaceDir string) bool {
	_, err := os.Stat(filepath.Join(workspaceDir, baselineRelPath))
	return err == nil
}

// LoadBaseline loads .clef/baseline.json from workspaceDir.
func LoadBaseline(workspaceDir string) (*LintBaseline, error) {
	p := filepath.Join(workspaceDir, baselineRelPath)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var b LintBaseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse %s: %w", baselineRelPath, err)
	}
	return &b, nil
}

// SaveBaseline writes .clef/baseline.json deterministically sorted.
func SaveBaseline(workspaceDir string, b *LintBaseline) error {
	if b.Version == 0 {
		b.Version = 1
	}
	sort.Slice(b.Entries, func(i, j int) bool {
		if b.Entries[i].File != b.Entries[j].File {
			return b.Entries[i].File < b.Entries[j].File
		}
		if b.Entries[i].Rule != b.Entries[j].Rule {
			return b.Entries[i].Rule < b.Entries[j].Rule
		}
		return b.Entries[i].Fingerprint < b.Entries[j].Fingerprint
	})

	clefDir := filepath.Join(workspaceDir, ".clef")
	if err := os.MkdirAll(clefDir, 0o755); err != nil {
		return fmt.Errorf("create .clef dir: %w", err)
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal baseline: %w", err)
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(workspaceDir, baselineRelPath), data, 0o644)
}

// SnapshotBaseline runs golangci-lint and ruleguard across the workspace and
// snapshots all current violations into .clef/baseline.json so legacy debt
// does not block pipelines while any new violation is blocked.
func SnapshotBaseline(ctx context.Context, workspaceDir string) (int, string, error) {
	diags := collectRawLintDiagnostics(ctx, workspaceDir, nil)
	entries := make([]BaselineEntry, 0, len(diags))
	for _, d := range diags {
		entries = append(entries, BaselineEntry{
			File:        d.File,
			Rule:        d.Rule,
			Fingerprint: d.Fingerprint,
			Message:     d.Message,
		})
	}
	b := &LintBaseline{
		Version:     1,
		GeneratedAt: time.Now().UTC(),
		Entries:     entries,
	}
	if err := SaveBaseline(workspaceDir, b); err != nil {
		return 0, "", err
	}
	summary := fmt.Sprintf("Snapshotted %d existing lint/ruleguard violation(s) into %s. Existing debt is frozen; new violations will be blocked and resolved entries will shrink automatically.", len(entries), baselineRelPath)
	return len(entries), summary, nil
}

// FilterAndShrinkBaseline filters current diagnostics against .clef/baseline.json.
// Any violation not present in the baseline is returned in newViolations.
// Any baseline entry within checkedPatterns that no longer appears in current
// is automatically removed from .clef/baseline.json (shrinking baseline).
func FilterAndShrinkBaseline(workspaceDir string, current []LintDiagnostic, checkedPatterns []string) ([]LintDiagnostic, int, error) {
	b, err := LoadBaseline(workspaceDir)
	if err != nil {
		return current, 0, err
	}

	// Build multiset of baseline entries keyed by (file, rule, fingerprint)
	type key struct {
		file, rule, fp string
	}
	baselineCounts := make(map[key]int, len(b.Entries))
	for _, e := range b.Entries {
		baselineCounts[key{e.File, e.Rule, e.Fingerprint}]++
	}

	// Match current diagnostics against baseline multiset
	matchedCounts := make(map[key]int)
	var newViolations []LintDiagnostic
	for _, d := range current {
		k := key{d.File, d.Rule, d.Fingerprint}
		if matchedCounts[k] < baselineCounts[k] {
			matchedCounts[k]++
		} else {
			newViolations = append(newViolations, d)
		}
	}

	// Shrink: keep entries outside checkedPatterns, and for entries inside checkedPatterns
	// keep at most matchedCounts[k] occurrences.
	keptCounts := make(map[key]int)
	keptEntries := make([]BaselineEntry, 0, len(b.Entries))
	shrunk := 0
	for _, e := range b.Entries {
		if !fileInCheckedPatterns(e.File, checkedPatterns) {
			keptEntries = append(keptEntries, e)
			continue
		}
		k := key{e.File, e.Rule, e.Fingerprint}
		if keptCounts[k] < matchedCounts[k] {
			keptCounts[k]++
			keptEntries = append(keptEntries, e)
		} else {
			shrunk++
		}
	}

	if shrunk > 0 {
		b.Entries = keptEntries
		b.GeneratedAt = time.Now().UTC()
		if err := SaveBaseline(workspaceDir, b); err != nil {
			return newViolations, 0, err
		}
	}

	return newViolations, shrunk, nil
}

// ShrinkBaseline removes resolved baseline entries within checkedPatterns.
func ShrinkBaseline(workspaceDir string, current []LintDiagnostic, checkedPatterns []string) (int, error) {
	_, shrunk, err := FilterAndShrinkBaseline(workspaceDir, current, checkedPatterns)
	return shrunk, err
}

func fileInCheckedPatterns(relFile string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	relDir := filepath.ToSlash(filepath.Dir(filepath.Clean(relFile)))
	for _, pat := range patterns {
		p := strings.TrimSpace(pat)
		if p == "./..." || p == "..." {
			return true
		}
		if strings.HasSuffix(p, "/...") {
			prefix := strings.TrimPrefix(strings.TrimSuffix(p, "/..."), "./")
			if prefix == "" || prefix == "." || relDir == prefix || strings.HasPrefix(relDir, prefix+"/") {
				return true
			}
			continue
		}
		normPat := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./")
		if normPat == "." && relDir == "." {
			return true
		}
		if normPat == relDir {
			return true
		}
	}
	return false
}

// parseLintDiagnostics parses raw stdout/stderr lines from golangci-lint and ruleguard.
func parseLintDiagnostics(workspaceDir string, lines []string) []LintDiagnostic {
	absRoot, _ := filepath.Abs(workspaceDir)
	fileLinesCache := make(map[string][]string)
	fileFuncsCache := make(map[string][]funcSpan)

	var diags []LintDiagnostic
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		// Skip summary/noise lines that aren't diagnostics
		if strings.HasPrefix(trimmed, "level=") || strings.HasPrefix(trimmed, "0 issues.") {
			continue
		}
		m := diagLineRe.FindStringSubmatch(trimmed)
		if m == nil {
			// Preserve unparsed error lines (e.g. config errors) so they are never silently swallowed
			if strings.Contains(strings.ToLower(trimmed), "error") || strings.Contains(trimmed, "cannot") {
				diags = append(diags, LintDiagnostic{
					File:        "",
					Rule:        "tool-error",
					Message:     trimmed,
					Fingerprint: shortHash("tool-error|" + trimmed),
					Raw:         trimmed,
				})
			}
			continue
		}

		filePart := m[1]
		lineNum, _ := strconv.Atoi(m[2])
		colNum, _ := strconv.Atoi(m[3])
		msgPart := strings.TrimSpace(m[4])

		relFile := normalizeRelGoPath(absRoot, filePart)
		rule, cleanMsg := extractRuleAndMessage(msgPart)
		fp := computeDiagnosticFingerprint(absRoot, relFile, lineNum, rule, cleanMsg, fileLinesCache, fileFuncsCache)

		diags = append(diags, LintDiagnostic{
			File:        relFile,
			Line:        lineNum,
			Col:         colNum,
			Rule:        rule,
			Message:     cleanMsg,
			Fingerprint: fp,
			Raw:         trimmed,
		})
	}
	return diags
}

func formatLintDiagnostics(diags []LintDiagnostic) string {
	var out []string
	for _, d := range diags {
		if d.Raw != "" {
			out = append(out, d.Raw)
		} else if d.File != "" {
			out = append(out, fmt.Sprintf("%s:%d: %s (%s)", d.File, d.Line, d.Message, d.Rule))
		} else {
			out = append(out, d.Message)
		}
	}
	return strings.Join(out, "\n")
}

func normalizeRelGoPath(absRoot, filePart string) string {
	clean := filepath.Clean(filePart)
	if filepath.IsAbs(clean) && absRoot != "" {
		if rel, err := filepath.Rel(absRoot, clean); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	rel := filepath.ToSlash(strings.TrimPrefix(clean, "./"))
	// golangci-lint v2 may prefix paths with the workspace directory basename when run
	// outside a parent git root (e.g. "myrepo/notifier.go" instead of "notifier.go").
	if absRoot != "" {
		if _, err := os.Stat(filepath.Join(absRoot, filepath.FromSlash(rel))); os.IsNotExist(err) {
			prefix := filepath.Base(absRoot) + "/"
			if strings.HasPrefix(rel, prefix) {
				trimmed := strings.TrimPrefix(rel, prefix)
				if _, err2 := os.Stat(filepath.Join(absRoot, filepath.FromSlash(trimmed))); err2 == nil {
					return trimmed
				}
			}
		}
	}
	return rel
}

func extractRuleAndMessage(msg string) (string, string) {
	if m := trailingRuleRe.FindStringSubmatch(msg); m != nil {
		rule := m[1]
		clean := strings.TrimSpace(msg[:len(msg)-len(m[0])])
		// If gocritic wraps ruleguard ("ruleguard: ..."), keep specific rule tag if present
		if rule == "gocritic" && strings.HasPrefix(clean, "ruleguard:") {
			return "ruleguard", clean
		}
		return rule, clean
	}
	if m := ruleguardTagRe.FindStringSubmatch(msg); m != nil {
		return "ruleguard:" + m[1], strings.TrimSpace(m[2])
	}
	return "lint", msg
}

type funcSpan struct {
	name      string
	startLine int
	endLine   int
}

func computeDiagnosticFingerprint(
	absRoot, relFile string,
	lineNum int,
	rule, cleanMsg string,
	linesCache map[string][]string,
	funcsCache map[string][]funcSpan,
) string {
	fullPath := filepath.Join(absRoot, filepath.FromSlash(relFile))
	srcLines, ok := linesCache[fullPath]
	if !ok {
		if data, err := os.ReadFile(fullPath); err == nil {
			srcLines = strings.Split(string(data), "\n")
		}
		linesCache[fullPath] = srcLines
	}

	var codeSnippet string
	if lineNum > 0 && lineNum <= len(srcLines) {
		codeSnippet = normalizeSpaces(srcLines[lineNum-1])
	}

	enclosing := ""
	if lineNum > 0 {
		spans, ok := funcsCache[fullPath]
		if !ok {
			spans = extractFuncSpans(fullPath)
			funcsCache[fullPath] = spans
		}
		for _, sp := range spans {
			if lineNum >= sp.startLine && lineNum <= sp.endLine {
				enclosing = sp.name
				break
			}
		}
	}

	if codeSnippet != "" {
		return shortHash(relFile + "|" + rule + "|" + enclosing + "|" + codeSnippet)
	}
	return shortHash(relFile + "|" + rule + "|" + normalizeSpaces(cleanMsg))
}

func extractFuncSpans(fullPath string) []funcSpan {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, fullPath, nil, 0)
	if err != nil {
		return nil
	}
	var spans []funcSpan
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := fn.Name.Name
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			name = exprTypeName(fn.Recv.List[0].Type) + "." + name
		}
		spans = append(spans, funcSpan{
			name:      name,
			startLine: fset.Position(fn.Pos()).Line,
			endLine:   fset.Position(fn.End()).Line,
		})
	}
	return spans
}

func exprTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return exprTypeName(t.X)
	case *ast.IndexExpr:
		return exprTypeName(t.X)
	default:
		return ""
	}
}

func normalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}
