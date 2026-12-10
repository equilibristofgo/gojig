package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ConventionProposal represents a competing coding pattern discovered from
// Go AST + Git adoption history ("Git proposes, the human decides").
type ConventionProposal struct {
	ID                string           `json:"id"`
	Title             string           `json:"title"`
	ModernPattern     string           `json:"modern_pattern"`
	LegacyPattern     string           `json:"legacy_pattern"`
	ModernCount       int              `json:"modern_count"`
	LegacyCount       int              `json:"legacy_count"`
	RecentModernRatio float64          `json:"recent_modern_ratio"`
	OlderModernRatio  float64          `json:"older_modern_ratio"`
	Trend             string           `json:"trend"` // "adopting_modern", "stable_modern", "mixed"
	Confidence        float64          `json:"confidence"`
	CanonicalExample  string           `json:"canonical_example,omitempty"`
	LegacyFiles       []string         `json:"legacy_files,omitempty"`
	SuggestedRule     StyleRuleRequest `json:"suggested_rule"`
}

// ConventionMiningReport is the full output of MineConventions.
type ConventionMiningReport struct {
	WorkspaceDir   string               `json:"workspace_dir"`
	FilesScanned   int                  `json:"files_scanned"`
	GitHistoryUsed bool                 `json:"git_history_used"`
	Proposals      []ConventionProposal `json:"proposals"`
}

type patternFileStats struct {
	relFile    string
	createdAt  int64
	modernHits int
	legacyHits int
}

// MineConventions scans Go files in workspaceDir via go/parser and combines
// AST pattern counts with Git file creation history to detect competing patterns
// where the codebase is migrating toward a modern convention.
func MineConventions(ctx context.Context, workspaceDir string) (*ConventionMiningReport, error) {
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return nil, err
	}

	fileCreationTimes := loadGitFileCreationTimes(ctx, absRoot)
	gitUsed := len(fileCreationTimes) > 0

	byPattern := map[string][]patternFileStats{
		"any_vs_interface":     nil,
		"error_wrapping":       nil,
		"http_request_context": nil,
		"structured_logging":   nil,
		"errors_is_vs_eq":      nil,
	}

	// Track which structured logging library (if any) the repo uses
	structuredLogLibCounts := map[string]int{}

	filesScanned := 0
	err = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".clef" || name == "vendor" || name == "node_modules" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		filesScanned++

		createdAt := fileCreationTimes[relSlash]
		if createdAt == 0 {
			if info, statErr := d.Info(); statErr == nil {
				createdAt = info.ModTime().Unix()
			}
		}

		counts := inspectFileConventions(f, structuredLogLibCounts)
		for patID, pair := range counts {
			if pair[0] > 0 || pair[1] > 0 {
				byPattern[patID] = append(byPattern[patID], patternFileStats{
					relFile:    relSlash,
					createdAt:  createdAt,
					modernHits: pair[0],
					legacyHits: pair[1],
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk workspace: %w", err)
	}

	preferredLogger := pickTopKey(structuredLogLibCounts)
	if preferredLogger == "" {
		preferredLogger = "log/slog"
	}

	var proposals []ConventionProposal
	for _, spec := range buildConventionSpecs(preferredLogger) {
		stats := byPattern[spec.id]
		if len(stats) == 0 {
			continue
		}
		if prop, ok := evaluateConvention(spec, stats); ok {
			proposals = append(proposals, prop)
		}
	}

	sort.Slice(proposals, func(i, j int) bool {
		if proposals[i].Confidence != proposals[j].Confidence {
			return proposals[i].Confidence > proposals[j].Confidence
		}
		return proposals[i].ID < proposals[j].ID
	})

	return &ConventionMiningReport{
		WorkspaceDir:   absRoot,
		FilesScanned:   filesScanned,
		GitHistoryUsed: gitUsed,
		Proposals:      proposals,
	}, nil
}

// ApplyConventionProposals codifies human-approved proposals into .clef/*.go rules
// and optionally snapshots existing legacy violations into .clef/baseline.json.
func ApplyConventionProposals(ctx context.Context, workspaceDir string, report *ConventionMiningReport, approvedIDs []string, createBaseline bool) (string, error) {
	if report == nil {
		return "", fmt.Errorf("nil convention report")
	}
	want := make(map[string]bool, len(approvedIDs))
	for _, id := range approvedIDs {
		want[strings.TrimSpace(id)] = true
	}

	var applied []string
	for _, p := range report.Proposals {
		if len(want) > 0 && !want[p.ID] {
			continue
		}
		msg, err := AddStyleRule(workspaceDir, p.SuggestedRule)
		if err != nil {
			return "", fmt.Errorf("apply proposal %s: %w", p.ID, err)
		}
		applied = append(applied, fmt.Sprintf("%s: %s", p.ID, msg))
	}

	if len(applied) == 0 {
		return "No matching proposals applied.", nil
	}

	if createBaseline {
		count, baseMsg, err := SnapshotBaseline(ctx, workspaceDir)
		if err != nil {
			return strings.Join(applied, "\n"), fmt.Errorf("rules applied, but baseline snapshot failed: %w", err)
		}
		applied = append(applied, fmt.Sprintf("baseline (%d entries): %s", count, baseMsg))
	}

	return strings.Join(applied, "\n"), nil
}

// FormatConventionReportJSON renders a ConventionMiningReport as indented JSON.
func FormatConventionReportJSON(report *ConventionMiningReport) (string, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

type conventionSpec struct {
	id            string
	title         string
	modernLabel   string
	legacyLabel   string
	suggestedRule StyleRuleRequest
}

func buildConventionSpecs(preferredLogger string) []conventionSpec {
	return []conventionSpec{
		{
			id:          "any_vs_interface",
			title:       "Prefer `any` over `interface{}`",
			modernLabel: "any",
			legacyLabel: "interface{}",
			suggestedRule: StyleRuleRequest{
				RuleguardName:    "preferAnyOverEmptyInterface",
				RuleguardPattern: `interface{}`,
				RuleguardMessage: "prefer 'any' instead of 'interface{}'",
				RuleguardFile:    "mined_conventions.go",
			},
		},
		{
			id:          "error_wrapping",
			title:       "Wrap errors with `%w` in `fmt.Errorf`",
			modernLabel: "fmt.Errorf(... %w ...)",
			legacyLabel: "fmt.Errorf(... %v/%s ...)",
			suggestedRule: StyleRuleRequest{
				Linter:           "errorlint",
				RuleguardName:    "preferErrorfWrap",
				RuleguardPattern: `fmt.Errorf($msg, $*_, $err)`,
				RuleguardWhere:   `m["err"].Type.Implements("error") && !m["msg"].Text.Matches("%w")`,
				RuleguardMessage: "wrap errors with %w in fmt.Errorf so errors.Is/As work",
				RuleguardFile:    "mined_conventions.go",
			},
		},
		{
			id:          "http_request_context",
			title:       "Propagate context via `http.NewRequestWithContext`",
			modernLabel: "http.NewRequestWithContext",
			legacyLabel: "http.NewRequest",
			suggestedRule: StyleRuleRequest{
				Linter:           "noctx",
				RuleguardName:    "requireHTTPRequestContext",
				RuleguardPattern: `http.NewRequest($m, $u, $b)`,
				RuleguardWhere:   `!m.File().Name.Matches("_test.go$")`,
				RuleguardMessage: "use http.NewRequestWithContext instead of http.NewRequest",
				RuleguardFile:    "mined_conventions.go",
			},
		},
		{
			id:          "structured_logging",
			title:       fmt.Sprintf("Prefer structured logging (%s) over stdlib `log.Print*`", preferredLogger),
			modernLabel: preferredLogger,
			legacyLabel: "log.Printf / log.Println",
			suggestedRule: StyleRuleRequest{
				RuleguardName:    "preferStructuredLogging",
				RuleguardPattern: `log.$fn($*_)`,
				RuleguardWhere:   `m["fn"].Text.Matches("^(Print|Printf|Println)$") && !m.File().Name.Matches("_test.go$")`,
				RuleguardMessage: fmt.Sprintf("use %s instead of stdlib log.Print*", preferredLogger),
				RuleguardFile:    "mined_conventions.go",
			},
		},
		{
			id:          "errors_is_vs_eq",
			title:       "Use `errors.Is` instead of direct sentinel `err ==` comparison",
			modernLabel: "errors.Is(err, target)",
			legacyLabel: "err == ErrSentinel",
			suggestedRule: StyleRuleRequest{
				Linter:           "errorlint",
				RuleguardName:    "preferErrorsIs",
				RuleguardPattern: `$err == $target`,
				RuleguardWhere:   `m["err"].Type.Implements("error") && m["target"].Text != "nil" && m["target"].Type.Implements("error")`,
				RuleguardMessage: "use errors.Is(err, target) instead of direct == comparison",
				RuleguardFile:    "mined_conventions.go",
			},
		},
	}
}

// inspectFileConventions counts [modern, legacy] occurrences per pattern in a single Go file.
func inspectFileConventions(f *ast.File, structuredLogLibCounts map[string]int) map[string][2]int {
	counts := map[string][2]int{}
	add := func(id string, modern, legacy int) {
		cur := counts[id]
		cur[0] += modern
		cur[1] += legacy
		counts[id] = cur
	}

	// Track imported packages by local alias
	imports := map[string]string{}
	for _, imp := range f.Imports {
		pkgPath := strings.Trim(imp.Path.Value, `"`)
		alias := filepath.Base(pkgPath)
		if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
			alias = imp.Name.Name
		}
		imports[alias] = pkgPath
		switch {
		case pkgPath == "log/slog":
			structuredLogLibCounts["log/slog"]++
		case strings.Contains(pkgPath, "logr"):
			structuredLogLibCounts[pkgPath]++
		case strings.Contains(pkgPath, "uber.org/zap"):
			structuredLogLibCounts["go.uber.org/zap"]++
		case strings.Contains(pkgPath, "rs/zerolog"):
			structuredLogLibCounts["github.com/rs/zerolog"]++
		}
	}

	ast.Inspect(f, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.InterfaceType:
			if node.Methods != nil && len(node.Methods.List) == 0 {
				add("any_vs_interface", 0, 1)
			}
		case *ast.Ident:
			if node.Name == "any" {
				add("any_vs_interface", 1, 0)
			}
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkgPath := imports[pkgIdent.Name]
			fnName := sel.Sel.Name

			switch {
			case pkgPath == "fmt" && fnName == "Errorf" && len(node.Args) >= 2:
				if lit, ok := node.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if strings.Contains(lit.Value, "%w") {
						add("error_wrapping", 1, 0)
					} else if strings.Contains(lit.Value, "%v") || strings.Contains(lit.Value, "%s") {
						add("error_wrapping", 0, 1)
					}
				}
			case pkgPath == "net/http" && fnName == "NewRequestWithContext":
				add("http_request_context", 1, 0)
			case pkgPath == "net/http" && fnName == "NewRequest":
				add("http_request_context", 0, 1)
			case pkgPath == "log" && (fnName == "Print" || fnName == "Printf" || fnName == "Println"):
				add("structured_logging", 0, 1)
			case (pkgPath == "log/slog" || strings.Contains(pkgPath, "logr") || strings.Contains(pkgPath, "zap") || strings.Contains(pkgPath, "zerolog")) &&
				(fnName == "Info" || fnName == "Infof" || fnName == "Error" || fnName == "Errorf" || fnName == "Warn" || fnName == "Warnf" || fnName == "Debug" || fnName == "Debugf"):
				add("structured_logging", 1, 0)
			case pkgPath == "errors" && fnName == "Is":
				add("errors_is_vs_eq", 1, 0)
			}
		case *ast.BinaryExpr:
			if node.Op == token.EQL || node.Op == token.NEQ {
				if isErrIdent(node.X) && isSentinelErrExpr(node.Y) {
					add("errors_is_vs_eq", 0, 1)
				} else if isErrIdent(node.Y) && isSentinelErrExpr(node.X) {
					add("errors_is_vs_eq", 0, 1)
				}
			}
		}
		return true
	})

	return counts
}

func isErrIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	lower := strings.ToLower(id.Name)
	return lower == "err" || strings.HasSuffix(lower, "err")
}

func isSentinelErrExpr(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name != "nil" && (strings.HasPrefix(t.Name, "Err") || strings.HasPrefix(t.Name, "err"))
	case *ast.SelectorExpr:
		return strings.HasPrefix(t.Sel.Name, "Err")
	default:
		return false
	}
}

func evaluateConvention(spec conventionSpec, stats []patternFileStats) (ConventionProposal, bool) {
	var totalModern, totalLegacy int
	var legacyFiles []string
	var bestExample string
	bestExampleHits := 0

	for _, st := range stats {
		totalModern += st.modernHits
		totalLegacy += st.legacyHits
		if st.legacyHits > 0 {
			legacyFiles = append(legacyFiles, st.relFile)
		}
		// Pick canonical example: a file that uses the modern pattern cleanly with 0 legacy hits
		if st.modernHits > 0 && st.legacyHits == 0 && st.modernHits > bestExampleHits {
			bestExampleHits = st.modernHits
			bestExample = st.relFile
		}
	}

	// Only propose when BOTH competing patterns exist (real migration/inconsistency)
	// OR when modern is clearly established with at least 1 legacy holdout.
	if totalModern == 0 || totalLegacy == 0 {
		return ConventionProposal{}, false
	}

	// Sort files chronologically to compute temporal adoption curve (older half vs recent half)
	sorted := append([]patternFileStats(nil), stats...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].createdAt != sorted[j].createdAt {
			return sorted[i].createdAt < sorted[j].createdAt
		}
		return sorted[i].relFile < sorted[j].relFile
	})

	mid := len(sorted) / 2
	if mid == 0 {
		mid = 1
	}
	olderMod, olderLeg := sumHits(sorted[:mid])
	recentMod, recentLeg := sumHits(sorted[mid:])

	olderRatio := ratio(olderMod, olderMod+olderLeg)
	recentRatio := ratio(recentMod, recentMod+recentLeg)
	overallRatio := ratio(totalModern, totalModern+totalLegacy)

	trend := "mixed"
	confidence := 0.50 + 0.30*overallRatio
	if recentRatio > olderRatio+0.05 {
		trend = "adopting_modern"
		confidence = 0.65 + 0.30*recentRatio
	} else if overallRatio >= 0.60 {
		trend = "stable_modern"
		confidence = 0.60 + 0.30*overallRatio
	}
	if confidence > 0.98 {
		confidence = 0.98
	}

	sort.Strings(legacyFiles)
	if len(legacyFiles) > 10 {
		legacyFiles = legacyFiles[:10]
	}

	rule := spec.suggestedRule
	rule.CanonicalExample = bestExample

	return ConventionProposal{
		ID:                spec.id,
		Title:             spec.title,
		ModernPattern:     spec.modernLabel,
		LegacyPattern:     spec.legacyLabel,
		ModernCount:       totalModern,
		LegacyCount:       totalLegacy,
		RecentModernRatio: round2(recentRatio),
		OlderModernRatio:  round2(olderRatio),
		Trend:             trend,
		Confidence:        round2(confidence),
		CanonicalExample:  bestExample,
		LegacyFiles:       legacyFiles,
		SuggestedRule:     rule,
	}, true
}

func sumHits(items []patternFileStats) (modern, legacy int) {
	for _, it := range items {
		modern += it.modernHits
		legacy += it.legacyHits
	}
	return modern, legacy
}

func ratio(num, den int) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

func pickTopKey(m map[string]int) string {
	best := ""
	bestN := 0
	for k, v := range m {
		if v > bestN || (v == bestN && k < best) {
			best = k
			bestN = v
		}
	}
	return best
}

// loadGitFileCreationTimes runs a single fast git log pass to map each Go file's
// relative path to its Unix creation timestamp. Returns an empty map if not a Git repo.
func loadGitFileCreationTimes(ctx context.Context, repoDir string) map[string]int64 {
	res := make(map[string]int64)
	cmdCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "git", "log", "--diff-filter=A", "--format=COMMIT:%at", "--name-only", "--", "*.go")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return res
	}

	var curTS int64
	for _, raw := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "COMMIT:") {
			ts, _ := strconv.ParseInt(strings.TrimPrefix(line, "COMMIT:"), 10, 64)
			curTS = ts
			continue
		}
		if curTS > 0 && strings.HasSuffix(line, ".go") {
			p := filepath.ToSlash(line)
			// git log outputs newest first; keep the oldest timestamp (true creation time)
			if existing, ok := res[p]; !ok || curTS < existing {
				res[p] = curTS
			}
		}
	}
	return res
}
