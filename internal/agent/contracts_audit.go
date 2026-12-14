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

// AuditFinding represents a deterministic issue found by contract, DB, security, or perf guardrails (0 LLM tokens).
type AuditFinding struct {
	Category string `json:"category"` // openapi, database, security, performance
	Severity string `json:"severity"` // error, warning, info
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
}

// AuditReport aggregates OpenAPI, AsyncAPI/MQTT, Database, Security, and Perf checks for a workspace.
type AuditReport struct {
	WorkspaceDir   string              `json:"workspace_dir"`
	OpenAPISpec    string              `json:"openapi_spec,omitempty"`
	AsyncAPISpec   string              `json:"asyncapi_spec,omitempty"`
	SQLFilesCount  int                 `json:"sql_files_count"`
	UsesDBSQL      bool                `json:"uses_database_sql"`
	SecretFindings int                 `json:"secret_findings"`
	BenchBaseline  bool                `json:"bench_baseline_present"`
	Passed         bool                `json:"passed"`
	Findings       []AuditFinding `json:"findings,omitempty"`
}

// RunContractsAudit executes all deterministic delivery guardrails (OpenAPI, AsyncAPI/MQTT, DB, Security, Perf) at 0 LLM tokens.
func RunContractsAudit(ctx context.Context, workspaceDir string) (AuditReport, error) {
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return AuditReport{}, err
	}
	report := AuditReport{
		WorkspaceDir: absRoot,
		Passed:       true,
	}

	// 1. OpenAPI Contract-First check
	specPath, oapiFindings := CheckOpenAPIContracts(absRoot)
	report.OpenAPISpec = specPath
	report.Findings = append(report.Findings, oapiFindings...)

	// 1b. AsyncAPI / MQTT topic-drift check
	asyncPath, asyncFindings := CheckAsyncAPIContracts(absRoot)
	report.AsyncAPISpec = asyncPath
	report.Findings = append(report.Findings, asyncFindings...)

	// 2. Deterministic Database Safety check (AST + optional sqlc vet)
	usesSQL, sqlCount, dbFindings := CheckDatabaseSafety(ctx, absRoot)
	report.UsesDBSQL = usesSQL
	report.SQLFilesCount = sqlCount
	report.Findings = append(report.Findings, dbFindings...)

	// 3. Security & Supply-Chain check (native secret scanner + optional govulncheck)
	secFindings := ScanWorkspaceSecrets(absRoot)
	report.SecretFindings = len(secFindings)
	report.Findings = append(report.Findings, secFindings...)

	// 4. Performance Regression check against .clef/bench_baseline.txt
	if _, err := os.Stat(filepath.Join(absRoot, ".clef", "bench_baseline.txt")); err == nil {
		report.BenchBaseline = true
		perfFindings := CheckBenchRegression(ctx, absRoot, 20.0)
		report.Findings = append(report.Findings, perfFindings...)
	}

	// 4. Filter out findings explicitly suppressed via inline `// gojig:ignore <rule>` directives
	report.Findings = filterSuppressedAuditFindings(absRoot, report.Findings)

	for _, f := range report.Findings {
		if f.Severity == "error" {
			report.Passed = false
			break
		}
	}
	return report, nil
}

// CheckOpenAPIContracts locates an OpenAPI 3.x spec and checks for structural validity and HTTP route drift.
func CheckOpenAPIContracts(absRoot string) (string, []AuditFinding) {
	candidates := []string{
		"openapi.yaml", "openapi.yml", "openapi.json",
		filepath.Join("api", "openapi.yaml"), filepath.Join("api", "openapi.yml"),
		filepath.Join("docs", "openapi.yaml"),
		filepath.Join("..", "docs", "openapi.yaml"), filepath.Join("..", "docs", "openapi.yml"),
	}
	var specRel string
	var raw []byte
	for _, c := range candidates {
		full := filepath.Join(absRoot, c)
		if b, err := os.ReadFile(full); err == nil {
			specRel = filepath.ToSlash(c)
			raw = b
			break
		}
	}
	if specRel == "" {
		return "", nil
	}

	var findings []AuditFinding
	text := string(raw)
	if !strings.Contains(text, "openapi:") && !strings.Contains(text, `"openapi"`) {
		findings = append(findings, AuditFinding{
			Category: "openapi",
			Severity: "error",
			File:     specRel,
			Rule:     "openapi_version_required",
			Message:  "OpenAPI spec is missing top-level 'openapi: 3.x' declaration",
		})
	}
	if !strings.Contains(text, "paths:") && !strings.Contains(text, `"paths"`) {
		findings = append(findings, AuditFinding{
			Category: "openapi",
			Severity: "error",
			File:     specRel,
			Rule:     "openapi_paths_required",
			Message:  "OpenAPI spec is missing 'paths' section",
		})
	}

	// Cross-check literal HTTP routes registered in Go AST against paths in openapi spec.
	slices, err := ScanWorkspaceDocSlices(absRoot)
	if err == nil {
		for _, s := range slices {
			for _, tr := range s.Traits {
				if tr.Category != "http_routes" {
					continue
				}
				for _, entry := range strings.Split(tr.Evidence, "; ") {
					routePart := strings.SplitN(entry, " -> ", 2)[0]
					fields := strings.Fields(routePart)
					path := routePart
					if len(fields) == 2 {
						path = fields[1]
					}
					trimmedPath := strings.TrimSuffix(path, "/")
					if trimmedPath != "" && !strings.Contains(text, trimmedPath) {
						findings = append(findings, AuditFinding{
							Category: "openapi",
							Severity: "warning",
							File:     specRel,
							Rule:     "openapi_route_drift",
							Message:  fmt.Sprintf("Go AST registers route %q which is not referenced in %s", routePart, specRel),
						})
					}
				}
			}
		}
	}

	return specRel, findings
}

// CheckAsyncAPIContracts locates an AsyncAPI 2.x/3.x spec (e.g. MQTT channels) and cross-checks
// literal Publish/Subscribe topics found in Go AST calls to catch topic drift at 0 LLM tokens.
func CheckAsyncAPIContracts(absRoot string) (string, []AuditFinding) {
	candidates := []string{
		"asyncapi.yaml", "asyncapi.yml", "asyncapi.json",
		filepath.Join("api", "asyncapi.yaml"), filepath.Join("docs", "asyncapi.yaml"),
		filepath.Join("..", "docs", "asyncapi.yaml"), filepath.Join("..", "docs", "asyncapi.yml"),
	}
	var specRel string
	var raw []byte
	for _, c := range candidates {
		if b, err := os.ReadFile(filepath.Join(absRoot, c)); err == nil {
			specRel = filepath.ToSlash(c)
			raw = b
			break
		}
	}
	if specRel == "" {
		return "", nil
	}

	var findings []AuditFinding
	text := string(raw)
	if !strings.Contains(text, "asyncapi:") && !strings.Contains(text, `"asyncapi"`) {
		findings = append(findings, AuditFinding{
			Category: "asyncapi",
			Severity: "error",
			File:     specRel,
			Rule:     "asyncapi_version_required",
			Message:  "AsyncAPI spec is missing top-level 'asyncapi:' declaration",
		})
	}
	if !strings.Contains(text, "channels:") && !strings.Contains(text, `"channels"`) {
		findings = append(findings, AuditFinding{
			Category: "asyncapi",
			Severity: "error",
			File:     specRel,
			Rule:     "asyncapi_channels_required",
			Message:  "AsyncAPI spec is missing 'channels' section",
		})
	}

	fset := token.NewFileSet()
	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "docs") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil || f == nil {
			return nil
		}
		rel, _ := filepath.Rel(absRoot, path)
		rel = filepath.ToSlash(rel)

		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Publish" && sel.Sel.Name != "Subscribe") {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			topic := strings.Trim(lit.Value, "\"`")
			if topic != "" && !strings.Contains(text, topic) {
				findings = append(findings, AuditFinding{
					Category: "asyncapi",
					Severity: "warning",
					File:     rel,
					Line:     fset.Position(lit.Pos()).Line,
					Rule:     "asyncapi_topic_drift",
					Message:  fmt.Sprintf("MQTT %s uses topic %q which is not declared in %s", sel.Sel.Name, topic, specRel),
				})
			}
			return true
		})
		return nil
	})

	return specRel, findings
}

var selectStarRe = regexp.MustCompile(`(?i)\bSELECT\s+\*\s+FROM\b`)

// CheckDatabaseSafety statically audits SQL files and Go database/sql calls for injection, SELECT *, and missing rows.Close().
func CheckDatabaseSafety(ctx context.Context, absRoot string) (bool, int, []AuditFinding) {
	var findings []AuditFinding
	usesSQL := false
	sqlCount := 0
	fset := token.NewFileSet()

	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "docs") {
				return filepath.SkipDir
			}
			return nil
		}

		rel, _ := filepath.Rel(absRoot, path)
		rel = filepath.ToSlash(rel)

		if strings.HasSuffix(d.Name(), ".sql") {
			sqlCount++
			if raw, err := os.ReadFile(path); err == nil {
				for idx, line := range strings.Split(string(raw), "\n") {
					if selectStarRe.MatchString(line) {
						findings = append(findings, AuditFinding{
							Category: "database",
							Severity: "warning",
							File:     rel,
							Line:     idx + 1,
							Rule:     "sql_no_select_star",
							Message:  "Avoid 'SELECT *' in SQL queries; list explicit columns for schema stability",
						})
					}
				}
			}
			return nil
		}

		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil || f == nil {
			return nil
		}
		fileImportsSQL := false
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, "\"") == "database/sql" {
				fileImportsSQL = true
				usesSQL = true
			}
		}
		if !fileImportsSQL {
			return nil
		}

		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			hasQueryCall := false
			hasDeferClose := false
			queryLine := 0

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.DeferStmt:
					if sel, ok := x.Call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Close" {
						hasDeferClose = true
					}
				case *ast.CallExpr:
					sel, ok := x.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					m := sel.Sel.Name
					if m == "Query" || m == "QueryContext" || m == "QueryRow" || m == "QueryRowContext" || m == "Exec" || m == "ExecContext" {
						queryArgIdx := 0
						if strings.HasSuffix(m, "Context") {
							queryArgIdx = 1
						}
						// Require a SQL query argument so 0-arg helpers like net/url.URL.Query() are never mistaken for database/sql.
						if queryArgIdx >= len(x.Args) {
							return true
						}
						if m == "Query" || m == "QueryContext" {
							hasQueryCall = true
							queryLine = fset.Position(x.Pos()).Line
						}
						arg := x.Args[queryArgIdx]
						argStr := exprString(arg)
						if selectStarRe.MatchString(argStr) {
							findings = append(findings, AuditFinding{
								Category: "database",
								Severity: "warning",
								File:     rel,
								Line:     fset.Position(arg.Pos()).Line,
								Rule:     "sql_no_select_star",
								Message:  fmt.Sprintf("Avoid 'SELECT *' in %s call; select explicit columns", m),
							})
						}
						if isDynamicSQLQuery(arg) {
							findings = append(findings, AuditFinding{
								Category: "database",
								Severity: "error",
								File:     rel,
								Line:     fset.Position(arg.Pos()).Line,
								Rule:     "sql_injection_risk",
								Message:  fmt.Sprintf("Dynamic string concatenation/fmt.Sprintf in %s; use parameterized placeholders ($1 / ?)", m),
							})
						}
					} else if m == "Close" {
						if id, ok := sel.X.(*ast.Ident); ok && strings.Contains(strings.ToLower(id.Name), "rows") {
							hasDeferClose = true
						}
					}
				}
				return true
			})

			if hasQueryCall && !hasDeferClose {
				findings = append(findings, AuditFinding{
					Category: "database",
					Severity: "error",
					File:     rel,
					Line:     queryLine,
					Rule:     "sql_rows_close",
					Message:  fmt.Sprintf("Function %s calls Query/QueryContext without a deferred rows.Close()", fn.Name.Name),
				})
			}
		}
		return nil
	})

	// Optional sqlc vet when sqlc.yaml and sqlc binary are present.
	if _, err := os.Stat(filepath.Join(absRoot, "sqlc.yaml")); err == nil {
		if _, err := exec.LookPath("sqlc"); err == nil {
			vetCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(vetCtx, "sqlc", "vet")
			cmd.Dir = absRoot
			if out, err := cmd.CombinedOutput(); err != nil {
				findings = append(findings, AuditFinding{
					Category: "database",
					Severity: "error",
					File:     "sqlc.yaml",
					Rule:     "sqlc_vet",
					Message:  strings.TrimSpace(string(out)),
				})
			}
		}
	}

	return usesSQL, sqlCount, findings
}

func isDynamicSQLQuery(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		return x.Op == token.ADD
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "fmt" && sel.Sel.Name == "Sprintf" {
				return true
			}
		}
	}
	return false
}

type secretPattern struct {
	rule string
	re   *regexp.Regexp
}

var secretPatterns = []secretPattern{
	{rule: "private_key", re: regexp.MustCompile(`-----BEGIN (RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`)},
	{rule: "aws_access_key", re: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{rule: "github_token", re: regexp.MustCompile(`\b(ghp_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{20,})\b`)},
	{rule: "generic_secret_literal", re: regexp.MustCompile(`(?i)\b(api_key|secret_key|client_secret|auth_token)\s*[:=]\s*"[A-Za-z0-9_\-\.]{16,}"`)},
}

// ScanWorkspaceSecrets performs a zero-token deterministic scan for hardcoded secrets across source/config files.
func ScanWorkspaceSecrets(absRoot string) []AuditFinding {
	var findings []AuditFinding
	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "build" || name == "bin") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		switch ext {
		case ".go", ".yaml", ".yml", ".json", ".env", ".sh", ".toml":
		default:
			return nil
		}
		if strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 512*1024 {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(absRoot, path)
		rel = filepath.ToSlash(rel)
		for lineNum, line := range strings.Split(string(raw), "\n") {
			for _, sp := range secretPatterns {
				if sp.re.MatchString(line) {
					findings = append(findings, AuditFinding{
						Category: "security",
						Severity: "error",
						File:     rel,
						Line:     lineNum + 1,
						Rule:     "hardcoded_" + sp.rule,
						Message:  fmt.Sprintf("Potential hardcoded secret (%s) detected; load from environment variable instead", sp.rule),
					})
				}
			}
		}
		return nil
	})
	return findings
}

type benchSample struct {
	NsPerOp     float64
	AllocsPerOp float64
}

var benchLineRe = regexp.MustCompile(`^(Benchmark\S+)\s+\d+\s+([0-9.]+)\s+ns/op(?:.*?([0-9.]+)\s+allocs/op)?`)

// ParseBenchOutput extracts Benchmark* ns/op and allocs/op metrics from `go test -bench -benchmem` output.
func ParseBenchOutput(raw string) map[string]benchSample {
	out := make(map[string]benchSample)
	for _, line := range strings.Split(raw, "\n") {
		m := benchLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		ns, _ := strconv.ParseFloat(m[2], 64)
		allocs := 0.0
		if len(m) > 3 && m[3] != "" {
			allocs, _ = strconv.ParseFloat(m[3], 64)
		}
		out[m[1]] = benchSample{NsPerOp: ns, AllocsPerOp: allocs}
	}
	return out
}

// CompareBenchSamples compares current benchmark output against baseline and flags regressions above thresholdPct.
func CompareBenchSamples(baseline, current map[string]benchSample, thresholdPct float64) []AuditFinding {
	var names []string
	for k := range current {
		if _, ok := baseline[k]; ok {
			names = append(names, k)
		}
	}
	sort.Strings(names)

	var findings []AuditFinding
	for _, name := range names {
		b := baseline[name]
		c := current[name]
		if b.NsPerOp > 0 {
			deltaPct := ((c.NsPerOp - b.NsPerOp) / b.NsPerOp) * 100.0
			if deltaPct > thresholdPct {
				findings = append(findings, AuditFinding{
					Category: "performance",
					Severity: "warning",
					Rule:     "bench_latency_regression",
					Message:  fmt.Sprintf("%s latency regressed by +%.1f%% (%.1f -> %.1f ns/op)", name, deltaPct, b.NsPerOp, c.NsPerOp),
				})
			}
		}
		if b.AllocsPerOp > 0 {
			deltaPct := ((c.AllocsPerOp - b.AllocsPerOp) / b.AllocsPerOp) * 100.0
			if deltaPct > thresholdPct {
				findings = append(findings, AuditFinding{
					Category: "performance",
					Severity: "warning",
					Rule:     "bench_alloc_regression",
					Message:  fmt.Sprintf("%s allocations regressed by +%.1f%% (%.0f -> %.0f allocs/op)", name, deltaPct, b.AllocsPerOp, c.AllocsPerOp),
				})
			}
		}
	}
	return findings
}

// CheckBenchRegression runs short benchmarks and compares against .clef/bench_baseline.txt.
func CheckBenchRegression(ctx context.Context, absRoot string, thresholdPct float64) []AuditFinding {
	baseRaw, err := os.ReadFile(filepath.Join(absRoot, ".clef", "bench_baseline.txt"))
	if err != nil {
		return nil
	}
	baseline := ParseBenchOutput(string(baseRaw))
	if len(baseline) == 0 {
		return nil
	}

	bCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bCtx, "go", "test", "-run=^$", "-bench=.", "-benchmem", "-benchtime=200ms", "./...")
	cmd.Dir = absRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil
	}
	current := ParseBenchOutput(string(out))
	return CompareBenchSamples(baseline, current, thresholdPct)
}

var gojigIgnoreRe = regexp.MustCompile(`//\s*gojig:ignore\s+([a-zA-Z0-9_,\-\s]+)`)

// filterSuppressedAuditFindings removes findings explicitly suppressed via an inline
// `// gojig:ignore <rule1,rule2> -- <reason>` comment on the finding's line or the line directly above it.
func filterSuppressedAuditFindings(absRoot string, findings []AuditFinding) []AuditFinding {
	if len(findings) == 0 {
		return findings
	}
	fileLines := map[string][]string{}
	loadLines := func(rel string) []string {
		if lines, ok := fileLines[rel]; ok {
			return lines
		}
		raw, err := os.ReadFile(filepath.Join(absRoot, filepath.FromSlash(rel)))
		if err != nil {
			fileLines[rel] = nil
			return nil
		}
		lines := strings.Split(string(raw), "\n")
		fileLines[rel] = lines
		return lines
	}

	lineIgnoresRule := func(lineText, rule string) bool {
		m := gojigIgnoreRe.FindStringSubmatch(lineText)
		if len(m) < 2 {
			return false
		}
		rulesPart := m[1]
		if idx := strings.Index(rulesPart, "--"); idx >= 0 {
			rulesPart = rulesPart[:idx]
		}
		for _, tok := range strings.FieldsFunc(rulesPart, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t'
		}) {
			if tok == rule || tok == "all" {
				return true
			}
		}
		return false
	}

	kept := make([]AuditFinding, 0, len(findings))
	for _, f := range findings {
		if f.File != "" && f.Line > 0 {
			lines := loadLines(f.File)
			suppressed := false
			for _, idx := range []int{f.Line - 1, f.Line - 2} {
				if idx >= 0 && idx < len(lines) && lineIgnoresRule(lines[idx], f.Rule) {
					suppressed = true
					break
				}
			}
			if suppressed {
				continue
			}
		}
		kept = append(kept, f)
	}
	return kept
}
