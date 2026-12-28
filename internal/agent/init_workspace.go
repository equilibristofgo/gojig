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
func InitWorkspace(_ context.Context, workspaceDir string, rooOptions ...bool) (InitWorkspaceReport, error) {
	includeRoo := len(rooOptions) > 0 && rooOptions[0]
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

	gojigBin := "gojig"
	if exe, err := os.Executable(); err == nil && !strings.Contains(exe, "go-build") {
		gojigBin = exe
	}

	// Continue's workspace MCP config is the default.
	continueRel := filepath.Join(".continue", "mcpServers", "gojig.yaml")
	continueAbs := filepath.Join(absRoot, continueRel)
	if _, err := os.Stat(continueAbs); err == nil {
		rep.PreservedFiles = append(rep.PreservedFiles, filepath.ToSlash(continueRel))
	} else if !os.IsNotExist(err) {
		return rep, fmt.Errorf("stat Continue MCP config: %w", err)
	} else {
		if err := os.MkdirAll(filepath.Dir(continueAbs), 0o755); err != nil {
			return rep, err
		}
		commandYAML, err := json.Marshal(gojigBin)
		if err != nil {
			return rep, fmt.Errorf("encode gojig command for Continue MCP config: %w", err)
		}
		workspaceYAML, err := json.Marshal(absRoot)
		if err != nil {
			return rep, fmt.Errorf("encode workspace path for Continue MCP config: %w", err)
		}
		config := fmt.Sprintf(`name: gojig
version: 1.0.0
schema: v1
mcpServers:
  - name: gojig
    command: %s
    connectionTimeout: 300000
    args:
      - "-serve-mcp"
      - "-workspace"
      - %s
      - "-mcp-phase"
      - "build"
`, commandYAML, workspaceYAML)
		if err := os.WriteFile(continueAbs, []byte(config), 0o644); err != nil {
			return rep, fmt.Errorf("write Continue MCP config: %w", err)
		}
		rep.CreatedFiles = append(rep.CreatedFiles, filepath.ToSlash(continueRel))
	}

	// Roo Code configuration is opt-in and never overwrites an existing file.
	if includeRoo {
		rooRel := filepath.Join(".roo", "mcp.json")
		rooAbs := filepath.Join(absRoot, rooRel)
		if _, err := os.Stat(rooAbs); err == nil {
			rep.PreservedFiles = append(rep.PreservedFiles, filepath.ToSlash(rooRel))
		} else if !os.IsNotExist(err) {
			return rep, fmt.Errorf("stat Roo MCP config: %w", err)
		} else {
			if err := os.MkdirAll(filepath.Dir(rooAbs), 0o755); err != nil {
				return rep, err
			}
			cfg := map[string]interface{}{
				"mcpServers": map[string]interface{}{
					"gojig": map[string]interface{}{
						"command": gojigBin,
						"args":    []string{"-serve-mcp", "-workspace", absRoot},
					},
				},
			}
			b, err := json.MarshalIndent(cfg, "", "  ")
			if err != nil {
				return rep, fmt.Errorf("encode Roo MCP config: %w", err)
			}
			if err := os.WriteFile(rooAbs, append(b, '\n'), 0o644); err != nil {
				return rep, fmt.Errorf("write Roo MCP config: %w", err)
			}
			rep.CreatedFiles = append(rep.CreatedFiles, filepath.ToSlash(rooRel))
		}
	}

	// Generate deterministic .clef/repo-map.md (0 tokens) without touching existing docs/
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
		"4. Open the repo in VS Code with Continue — .continue/mcpServers/gojig.yaml is ready to connect gojig MCP.",
	}
	if includeRoo {
		rep.NextSteps = append(rep.NextSteps, "5. Roo Code MCP is configured in .roo/mcp.json.")
	}
	return rep, nil
}
