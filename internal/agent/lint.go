package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// RunGolangciLint executes 'golangci-lint run ./...' (when .golangci.yml exists) and
// 'ruleguard -rules .clef/rules.go ./...' (when .clef/rules.go exists) in targetDir.
func RunGolangciLint(ctx context.Context, targetDir string) (bool, string) {
	var allDiags []string

	if hasGolangciConfig(targetDir) {
		if _, err := exec.LookPath("golangci-lint"); err == nil {
			if ok, diag := runTool(ctx, targetDir, 30*time.Second, "golangci-lint", "run", "./..."); !ok {
				allDiags = append(allDiags, diag)
			}
		}
	}

	if ruleFiles, err := filepath.Glob(filepath.Join(targetDir, ".clef", "*.go")); err == nil && len(ruleFiles) > 0 {
		if _, err := exec.LookPath("ruleguard"); err == nil {
			if ok, diag := runTool(ctx, targetDir, 30*time.Second, "ruleguard", "-rules", strings.Join(ruleFiles, ","), "./..."); !ok {
				allDiags = append(allDiags, diag)
			}
		}
	}

	if len(allDiags) > 0 {
		return false, strings.Join(allDiags, "\n")
	}
	return true, ""
}

func runTool(ctx context.Context, targetDir string, timeout time.Duration, name string, args ...string) (bool, string) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, name, args...)
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))

	if err == nil && output == "" {
		return true, ""
	}
	if err == nil {
		return true, ""
	}

	var diagLines []string
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) != "" {
			diagLines = append(diagLines, line)
		}
	}
	return false, strings.Join(diagLines, "\n")
}

func hasGolangciConfig(dir string) bool {
	for _, name := range []string{".golangci.yml", ".golangci.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// StyleRuleRequest describes a style rule to add to the workspace's deterministic harness.
type StyleRuleRequest struct {
	Linter           string // Standard golangci-lint linter name (e.g. "errorlint", "revive", "bodyclose")
	RuleguardName    string // Custom ruleguard function name (e.g. "noDirectTimeNow")
	RuleguardPattern string // Ruleguard match pattern (e.g. "time.Now()")
	RuleguardWhere   string // Optional ruleguard Where(...) predicate (e.g. `m["x"].Type.Is("string")`)
	RuleguardMessage string // Report message when the pattern matches
	RuleguardFile    string // Optional target filename inside .clef/ (defaults to "rules.go")
}

// AddStyleRule updates .golangci.yml (and optionally .clef/rules.go for ruleguard rules)
// so the workspace style harness enforces the new rule deterministically.
func AddStyleRule(workspaceDir string, req StyleRuleRequest) (string, error) {
	if req.Linter == "" && req.RuleguardName == "" {
		return "", fmt.Errorf("at least one of linter or ruleguard_name must be provided")
	}

	var changes []string
	configPath := filepath.Join(workspaceDir, ".golangci.yml")

	cfg, err := loadOrInitGolangciConfig(configPath)
	if err != nil {
		return "", err
	}

	if req.Linter != "" {
		if ensureLinterEnabled(cfg, req.Linter) {
			changes = append(changes, fmt.Sprintf("enabled linter %q in .golangci.yml", req.Linter))
		} else {
			changes = append(changes, fmt.Sprintf("linter %q already enabled in .golangci.yml", req.Linter))
		}
	}

	if req.RuleguardName != "" {
		if req.RuleguardPattern == "" || req.RuleguardMessage == "" {
			return "", fmt.Errorf("ruleguard_pattern and ruleguard_message are required when ruleguard_name is set")
		}
		targetFile := sanitizeRuleguardFile(req.RuleguardFile)
		if err := appendRuleguardRule(workspaceDir, targetFile, req.RuleguardName, req.RuleguardPattern, req.RuleguardWhere, req.RuleguardMessage); err != nil {
			return "", err
		}
		ensureRuleguardEnabled(cfg, filepath.ToSlash(filepath.Join(".clef", targetFile)))
		changes = append(changes, fmt.Sprintf("added ruleguard rule %q to .clef/%s", req.RuleguardName, targetFile))
	}

	out, err := yaml.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("marshal .golangci.yml: %w", err)
	}
	if err := os.WriteFile(configPath, out, 0o644); err != nil {
		return "", fmt.Errorf("write .golangci.yml: %w", err)
	}

	return strings.Join(changes, "; "), nil
}

func loadOrInitGolangciConfig(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]any{
			"linters": map[string]any{
				"disable-all": true,
				"enable":      []any{},
			},
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	return cfg, nil
}

func ensureLinterEnabled(cfg map[string]any, linter string) bool {
	linters, ok := cfg["linters"].(map[string]any)
	if !ok {
		linters = map[string]any{"disable-all": true, "enable": []any{}}
		cfg["linters"] = linters
	}
	enable, _ := linters["enable"].([]any)
	for _, item := range enable {
		if s, ok := item.(string); ok && s == linter {
			return false
		}
	}
	linters["enable"] = append(enable, linter)
	return true
}

func ensureRuleguardEnabled(cfg map[string]any, ruleRelPath string) {
	ensureLinterEnabled(cfg, "gocritic")

	settings, ok := cfg["linters-settings"].(map[string]any)
	if !ok {
		settings = map[string]any{}
		cfg["linters-settings"] = settings
	}
	gocritic, ok := settings["gocritic"].(map[string]any)
	if !ok {
		gocritic = map[string]any{}
		settings["gocritic"] = gocritic
	}
	checks, _ := gocritic["enabled-checks"].([]any)
	hasRuleguard := false
	for _, c := range checks {
		if s, ok := c.(string); ok && s == "ruleguard" {
			hasRuleguard = true
			break
		}
	}
	if !hasRuleguard {
		gocritic["enabled-checks"] = append(checks, "ruleguard")
	}
	rgSettings, ok := gocritic["settings"].(map[string]any)
	if !ok {
		rgSettings = map[string]any{}
		gocritic["settings"] = rgSettings
	}
	if ruleRelPath == "" {
		ruleRelPath = ".clef/rules.go"
	}
	existingMap, _ := rgSettings["ruleguard"].(map[string]any)
	existingRules, _ := existingMap["rules"].(string)
	merged := mergeCommaPaths(existingRules, ruleRelPath)
	rgSettings["ruleguard"] = map[string]any{
		"rules": merged,
	}
}

func mergeCommaPaths(existing, add string) string {
	if existing == "" {
		return add
	}
	parts := strings.Split(existing, ",")
	for _, p := range parts {
		if strings.TrimSpace(p) == add {
			return existing
		}
	}
	return existing + "," + add
}

func sanitizeRuleguardFile(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "rules.go"
	}
	if !strings.HasSuffix(base, ".go") {
		base += ".go"
	}
	return base
}

func appendRuleguardRule(workspaceDir, filename, name, pattern, whereExpr, message string) error {
	clefDir := filepath.Join(workspaceDir, ".clef")
	if err := os.MkdirAll(clefDir, 0o755); err != nil {
		return fmt.Errorf("create .clef dir: %w", err)
	}
	rulesPath := filepath.Join(clefDir, filename)

	existing, err := os.ReadFile(rulesPath)
	if os.IsNotExist(err) {
		header := "//go:build ruleguard\n\npackage gorules\n\nimport \"github.com/quasilyte/go-ruleguard/dsl\"\n"
		existing = []byte(header)
	} else if err != nil {
		return fmt.Errorf("read %s: %w", rulesPath, err)
	}

	content := string(existing)
	if strings.Contains(content, "func "+name+"(") {
		return nil
	}

	var ruleFunc string
	if strings.TrimSpace(whereExpr) != "" {
		ruleFunc = fmt.Sprintf("\nfunc %s(m dsl.Matcher) {\n\tm.Match(%q).\n\t\tWhere(%s).\n\t\tReport(%q)\n}\n", name, pattern, strings.TrimSpace(whereExpr), message)
	} else {
		ruleFunc = fmt.Sprintf("\nfunc %s(m dsl.Matcher) {\n\tm.Match(%q).\n\t\tReport(%q)\n}\n", name, pattern, message)
	}
	return os.WriteFile(rulesPath, []byte(content+ruleFunc), 0o644)
}
