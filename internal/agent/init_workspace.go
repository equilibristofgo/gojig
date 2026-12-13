package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// InitWorkspaceReport summarizes non-destructive gojig onboarding for a new or legacy Go repository.
type InitWorkspaceReport struct {
	WorkspaceDir   string            `json:"workspace_dir"`
	Binaries       map[string]string `json:"binaries"`
	CreatedFiles   []string          `json:"created_files,omitempty"`
	PreservedFiles []string          `json:"preserved_files,omitempty"`
	LintPreset     string            `json:"lint_preset"`
	NextSteps      []string          `json:"next_steps"`
}

// InitWorkspace bootstraps gojig on any Go repository at 0 LLM tokens without overwriting existing configs.
func InitWorkspace(_ context.Context, workspaceDir string) (InitWorkspaceReport, error) {
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return InitWorkspaceReport{}, err
	}

	rep := InitWorkspaceReport{
		WorkspaceDir: absRoot,
		Binaries:     make(map[string]string),
		LintPreset:   string(LintPresetStandard),
	}

	for _, bin := range []string{"go", "gopls", "golangci-lint", "dlv", "gremlins", "oapi-codegen", "sqlc"} {
		if _, err := exec.LookPath(bin); err == nil {
			rep.Binaries[bin] = "installed"
		} else {
			rep.Binaries[bin] = "missing"
		}
	}

	// 1. Ensure .clef/ directory exists and set default preset if no .golangci.yml exists
	clefDir := filepath.Join(absRoot, ".clef")
	if err := os.MkdirAll(clefDir, 0o755); err != nil {
		return rep, err
	}
	if _, err := os.Stat(filepath.Join(absRoot, ".golangci.yml")); err == nil {
		rep.PreservedFiles = append(rep.PreservedFiles, ".golangci.yml")
		rep.LintPreset = "custom (.golangci.yml)"
	} else {
		if _, err := SetLintPreset(absRoot, string(LintPresetStandard), false); err == nil {
			rep.CreatedFiles = append(rep.CreatedFiles, ".clef/lint_preset")
		}
	}

	// 2. Write .roo/mcp.json for IDE MCP auto-discovery (only if absent)
	mcpRel := filepath.Join(".roo", "mcp.json")
	mcpAbs := filepath.Join(absRoot, mcpRel)
	if _, err := os.Stat(mcpAbs); err == nil {
		rep.PreservedFiles = append(rep.PreservedFiles, filepath.ToSlash(mcpRel))
	} else {
		if err := os.MkdirAll(filepath.Dir(mcpAbs), 0o755); err != nil {
			return rep, err
		}
		gojigBin := "gojig"
		if exe, err := os.Executable(); err == nil && !strings.Contains(exe, "go-build") {
			gojigBin = exe
		}
		cfg := map[string]interface{}{
			"mcpServers": map[string]interface{}{
				"gojig": map[string]interface{}{
					"command": gojigBin,
					"args":    []string{"-serve-mcp", "-workspace", absRoot},
				},
			},
		}
		if b, err := json.MarshalIndent(cfg, "", "  "); err == nil {
			if err := os.WriteFile(mcpAbs, append(b, '\n'), 0o644); err == nil {
				rep.CreatedFiles = append(rep.CreatedFiles, filepath.ToSlash(mcpRel))
			}
		}
	}

	// 3. Generate deterministic .clef/repo-map.md (0 tokens) without touching existing docs/
	slices, err := ScanWorkspaceDocSlices(absRoot)
	if err == nil && len(slices) > 0 {
		state, _ := LoadDocState(absRoot)
		rules := ParseClefRuleADRs(absRoot)
		repoMap := renderLLMRepoMap(filepath.Base(absRoot), slices, state, rules)
		repoMapAbs := filepath.Join(clefDir, "repo-map.md")
		if err := os.WriteFile(repoMapAbs, []byte(repoMap), 0o644); err == nil {
			rep.CreatedFiles = append(rep.CreatedFiles, ".clef/repo-map.md")
		}
	}

	rep.NextSteps = []string{
		fmt.Sprintf("1. Inspect active guardrails: gojig -explain -workspace %s -explain-format=html -explain-out=harness.html", absRoot),
		fmt.Sprintf("2. Freeze legacy lint debt (if any): gojig -baseline-snapshot -workspace %s && gojig -mine-conventions -workspace %s", absRoot, absRoot),
		fmt.Sprintf("3. Start reverse living-docs interview (non-destructive module): gojig -doc-next -workspace %s  (render with -doc-module=tech if docs/ already exists)", absRoot),
		"4. Open the repo in VS Code (Roo Code / Continue / Cursor) — .roo/mcp.json is ready to connect gojig MCP.",
	}
	return rep, nil
}
