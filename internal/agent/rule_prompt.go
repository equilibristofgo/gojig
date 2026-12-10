package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// RuleInjectionMode controls how .clef/*.go architectural rules are exposed to the SLM
// in the initial code generation prompt (for A/B telemetry benchmarking).
type RuleInjectionMode string

const (
	// RuleModeZeroToken injects 0 tokens of rules upfront; rules only surface on violation.
	RuleModeZeroToken RuleInjectionMode = "zero-token"
	// RuleModeFullDSL injects the full .clef/*.go ruleguard DSL source upfront.
	RuleModeFullDSL RuleInjectionMode = "full-dsl"
	// RuleModeOneLiner extracts a compact natural-language 1-liner from each rule's Report(...).
	RuleModeOneLiner RuleInjectionMode = "one-liner"
)

// ParseRuleInjectionMode validates and normalizes a rule injection mode string.
func ParseRuleInjectionMode(raw string) (RuleInjectionMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "zero-token", "zero", "none":
		return RuleModeZeroToken, nil
	case "full-dsl", "full", "dsl":
		return RuleModeFullDSL, nil
	case "one-liner", "oneliner", "preventive":
		return RuleModeOneLiner, nil
	default:
		return "", fmt.Errorf("unknown rule injection mode %q (valid: zero-token, full-dsl, one-liner)", raw)
	}
}

// BuildRulePromptContext returns the rule context block to append to the initial
// SLM prompt according to mode. Returns "" for RuleModeZeroToken or if no .clef/*.go files exist.
func BuildRulePromptContext(workspaceDir string, mode RuleInjectionMode) string {
	if mode == "" || mode == RuleModeZeroToken {
		return ""
	}
	ruleFiles, err := filepath.Glob(filepath.Join(workspaceDir, ".clef", "*.go"))
	if err != nil || len(ruleFiles) == 0 {
		return ""
	}
	sort.Strings(ruleFiles)

	switch mode {
	case RuleModeFullDSL:
		var sb strings.Builder
		sb.WriteString("\nActive Architectural Rules (ruleguard DSL — MUST NOT violate):\n")
		for _, rf := range ruleFiles {
			data, err := os.ReadFile(rf)
			if err != nil {
				continue
			}
			sb.WriteString(fmt.Sprintf("--- %s ---\n%s\n", filepath.Base(rf), strings.TrimSpace(string(data))))
		}
		return sb.String()

	case RuleModeOneLiner:
		lines := extractRuleguardOneLiners(ruleFiles)
		if len(lines) == 0 {
			return ""
		}
		var sb strings.Builder
		sb.WriteString("\nArchitectural Rules to Follow:\n")
		for _, l := range lines {
			sb.WriteString("- ")
			sb.WriteString(l)
			sb.WriteString("\n")
		}
		return sb.String()

	default:
		return ""
	}
}

// extractRuleguardOneLiners parses .clef/*.go files via go/parser and extracts
// concise natural-language rules from Report("...") calls without exposing DSL syntax.
func extractRuleguardOneLiners(ruleFiles []string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, rf := range ruleFiles {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, rf, nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ruleName := fn.Name.Name
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Report" {
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				msg, err := strconv.Unquote(lit.Value)
				if err != nil {
					msg = strings.Trim(lit.Value, `"`+"`")
				}
				// Strip "| Canonical example: ..." suffix to keep preventive hint ultra-compact
				if idx := strings.Index(msg, "| Canonical example:"); idx > 0 {
					msg = strings.TrimSpace(msg[:idx])
				}
				entry := fmt.Sprintf("%s: %s", ruleName, strings.TrimSpace(msg))
				if _, dup := seen[entry]; !dup {
					seen[entry] = struct{}{}
					out = append(out, entry)
				}
				return true
			})
		}
	}
	return out
}

// ABBenchmarkSummary aggregates execution traces per RuleInjectionMode for A/B comparison.
type ABBenchmarkSummary struct {
	RuleMode          string  `json:"rule_mode"`
	Runs              int     `json:"runs"`
	SuccessRate       float64 `json:"success_rate"`
	FirstPassRate     float64 `json:"first_pass_rate"`
	AvgPromptTokens   float64 `json:"avg_prompt_tokens"`
	AvgOutputTokens   float64 `json:"avg_output_tokens"`
	AvgTotalTokens    float64 `json:"avg_total_tokens"`
	AvgDurationMillis float64 `json:"avg_duration_ms"`
	AvgVerifyRounds   float64 `json:"avg_verify_rounds"`
}

// SummarizeTracesJSONL reads a JSONL file written by ExecutionTrace.Finish and
// aggregates A/B telemetry metrics grouped by RuleInjectionMode.
func SummarizeTracesJSONL(tracePath string) ([]ABBenchmarkSummary, error) {
	f, err := os.Open(tracePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	type accum struct {
		runs       int
		successes  int
		firstPass  int
		promptTok  int
		outputTok  int
		durationMs int64
		rounds     int
	}
	byMode := map[string]*accum{}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var tr ExecutionTrace
		if err := json.Unmarshal([]byte(line), &tr); err != nil {
			continue
		}
		mode := tr.RuleInjectionMode
		if mode == "" {
			mode = string(RuleModeZeroToken)
		}
		a, ok := byMode[mode]
		if !ok {
			a = &accum{}
			byMode[mode] = a
		}
		a.runs++
		if tr.Success {
			a.successes++
		}
		if tr.FirstPassSuccess || (tr.Success && tr.VerificationRounds == 1) {
			a.firstPass++
		}
		pTok := tr.TotalPromptTokens
		oTok := tr.TotalOutputTokens
		if pTok == 0 && oTok == 0 {
			for _, st := range tr.Steps {
				pTok += st.TokensPrompt
				oTok += st.TokensOutput
			}
		}
		a.promptTok += pTok
		a.outputTok += oTok
		a.durationMs += tr.TotalDuration.Milliseconds()
		rounds := tr.VerificationRounds
		if rounds == 0 {
			rounds = len(tr.Verifications)
		}
		a.rounds += rounds
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	var modes []string
	for m := range byMode {
		modes = append(modes, m)
	}
	sort.Strings(modes)

	summaries := make([]ABBenchmarkSummary, 0, len(modes))
	for _, m := range modes {
		a := byMode[m]
		n := float64(a.runs)
		summaries = append(summaries, ABBenchmarkSummary{
			RuleMode:          m,
			Runs:              a.runs,
			SuccessRate:       round2(float64(a.successes) / n),
			FirstPassRate:     round2(float64(a.firstPass) / n),
			AvgPromptTokens:   round2(float64(a.promptTok) / n),
			AvgOutputTokens:   round2(float64(a.outputTok) / n),
			AvgTotalTokens:    round2(float64(a.promptTok+a.outputTok) / n),
			AvgDurationMillis: round2(float64(a.durationMs) / n),
			AvgVerifyRounds:   round2(float64(a.rounds) / n),
		})
	}
	return summaries, nil
}

// FormatABSummaryMarkdown renders A/B benchmark summaries as a Markdown table.
func FormatABSummaryMarkdown(summaries []ABBenchmarkSummary) string {
	var sb strings.Builder
	sb.WriteString("| Rule Mode | Runs | Success | 1st-Pass | Avg Prompt Tok | Avg Output Tok | Avg Total Tok | Avg Rounds | Avg Latency (ms) |\n")
	sb.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, s := range summaries {
		sb.WriteString(fmt.Sprintf("| `%s` | %d | %.0f%% | %.0f%% | %.0f | %.0f | %.0f | %.2f | %.0f |\n",
			s.RuleMode, s.Runs, s.SuccessRate*100, s.FirstPassRate*100,
			s.AvgPromptTokens, s.AvgOutputTokens, s.AvgTotalTokens,
			s.AvgVerifyRounds, s.AvgDurationMillis))
	}
	return sb.String()
}
