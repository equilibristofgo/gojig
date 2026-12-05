package agent

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/analysis/passes/fieldalignment"
	"golang.org/x/tools/go/analysis/passes/nilness"
	"golang.org/x/tools/go/packages"
)

// StaticAnalysisResult holds diagnostics from advanced SSA & AST analyzers
type StaticAnalysisResult struct {
	NilnessIssues []string
	FieldAligns   []string
}

// RunSSAAndAlignmentAnalyzers executes nilness (SSA-based nil dereference check) and
// fieldalignment (memory padding optimizer) directly on targetDir using Go's official analysis driver.
func RunSSAAndAlignmentAnalyzers(ctx context.Context, targetDir string) (*StaticAnalysisResult, error) {
	cfg := &packages.Config{
		Context: ctx,
		Mode:    packages.LoadAllSyntax,
		Dir:     targetDir,
	}

	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("failed to load packages: %w", err)
	}

	analyzers := []*analysis.Analyzer{
		nilness.Analyzer,
		fieldalignment.Analyzer,
	}

	graph, err := checker.Analyze(analyzers, pkgs, nil)
	if err != nil {
		return nil, fmt.Errorf("analysis execution failed: %w", err)
	}

	res := &StaticAnalysisResult{}

	for act := range graph.All() {
		if len(act.Diagnostics) == 0 {
			continue
		}
		for _, diag := range act.Diagnostics {
			pos := act.Package.Fset.Position(diag.Pos)
			// Format as filename:line:col: message
			relPath := pos.Filename
			if rel, relErr := filepath.Rel(targetDir, pos.Filename); relErr == nil && !strings.HasPrefix(rel, "..") {
				relPath = rel
			}
			msg := fmt.Sprintf("%s:%d:%d: %s", filepath.Base(relPath), pos.Line, pos.Column, diag.Message)

			switch act.Analyzer.Name {
			case "nilness":
				res.NilnessIssues = append(res.NilnessIssues, msg)
			case "fieldalignment":
				res.FieldAligns = append(res.FieldAligns, msg)
			}
		}
	}

	return res, nil
}

// FormatNilnessPrompt formats SSA nilness diagnostics into an auto-healing prompt for Qwen-Coder
func (r *StaticAnalysisResult) FormatNilnessPrompt() string {
	if len(r.NilnessIssues) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("🚨 [SSA NILNESS DEFECT DETECTED] Static Single Assignment (SSA) analysis found guaranteed nil pointer dereference(s):\n")
	for _, issue := range r.NilnessIssues {
		sb.WriteString(fmt.Sprintf("• %s\n", issue))
	}
	sb.WriteString("Fix the control flow or add proper nil checks to ensure pointers are never dereferenced when nil.\n")
	return sb.String()
}

// FormatFieldAlignReport formats struct memory alignment suggestions
func (r *StaticAnalysisResult) FormatFieldAlignReport() string {
	if len(r.FieldAligns) == 0 {
		return ""
	}
	var buf bytes.Buffer
	buf.WriteString("📐 [MEMORY LAYOUT OPTIMIZER] Struct fields can be reordered to reduce RAM padding:\n")
	for _, fa := range r.FieldAligns {
		buf.WriteString(fmt.Sprintf("   • %s\n", fa))
	}
	return buf.String()
}

