package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// LintPreset defines curated community golangci-lint baselines when a workspace
// does not provide its own .golangci.yml.
type LintPreset string

const (
	LintPresetOff      LintPreset = "off"
	LintPresetMinimal  LintPreset = "minimal"
	LintPresetStandard LintPreset = "standard"
	LintPresetStrict   LintPreset = "strict"
)

// PresetLinters returns the curated community linter list for a given preset.
func PresetLinters(preset LintPreset) []string {
	switch preset {
	case LintPresetOff:
		return nil
	case LintPresetMinimal:
		return []string{"staticcheck", "errcheck", "errorlint"}
	case LintPresetStrict:
		return []string{
			"staticcheck", "errcheck", "errorlint", "revive",
			"gocritic", "bodyclose", "nilerr", "gosec",
			"unparam", "unconvert", "prealloc", "noctx", "goconst",
		}
	case LintPresetStandard:
		fallthrough
	default:
		return []string{
			"staticcheck", "errcheck", "errorlint", "revive",
			"gocritic", "bodyclose", "nilerr", "gosec",
		}
	}
}

// ParseLintPreset normalizes a preset string into a LintPreset.
func ParseLintPreset(raw string) (LintPreset, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "standard", "default":
		return LintPresetStandard, nil
	case "minimal", "min":
		return LintPresetMinimal, nil
	case "strict":
		return LintPresetStrict, nil
	case "off", "none", "disabled":
		return LintPresetOff, nil
	default:
		return "", fmt.Errorf("unknown lint preset %q (valid: minimal, standard, strict, off)", raw)
	}
}

// ResolveLintPreset returns the effective lint preset for a workspace by checking:
// 1. .clef/lint_preset in workspaceDir
// 2. GOJIG_LINT_PRESET environment variable
// 3. Default LintPresetStandard
func ResolveLintPreset(workspaceDir string) LintPreset {
	if data, err := os.ReadFile(filepath.Join(workspaceDir, ".clef", "lint_preset")); err == nil {
		if p, err := ParseLintPreset(string(data)); err == nil {
			return p
		}
	}
	if env := strings.TrimSpace(os.Getenv("GOJIG_LINT_PRESET")); env != "" {
		if p, err := ParseLintPreset(env); err == nil {
			return p
		}
	}
	return LintPresetStandard
}

// SetLintPreset configures the workspace's community linter preset.
// If writeConfig is true, it writes a v2 .golangci.yml with the preset's linters;
// otherwise it persists the preset selection in .clef/lint_preset so it takes effect
// without modifying or creating a .golangci.yml.
func SetLintPreset(workspaceDir, presetStr string, writeConfig bool) (string, error) {
	preset, err := ParseLintPreset(presetStr)
	if err != nil {
		return "", err
	}
	clefDir := filepath.Join(workspaceDir, ".clef")
	if err := os.MkdirAll(clefDir, 0o755); err != nil {
		return "", fmt.Errorf("create .clef dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(clefDir, "lint_preset"), []byte(string(preset)+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("write .clef/lint_preset: %w", err)
	}

	linters := PresetLinters(preset)
	if writeConfig && preset != LintPresetOff {
		cfg := buildPresetV2Config(linters)
		out, err := yaml.Marshal(cfg)
		if err != nil {
			return "", fmt.Errorf("marshal .golangci.yml: %w", err)
		}
		if err := os.WriteFile(filepath.Join(workspaceDir, ".golangci.yml"), out, 0o644); err != nil {
			return "", fmt.Errorf("write .golangci.yml: %w", err)
		}
		return fmt.Sprintf("Set lint preset %q and wrote v2 .golangci.yml (%s)", preset, strings.Join(linters, ", ")), nil
	}

	if preset == LintPresetOff {
		return "Disabled embedded community lint preset (.clef/lint_preset = off)", nil
	}
	return fmt.Sprintf("Set embedded community lint preset to %q (%s)", preset, strings.Join(linters, ", ")), nil
}

// PackagePatternsForFiles derives unique Go package patterns relative to rootDir
// (e.g. "./domain", "./service") for a list of edited file paths.
// Returns []string{"./..."} if no valid relative packages can be determined.
func PackagePatternsForFiles(rootDir string, files []string) []string {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return []string{"./..."}
	}
	seen := make(map[string]struct{})
	var patterns []string
	for _, f := range files {
		if strings.TrimSpace(f) == "" {
			continue
		}
		absFile := f
		if !filepath.IsAbs(absFile) {
			absFile = filepath.Join(absRoot, f)
		}
		dir := filepath.Dir(absFile)
		rel, err := filepath.Rel(absRoot, dir)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		var pat string
		if rel == "." || rel == "" {
			pat = "."
		} else {
			pat = "./" + filepath.ToSlash(rel)
		}
		if _, exists := seen[pat]; !exists {
			seen[pat] = struct{}{}
			patterns = append(patterns, pat)
		}
	}
	if len(patterns) == 0 {
		return []string{"./..."}
	}
	sort.Strings(patterns)
	return patterns
}

// RunGolangciLint executes golangci-lint (using workspace .golangci.yml or the embedded
// community baseline preset) and ruleguard (.clef/*.go) across the full module,
// applying .clef/baseline.json filtering and automatic shrinking if present.
func RunGolangciLint(ctx context.Context, targetDir string) (bool, string) {
	return RunGolangciLintForPackages(ctx, targetDir, nil)
}

// RunGolangciLintForPackages runs golangci-lint and ruleguard scoped to pkgPatterns
// (defaulting to "./..."), and filters/shrinks against .clef/baseline.json if present.
func RunGolangciLintForPackages(ctx context.Context, targetDir string, pkgPatterns []string) (bool, string) {
	rawDiags := collectRawLintDiagnostics(ctx, targetDir, pkgPatterns)
	if len(rawDiags) == 0 {
		// Even when clean, shrink baseline for the checked scope if a baseline exists.
		if HasBaseline(targetDir) {
			_, _ = ShrinkBaseline(targetDir, rawDiags, pkgPatterns)
		}
		return true, ""
	}

	if HasBaseline(targetDir) {
		newViolations, shrunkCount, err := FilterAndShrinkBaseline(targetDir, rawDiags, pkgPatterns)
		if err == nil {
			if shrunkCount > 0 {
				fmt.Printf("📉 [SHRINKING BASELINE] Automatically removed %d resolved legacy violation(s) from .clef/baseline.json\n", shrunkCount)
			}
			if len(newViolations) == 0 {
				return true, ""
			}
			return false, formatLintDiagnostics(newViolations)
		}
	}

	return false, formatLintDiagnostics(rawDiags)
}

// collectRawLintDiagnostics runs golangci-lint and ruleguard and returns parsed diagnostic lines.
func collectRawLintDiagnostics(ctx context.Context, targetDir string, pkgPatterns []string) []LintDiagnostic {
	if len(pkgPatterns) == 0 {
		pkgPatterns = []string{"./..."}
	}

	hasGoFiles := workspaceHasGoFiles(targetDir)
	hasConfig, configPath := findGolangciConfig(targetDir)
	if !hasGoFiles && !hasConfig {
		return nil
	}

	var allLines []string

	if golangciPath, err := exec.LookPath("golangci-lint"); err == nil {
		isV2 := isGolangciLintV2(ctx, golangciPath)
		var args []string
		var tmpCfgPath string

		if hasConfig {
			if isV2 {
				if translated, err := maybeTranslateV1ConfigToTempV2(configPath); err == nil && translated != "" {
					tmpCfgPath = translated
					args = append(args, "run", "-c", tmpCfgPath, "--path-mode=abs", "--show-stats=false", "--output.text.colors=false", "--output.text.print-issued-lines=false")
				} else {
					args = append(args, "run", "--path-mode=abs", "--show-stats=false", "--output.text.colors=false", "--output.text.print-issued-lines=false")
				}
			} else {
				args = append(args, "run")
			}
		} else {
			// No .golangci.yml in workspace -> use embedded community baseline preset
			preset := ResolveLintPreset(targetDir)
			linters := PresetLinters(preset)
			if len(linters) > 0 {
				if cfgFile, err := writeTempPresetConfig(linters, isV2); err == nil {
					tmpCfgPath = cfgFile
					args = append(args, "run", "-c", tmpCfgPath)
					if isV2 {
						args = append(args, "--path-mode=abs", "--show-stats=false", "--output.text.colors=false", "--output.text.print-issued-lines=false")
					}
				}
			}
		}

		if tmpCfgPath != "" {
			defer os.Remove(tmpCfgPath)
		}

		if len(args) > 0 {
			args = append(args, pkgPatterns...)
			if ok, diag := runTool(ctx, targetDir, 45*time.Second, "golangci-lint", args...); !ok {
				allLines = append(allLines, strings.Split(diag, "\n")...)
			}
		}
	}

	if ruleFiles, err := filepath.Glob(filepath.Join(targetDir, ".clef", "*.go")); err == nil && len(ruleFiles) > 0 {
		if _, err := exec.LookPath("ruleguard"); err == nil {
			rgArgs := append([]string{"-rules", strings.Join(ruleFiles, ",")}, pkgPatterns...)
			rgCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			cmd := exec.CommandContext(rgCtx, "ruleguard", rgArgs...)
			cmd.Dir = targetDir
			cmd.Env = ruleguardEnv()
			out, rerr := cmd.CombinedOutput()
			cancel()
			if rerr != nil {
				allLines = append(allLines, strings.Split(strings.TrimSpace(string(out)), "\n")...)
			}
		}
	}

	return parseLintDiagnostics(targetDir, allLines)
}

func workspaceHasGoFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".clef" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func isGolangciLintV2(ctx context.Context, binPath string) bool {
	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cmdCtx, binPath, "version", "--short").CombinedOutput()
	if err != nil {
		out, err = exec.CommandContext(cmdCtx, binPath, "--version").CombinedOutput()
		if err != nil {
			return false
		}
	}
	s := strings.TrimSpace(string(out))
	return strings.HasPrefix(s, "2.") || strings.Contains(s, "version 2.") || strings.Contains(s, "version v2.")
}

func buildPresetV2Config(linters []string) map[string]any {
	enable := make([]any, 0, len(linters))
	for _, l := range linters {
		enable = append(enable, l)
	}
	return map[string]any{
		"version": "2",
		"linters": map[string]any{
			"default": "none",
			"enable":  enable,
			"exclusions": map[string]any{
				"presets": []any{"comments"},
			},
		},
		"issues": map[string]any{
			"max-issues-per-linter": 0,
			"max-same-issues":       0,
		},
	}
}

func writeTempPresetConfig(linters []string, isV2 bool) (string, error) {
	var cfg map[string]any
	if isV2 {
		cfg = buildPresetV2Config(linters)
	} else {
		enable := make([]any, 0, len(linters))
		for _, l := range linters {
			enable = append(enable, l)
		}
		cfg = map[string]any{
			"linters": map[string]any{
				"disable-all": true,
				"enable":      enable,
			},
		}
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "gojig-golangci-*.yml")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(out); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	_ = f.Close()
	return f.Name(), nil
}

// maybeTranslateV1ConfigToTempV2 transparently translates a legacy v1 .golangci.yml
// (missing version: "2") into a temporary v2 config file so golangci-lint v2 can run
// without mutating the repository's config. Returns "" if the file is already v2.
func maybeTranslateV1ConfigToTempV2(configPath string) (string, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return "", err
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil || cfg == nil {
		return "", err
	}
	if v, ok := cfg["version"]; ok && fmt.Sprint(v) == "2" {
		return "", nil
	}

	v2Cfg := map[string]any{
		"version": "2",
	}
	lintersSection := map[string]any{}
	if oldLinters, ok := cfg["linters"].(map[string]any); ok {
		if disableAll, ok := oldLinters["disable-all"].(bool); ok && disableAll {
			lintersSection["default"] = "none"
		}
		if enable, ok := oldLinters["enable"]; ok {
			lintersSection["enable"] = enable
		}
		if disable, ok := oldLinters["disable"]; ok {
			lintersSection["disable"] = disable
		}
	}
	if oldSettings, ok := cfg["linters-settings"].(map[string]any); ok {
		lintersSection["settings"] = oldSettings
	}
	v2Cfg["linters"] = lintersSection

	out, err := yaml.Marshal(v2Cfg)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "gojig-golangci-v2-*.yml")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(out); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	_ = f.Close()
	return f.Name(), nil
}

func runTool(ctx context.Context, targetDir string, timeout time.Duration, name string, args ...string) (bool, string) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, name, args...)
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))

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

func findGolangciConfig(dir string) (bool, string) {
	for _, name := range []string{".golangci.yml", ".golangci.yaml"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return true, p
		}
	}
	return false, ""
}

func hasGolangciConfig(dir string) bool {
	ok, _ := findGolangciConfig(dir)
	return ok
}

// StyleRuleRequest describes a style rule to add to the workspace's deterministic harness.
type StyleRuleRequest struct {
	Linter           string // Standard golangci-lint linter name (e.g. "errorlint", "revive", "bodyclose")
	RuleguardName    string // Custom ruleguard function name (e.g. "noDirectTimeNow")
	RuleguardPattern string // Ruleguard match pattern (e.g. "time.Now()")
	RuleguardWhere   string // Optional ruleguard Where(...) predicate (e.g. `m["x"].Type.Is("string")`)
	RuleguardMessage string // Report message when the pattern matches
	RuleguardFile    string // Optional target filename inside .clef/ (defaults to "rules.go")
	CanonicalExample string // Optional relative path to a canonical exemplar file in the repo (e.g. "alerting/provider/slack/slack.go")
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
		msg := req.RuleguardMessage
		if ex := strings.TrimSpace(req.CanonicalExample); ex != "" && !strings.Contains(msg, "Canonical example:") {
			msg = fmt.Sprintf("%s | Canonical example: %s", strings.TrimRight(msg, " "), filepath.ToSlash(filepath.Clean(ex)))
		}
		if err := appendRuleguardRule(workspaceDir, targetFile, req.RuleguardName, req.RuleguardPattern, req.RuleguardWhere, msg); err != nil {
			return "", err
		}
		ensureRuleguardEnabled(cfg, filepath.ToSlash(filepath.Join(".clef", targetFile)))
		changes = append(changes, fmt.Sprintf("added ruleguard rule %q to .clef/%s", req.RuleguardName, targetFile))
		if strings.TrimSpace(req.CanonicalExample) != "" {
			changes = append(changes, fmt.Sprintf("linked canonical example %q", filepath.ToSlash(filepath.Clean(req.CanonicalExample))))
		}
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
			"version": "2",
			"linters": map[string]any{
				"default": "none",
				"enable":  []any{},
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

func isConfigV2(cfg map[string]any) bool {
	v, ok := cfg["version"]
	return ok && fmt.Sprint(v) == "2"
}

func ensureLinterEnabled(cfg map[string]any, linter string) bool {
	linters, ok := cfg["linters"].(map[string]any)
	if !ok {
		if isConfigV2(cfg) {
			linters = map[string]any{"default": "none", "enable": []any{}}
		} else {
			linters = map[string]any{"disable-all": true, "enable": []any{}}
		}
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

	var settings map[string]any
	if isConfigV2(cfg) {
		linters := cfg["linters"].(map[string]any)
		var ok bool
		settings, ok = linters["settings"].(map[string]any)
		if !ok {
			settings = map[string]any{}
			linters["settings"] = settings
		}
	} else {
		var ok bool
		settings, ok = cfg["linters-settings"].(map[string]any)
		if !ok {
			settings = map[string]any{}
			cfg["linters-settings"] = settings
		}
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

var canonicalExampleRe = regexp.MustCompile(`Canonical example:\s*([^\s|\)\]"']+)`)

// ExtractCanonicalExamples parses unique `Canonical example: <path>` references
// emitted by ruleguard diagnostics.
func ExtractCanonicalExamples(diagOutput string) []string {
	matches := canonicalExampleRe.FindAllStringSubmatch(diagOutput, -1)
	seen := make(map[string]struct{})
	var paths []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		p := filepath.ToSlash(filepath.Clean(strings.TrimRight(m[1], ".,;:")))
		if p == "" || p == "." || strings.HasPrefix(p, "..") || filepath.IsAbs(p) {
			continue
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
	}
	return paths
}

// BuildCanonicalExampleContext loads canonical exemplar files referenced in ruleguard
// diagnostics so the repair loop can surgically show the model a real repo example
// without bloating the initial prompt.
func BuildCanonicalExampleContext(workspaceDir, diagOutput string, maxBytesPerFile int) string {
	if maxBytesPerFile <= 0 {
		maxBytesPerFile = 2500
	}
	examples := ExtractCanonicalExamples(diagOutput)
	if len(examples) == 0 {
		return ""
	}
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, relPath := range examples {
		fullPath := filepath.Join(absRoot, filepath.FromSlash(relPath))
		absFile, err := filepath.Abs(fullPath)
		if err != nil || !strings.HasPrefix(absFile, absRoot+string(os.PathSeparator)) {
			continue
		}
		data, err := os.ReadFile(absFile)
		if err != nil {
			continue
		}
		snippet := string(data)
		if len(snippet) > maxBytesPerFile {
			// Prefer AST skeleton if file is large; otherwise head-truncate cleanly
			if skelBytes, err := SkeletonizeFileAST(data, nil); err == nil && len(skelBytes) > 0 && len(skelBytes) <= maxBytesPerFile {
				snippet = string(skelBytes)
			} else {
				snippet = snippet[:maxBytesPerFile] + "\n// ... (truncated)\n"
			}
		}
		sb.WriteString(fmt.Sprintf("\n--- Canonical Example (%s) ---\n%s\n", relPath, snippet))
	}
	return sb.String()
}
