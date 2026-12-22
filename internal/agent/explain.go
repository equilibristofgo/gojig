package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// HarnessPhase identifies the visual lane/stage where a guardrail runs.
type HarnessPhase string

const (
	PhasePlan         HarnessPhase = "Phase 1: Plan"
	PhaseApply        HarnessPhase = "Phase 2: Apply"
	PhaseVerify       HarnessPhase = "Phase 3: Verify"
	PhaseDeliver      HarnessPhase = "Phase 4: Deliver"
	PhaseCrossCutting HarnessPhase = "Cross-Cutting"
)

func phaseRank(p HarnessPhase) int {
	switch p {
	case PhasePlan:
		return 1
	case PhaseApply:
		return 2
	case PhaseVerify:
		return 3
	case PhaseDeliver:
		return 4
	case PhaseCrossCutting:
		return 5
	default:
		return 99
	}
}

// GuardrailStatus represents the live operational status of a guardrail in the current workspace.
type GuardrailStatus string

const (
	GuardrailActive   GuardrailStatus = "active"
	GuardrailInactive GuardrailStatus = "inactive"
	GuardrailDegraded GuardrailStatus = "degraded"
	GuardrailOnDemand GuardrailStatus = "on-demand"
)

// ReceiptStepStatus represents what happened to a guardrail during a Phase 3 verification run.
type ReceiptStepStatus string

const (
	ReceiptPassed  ReceiptStepStatus = "passed"
	ReceiptHealed  ReceiptStepStatus = "healed"
	ReceiptSkipped ReceiptStepStatus = "skipped"
	ReceiptFailed  ReceiptStepStatus = "failed"
	ReceiptInfo    ReceiptStepStatus = "info"
)

// ReceiptEntry records the outcome of a single guardrail step in Phase 3.
type ReceiptEntry struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Status ReceiptStepStatus `json:"status"`
	Detail string            `json:"detail,omitempty"`
}

// VerificationReceipt captures what actually ran during the most recent Phase 3 verification.
type VerificationReceipt struct {
	Goal      string         `json:"goal,omitempty"`
	Rounds    int            `json:"rounds"`
	Succeeded bool           `json:"succeeded"`
	Timestamp time.Time      `json:"timestamp"`
	Entries   []ReceiptEntry `json:"entries"`
}

// Record updates an existing entry by ID or appends a new one (preserving order).
func (r *VerificationReceipt) Record(id, name string, status ReceiptStepStatus, detail string) {
	if r == nil {
		return
	}
	for i := range r.Entries {
		if r.Entries[i].ID == id {
			// Preserve "healed" if a step previously triggered auto-repair and later passed.
			if r.Entries[i].Status == ReceiptHealed && status == ReceiptPassed {
				if detail != "" {
					r.Entries[i].Detail = detail
				}
				return
			}
			r.Entries[i].Status = status
			r.Entries[i].Detail = detail
			return
		}
	}
	r.Entries = append(r.Entries, ReceiptEntry{
		ID:     id,
		Name:   name,
		Status: status,
		Detail: detail,
	})
}

// FormatCompact renders a single-line human/LLM receipt suitable for tool output footers.
func (r *VerificationReceipt) FormatCompact() string {
	if r == nil || len(r.Entries) == 0 {
		return ""
	}
	parts := make([]string, 0, len(r.Entries))
	for _, e := range r.Entries {
		var icon string
		switch e.Status {
		case ReceiptPassed:
			icon = "✓"
		case ReceiptHealed:
			icon = "✓(healed)"
		case ReceiptSkipped:
			icon = "⊘"
		case ReceiptFailed:
			icon = "✗"
		case ReceiptInfo:
			icon = "ℹ"
		}
		if e.Detail != "" {
			parts = append(parts, fmt.Sprintf("%s %s [%s]", e.Name, icon, e.Detail))
		} else {
			parts = append(parts, fmt.Sprintf("%s %s", e.Name, icon))
		}
	}
	return fmt.Sprintf("📋 Guardrail Receipt (%d round(s)): %s", r.Rounds, strings.Join(parts, " | "))
}

// FormatMarkdown renders the receipt as a Markdown table.
func (r *VerificationReceipt) FormatMarkdown() string {
	if r == nil || len(r.Entries) == 0 {
		return "_No verification run recorded in this session yet._\n"
	}
	var sb strings.Builder
	outcome := "PASS"
	if !r.Succeeded {
		outcome = "FAIL (rolled back)"
	}
	sb.WriteString(fmt.Sprintf("**Outcome:** `%s` · **Rounds:** %d", outcome, r.Rounds))
	if r.Goal != "" {
		sb.WriteString(fmt.Sprintf(" · **Goal:** %s", r.Goal))
	}
	sb.WriteString("\n\n| Guardrail | Status | Detail |\n| :--- | :--- | :--- |\n")
	for _, e := range r.Entries {
		sb.WriteString(fmt.Sprintf("| %s | `%s` | %s |\n", e.Name, e.Status, e.Detail))
	}
	return sb.String()
}

// ExplainOptions controls what go_explain_harness inspects and how it renders the output.
type ExplainOptions struct {
	Scope       string               // all | pipeline | workspace | rules | workflows | last_run
	Format      string               // markdown | compact | json
	HumanMode   bool                 // current orchestrator human mode
	RuleMode    RuleInjectionMode    // current rule injection mode
	TracePath   string               // optional traces.jsonl path
	LastReceipt *VerificationReceipt // optional in-memory receipt from the last Phase 3 run
}

// Guardrail can be implemented by future Part 3 modules to self-describe in the visual flow.
type Guardrail interface {
	Spec() GuardrailSpec
}

// GuardrailSpec declaratively describes one internal mechanism of gojig and probes its live status.
type GuardrailSpec struct {
	ID             string                                                                                                `json:"id"`
	Phase          HarnessPhase                                                                                          `json:"phase"`
	Order          int                                                                                                   `json:"order"`
	Category       string                                                                                                `json:"category"`
	Name           string                                                                                                `json:"name"`
	FlowLabel      string                                                                                                `json:"flow_label"`
	WhatItProtects string                                                                                                `json:"what_it_protects"`
	Explanation    string                                                                                                `json:"explanation,omitempty"`
	ZeroToken      bool                                                                                                  `json:"zero_token"`
	Status         GuardrailStatus                                                                                       `json:"status"`
	Detail         string                                                                                                `json:"detail"`
	Probe          func(ctx context.Context, workspaceDir string, env *workspaceProbeSnapshot) (GuardrailStatus, string) `json:"-"`
}

var (
	customGuardrailsMu sync.RWMutex
	customGuardrails   []GuardrailSpec
)

// RegisterGuardrail appends a custom guardrail (e.g. from future Part 3 modules like sqlc, govulncheck, oapi-codegen).
// It is automatically placed in the Mermaid and HTML flows sorted by (Phase, Order).
func RegisterGuardrail(spec GuardrailSpec) {
	customGuardrailsMu.Lock()
	defer customGuardrailsMu.Unlock()
	for i := range customGuardrails {
		if customGuardrails[i].ID == spec.ID {
			customGuardrails[i] = spec
			return
		}
	}
	customGuardrails = append(customGuardrails, spec)
}

// RegisterGuardrailProvider registers any type implementing the Guardrail interface.
func RegisterGuardrailProvider(g Guardrail) {
	if g == nil {
		return
	}
	RegisterGuardrail(g.Spec())
}

// WorkflowPlaybook documents the ideal tool chaining pattern for a common engineering scenario.
type WorkflowPlaybook struct {
	ID         string   `json:"id"`
	Scenario   string   `json:"scenario"`
	ToolChain  []string `json:"tool_chain"`
	Why        string   `json:"why"`
	CLIExample string   `json:"cli_example,omitempty"`
	MCPExample string   `json:"mcp_example,omitempty"`
}

// ToolCatalogEntry summarizes an MCP tool exposed by gojig.
type ToolCatalogEntry struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Purpose  string `json:"purpose"`
}

// WorkspaceEnvironment summarizes live detected binaries, configs, rules, and repo topology.
type WorkspaceEnvironment struct {
	WorkspaceDir      string            `json:"workspace_dir"`
	Binaries          map[string]string `json:"binaries"`
	LintConfigSource  string            `json:"lint_config_source"`
	LintPreset        string            `json:"lint_preset"`
	ActiveLinters     []string          `json:"active_linters,omitempty"`
	RuleguardFiles    []string          `json:"ruleguard_files,omitempty"`
	RuleguardRules    []string          `json:"ruleguard_rules,omitempty"`
	BaselineCount     int               `json:"baseline_count"`
	BaselinePresent   bool              `json:"baseline_present"`
	PackageDAGCount   int               `json:"package_dag_count"`
	PackageDAGOrder   []string          `json:"package_dag_order,omitempty"`
	FuzzTargetCount   int               `json:"fuzz_target_count"`
	BenchmarkCount    int               `json:"benchmark_count"`
	SLMEndpoint       string            `json:"slm_endpoint"`
	SLMModel          string            `json:"slm_model"`
	DecisionRouter    string            `json:"decision_router"`
	RuleInjectionMode string            `json:"rule_injection_mode"`
	HumanMode         bool              `json:"human_mode"`
}

// HarnessReport is the complete structured output of go_explain_harness.
type HarnessReport struct {
	Scope       string               `json:"scope"`
	Environment WorkspaceEnvironment `json:"environment"`
	Guardrails  []GuardrailSpec      `json:"guardrails,omitempty"`
	Tools       []ToolCatalogEntry   `json:"tools,omitempty"`
	Workflows   []WorkflowPlaybook   `json:"workflows,omitempty"`
	LastReceipt *VerificationReceipt `json:"last_receipt,omitempty"`
	LastTrace   *ExecutionTrace      `json:"last_trace,omitempty"`
}

type workspaceProbeSnapshot struct {
	env WorkspaceEnvironment
}

// probeWorkspace inspects PATH binaries, linter config, .clef rules, baseline, DAG, fuzz & bench targets.
func probeWorkspace(ctx context.Context, workspaceDir string, opts ExplainOptions) *workspaceProbeSnapshot {
	absDir, err := filepath.Abs(workspaceDir)
	if err != nil {
		absDir = workspaceDir
	}

	bins := map[string]string{}
	for _, bin := range []string{"go", "gopls", "golangci-lint", "dlv", "gremlins", "git"} {
		if path, err := exec.LookPath(bin); err == nil {
			if bin == "golangci-lint" {
				if isGolangciLintV2(ctx, path) {
					bins[bin] = "installed (v2)"
				} else {
					bins[bin] = "installed (v1)"
				}
			} else {
				bins[bin] = "installed"
			}
		} else {
			bins[bin] = "not found in PATH"
		}
	}

	// Lint config vs embedded preset
	lintSource := "embedded preset"
	preset := ResolveLintPreset(absDir)
	activeLinters := PresetLinters(preset)
	if hasCfg, cfgPath := findGolangciConfig(absDir); hasCfg {
		relCfg, err := filepath.Rel(absDir, cfgPath)
		if err != nil {
			relCfg = filepath.Base(cfgPath)
		}
		lintSource = relCfg
		activeLinters = nil // repo config governs enabled linters
	}

	// Active .clef/*.go ruleguard files
	var ruleFiles []string
	var ruleSummaries []string
	clefDir := filepath.Join(absDir, ".clef")
	if entries, err := os.ReadDir(clefDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
				full := filepath.Join(clefDir, e.Name())
				ruleFiles = append(ruleFiles, filepath.Join(".clef", e.Name()))
				ruleSummaries = append(ruleSummaries, extractRuleguardOneLiners([]string{full})...)
			}
		}
		sort.Strings(ruleFiles)
	}

	// Shrinking baseline
	baselinePresent := HasBaseline(absDir)
	baselineCount := 0
	if baselinePresent {
		if b, err := LoadBaseline(absDir); err == nil && b != nil {
			baselineCount = len(b.Entries)
		}
	}

	// Package DAG + Fuzz/Bench discovery
	var dagOrder []string
	fuzzCount := 0
	benchCount := 0
	if pkgs, err := DiscoverTopologicalPackages(absDir); err == nil && len(pkgs) > 0 {
		for _, p := range pkgs {
			dagOrder = append(dagOrder, p.Name)
			if ft, err := DiscoverFuzzTargets(p.Dir); err == nil {
				fuzzCount += len(ft)
			}
			if bt, err := DiscoverBenchmarks(p.Dir); err == nil {
				benchCount += len(bt)
			}
		}
	} else {
		if ft, err := DiscoverFuzzTargets(absDir); err == nil {
			fuzzCount = len(ft)
		}
		if bt, err := DiscoverBenchmarks(absDir); err == nil {
			benchCount = len(bt)
		}
	}

	slmEndpoint := os.Getenv("SLM_ENDPOINT")
	if slmEndpoint == "" {
		slmEndpoint = "http://localhost:8081/v1/chat/completions"
	}
	slmModel := os.Getenv("SLM_MODEL")
	if slmModel == "" {
		slmModel = "qwen3.5:9b"
	}
	clefEndpoint := strings.TrimSpace(os.Getenv("CLEF_ENDPOINT"))
	router := fmt.Sprintf("primary SLM (%s)", slmModel)
	if clefEndpoint != "" && !strings.EqualFold(clefEndpoint, "slm") && !strings.EqualFold(clefEndpoint, "qwen") &&
		!strings.EqualFold(clefEndpoint, "off") && !strings.EqualFold(clefEndpoint, "disabled") && !strings.EqualFold(clefEndpoint, "none") {
		router = clefEndpoint
	}

	ruleMode := opts.RuleMode
	if ruleMode == "" {
		ruleMode = RuleModeZeroToken
	}

	return &workspaceProbeSnapshot{
		env: WorkspaceEnvironment{
			WorkspaceDir:      absDir,
			Binaries:          bins,
			LintConfigSource:  lintSource,
			LintPreset:        string(preset),
			ActiveLinters:     activeLinters,
			RuleguardFiles:    ruleFiles,
			RuleguardRules:    ruleSummaries,
			BaselineCount:     baselineCount,
			BaselinePresent:   baselinePresent,
			PackageDAGCount:   len(dagOrder),
			PackageDAGOrder:   dagOrder,
			FuzzTargetCount:   fuzzCount,
			BenchmarkCount:    benchCount,
			SLMEndpoint:       slmEndpoint,
			SLMModel:          slmModel,
			DecisionRouter:    router,
			RuleInjectionMode: string(ruleMode),
			HumanMode:         opts.HumanMode,
		},
	}
}

// DefaultGuardrailRegistry returns the single source of truth for all internal guardrails in gojig,
// merged with any custom guardrails registered via RegisterGuardrail and sorted by (Phase, Order).
func DefaultGuardrailRegistry() []GuardrailSpec {
	base := []GuardrailSpec{
		// Phase 1: Plan & Surgical Context
		{
			ID:             "decision_router",
			Phase:          PhasePlan,
			Order:          10,
			Category:       "planning",
			Name:           "Decision Router (Action & Target Selection)",
			FlowLabel:      "Decision Router",
			WhatItProtects: "Classifies create/modify/rename intent and narrows edits to exact target symbols instead of blind whole-repo prompts.",
			Explanation:    "Before touching any file, gojig routes the goal through a lightweight classifier to decide whether to create a new file, modify an existing symbol, or run a zero-token rename. This keeps the local LLM focused on a surgical slice of the codebase.",
			ZeroToken:      false,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, fmt.Sprintf("router=%s", snap.env.DecisionRouter)
			},
		},
		{
			ID:             "gopls_rename",
			Phase:          PhasePlan,
			Order:          20,
			Category:       "refactor",
			Name:           "Deterministic Workspace Rename (gopls rename)",
			FlowLabel:      "gopls rename (0-tok)",
			WhatItProtects: "Executes symbol renames across all packages deterministically at 0 LLM tokens with zero missed references.",
			Explanation:    "When your goal asks to rename a Go symbol, gojig bypasses LLM code generation completely and delegates to gopls rename. Every reference across every package updates atomically with zero hallucination risk.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["gopls"] == "installed" {
					return GuardrailActive, "gopls available (auto-triggers on rename intent)"
				}
				return GuardrailInactive, "gopls not found in PATH"
			},
		},
		{
			ID:             "gopls_refs",
			Phase:          PhasePlan,
			Order:          30,
			Category:       "planning",
			Name:           "LSP Symbol & Reference Graph (gopls)",
			FlowLabel:      "gopls Symbol Graph",
			WhatItProtects: "Finds every caller/reference across the workspace before editing so breaking signature changes are caught upfront.",
			Explanation:    "Uses Go's official language server (gopls) to map all files referencing the target symbol before any edit is generated, ensuring downstream callers are included in the plan.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["gopls"] == "installed" {
					return GuardrailActive, "gopls LSP ready"
				}
				return GuardrailInactive, "gopls not found in PATH"
			},
		},
		{
			ID:             "topological_dag",
			Phase:          PhasePlan,
			Order:          40,
			Category:       "planning",
			Name:           "Topological Multi-Package DAG",
			FlowLabel:      "Package DAG",
			WhatItProtects: "Orders multi-package edits leaf-to-root (domain -> repo -> service) and injects exported upstream API skeletons.",
			Explanation:    "Analyzes internal Go imports to build a directed acyclic graph (DAG) of packages. Edits flow from leaf domain packages up to services so downstream code always sees updated upstream contracts.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.PackageDAGCount > 1 {
					return GuardrailActive, fmt.Sprintf("%d packages in DAG (%s)", snap.env.PackageDAGCount, strings.Join(snap.env.PackageDAGOrder, " -> "))
				}
				return GuardrailActive, fmt.Sprintf("%d package(s) detected (single-package mode)", snap.env.PackageDAGCount)
			},
		},

		// Phase 2: Apply & Context Protection
		{
			ID:             "git_transaction",
			Phase:          PhaseApply,
			Order:          10,
			Category:       "safety",
			Name:           "Transactional Snapshots & Git Rollback",
			FlowLabel:      "Git Snapshot / Rollback",
			WhatItProtects: "Snapshots touched files before editing, auto-commits on green verification, and rolls back cleanly if Phase 3 fails.",
			Explanation:    "Every edit session runs inside a transaction. If the verification ladder cannot converge within the round budget, gojig restores every modified file to its exact pre-edit state so your workspace is never left broken.",
			ZeroToken:      true,
			Probe: func(_ context.Context, workspaceDir string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["git"] == "installed" {
					if _, err := os.Stat(filepath.Join(workspaceDir, ".git")); err == nil {
						return GuardrailActive, "git repo detected (snapshot + rollback + commit)"
					}
					return GuardrailActive, "file-snapshot rollback active (non-git workspace)"
				}
				return GuardrailDegraded, "git not found; in-memory file rollback only"
			},
		},
		{
			ID:             "ast_skeleton_contracts",
			Phase:          PhaseApply,
			Order:          20,
			Category:       "context",
			Name:           "AST Skeletonizer & Sibling Contracts (6 KB cap)",
			FlowLabel:      "AST Skeleton (6KB cap)",
			WhatItProtects: "Compresses referencing files and sibling package APIs to exported signatures so local 12 GB KV-cache never overflows.",
			Explanation:    "Instead of dumping entire files into the prompt, gojig strips function bodies via go/ast and keeps only exported types, interfaces, and signatures—capped at 6 KB for sibling packages to fit comfortably in 12 GB VRAM.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, "pure-Go AST skeletonizer (6 KB sibling cap)"
			},
		},
		{
			ID:             "fuzzy_patch_goimports",
			Phase:          PhaseApply,
			Order:          30,
			Category:       "context",
			Name:           "Whitespace-Tolerant Patching + goimports/gofmt",
			FlowLabel:      "Fuzzy Patch + goimports",
			WhatItProtects: "Applies surgical diffs cleanly and normalizes imports and canonical Go formatting automatically.",
			Explanation:    "Tolerates minor whitespace drift from small local models when applying diffs, then immediately runs goimports and gofmt so missing imports and formatting noise never waste a repair round.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, "always enabled on every write"
			},
		},
		{
			ID:             "interface_satisfaction",
			Phase:          PhaseApply,
			Order:          40,
			Category:       "compiler",
			Name:           "Interface Satisfaction & Stub Gen (go/types.MissingMethod)",
			FlowLabel:      "MissingMethod Stubs",
			WhatItProtects: "Detects unimplemented interface methods on edited types and synthesizes exact method stubs at 0 tokens.",
			Explanation:    "Runs Go's type checker (go/types.MissingMethod) scoped to the edited files. Whenever a concrete struct is missing a required interface method, gojig synthesizes the exact Go signature stub automatically.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, "Step 2.5 (go/types.MissingMethod)"
			},
		},

		// Phase 3: Verification Ladder
		{
			ID:             "gopls_diagnostics",
			Phase:          PhaseVerify,
			Order:          10,
			Category:       "compiler",
			Name:           "Step 1 — Compiler Diagnostics (gopls)",
			FlowLabel:      "1. gopls compile",
			WhatItProtects: "Catches type mismatches, undefined symbols, and syntax/build errors scoped to touched files.",
			Explanation:    "First rung of the verification ladder: queries gopls for real compiler diagnostics on all impacted files and feeds only exact file:line errors back to the repair loop.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["gopls"] == "installed" {
					return GuardrailActive, "gopls diagnostics active"
				}
				return GuardrailInactive, "gopls not found in PATH"
			},
		},
		{
			ID:             "go_vet",
			Phase:          PhaseVerify,
			Order:          20,
			Category:       "compiler",
			Name:           "Step 1.5 — Semantic & Concurrency Check (go vet)",
			FlowLabel:      "1.5 go vet",
			WhatItProtects: "Catches bugs that compile cleanly: copylocks, lostcancel, atomic mistakes, unreachable code, printf format bugs.",
			Explanation:    "Runs Go's official static analyzer (go vet ./...) to trap subtle semantic bugs—like copying a sync.Mutex by value or leaking a context.CancelFunc—that pass normal compilation.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["go"] == "installed" {
					return GuardrailActive, "go vet ./... enabled"
				}
				return GuardrailInactive, "go binary not found in PATH"
			},
		},
		{
			ID:             "golangci_ruleguard",
			Phase:          PhaseVerify,
			Order:          30,
			Category:       "style",
			Name:           "Step 1.5b — Style & Architecture Harness (golangci-lint + ruleguard + Baseline)",
			FlowLabel:      "1.5b lint + ruleguard",
			WhatItProtects: "Enforces Go idioms, custom .clef/*.go AST rules with Canonical example injection, and Shrinking Baseline for legacy debt.",
			Explanation:    "Runs package-scoped golangci-lint v2 (auto-translating legacy v1 configs or applying an embedded preset) plus dynamic .clef/*.go ruleguard AST rules. Costs 0 prompt tokens until violated; on violation, surgically injects the repo's Canonical example while ignoring frozen legacy debt in .clef/baseline.json.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				binState := snap.env.Binaries["golangci-lint"]
				if strings.HasPrefix(binState, "not found") {
					return GuardrailInactive, "golangci-lint not found in PATH (clean no-op)"
				}
				if snap.env.LintConfigSource == "embedded preset" && snap.env.LintPreset == string(LintPresetOff) && len(snap.env.RuleguardFiles) == 0 {
					return GuardrailInactive, "preset=off and no .clef/*.go rules"
				}
				detail := fmt.Sprintf("%s · config=%s", binState, snap.env.LintConfigSource)
				if snap.env.LintConfigSource == "embedded preset" {
					detail += fmt.Sprintf(" (%s: %d linters)", snap.env.LintPreset, len(snap.env.ActiveLinters))
				}
				if len(snap.env.RuleguardFiles) > 0 {
					detail += fmt.Sprintf(" · %d .clef rule(s)", len(snap.env.RuleguardRules))
				}
				if snap.env.BaselinePresent {
					detail += fmt.Sprintf(" · baseline=%d frozen", snap.env.BaselineCount)
				}
				return GuardrailActive, detail
			},
		},
		{
			ID:             "ssa_nilness_alignment",
			Phase:          PhaseVerify,
			Order:          40,
			Category:       "compiler",
			Name:           "Step 1.6 — SSA Nilness & Struct Field Alignment",
			FlowLabel:      "1.6 SSA nilness",
			WhatItProtects: "Detects guaranteed nil-pointer dereferences via go/ssa and reports struct memory padding waste (fieldalignment).",
			Explanation:    "Builds Static Single Assignment (SSA) control-flow graphs in-process to catch definite nil-pointer panics before tests even run, and reports struct field ordering optimizations.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, "embedded go/analysis (nilness + fieldalignment)"
			},
		},
		{
			ID:             "tdd_coverage",
			Phase:          PhaseVerify,
			Order:          50,
			Category:       "testing",
			Name:           "Step 2 — Closed-Loop TDD & Coverage Analysis",
			FlowLabel:      "2. TDD + Coverage",
			WhatItProtects: "Runs go test -coverprofile to detect uncovered code blocks and synthesizes missing unit tests automatically.",
			Explanation:    "Measures statement coverage on the impacted package. If new branches have 0 executions, gojig synthesizes targeted unit tests and re-enters the verification loop.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, "auto-synthesizes tests on uncovered paths"
			},
		},
		{
			ID:             "test_race_leaks",
			Phase:          PhaseVerify,
			Order:          60,
			Category:       "concurrency",
			Name:           "Step 3 — Unit Tests + Race Detector + Goroutine Leak Check",
			FlowLabel:      "3. test -race + leaks",
			WhatItProtects: "Runs go test -race with surgical race report auto-healing and detects lingering goroutines in concurrent packages.",
			Explanation:    "Executes tests with Go's race detector. If a DATA RACE occurs, gojig parses the exact conflicting read/write lines and generates a targeted concurrency fix, then checks for leaked goroutines.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["go"] == "installed" {
					return GuardrailActive, "go test -race + goroutine leak detector"
				}
				return GuardrailInactive, "go binary not found in PATH"
			},
		},
		{
			ID:             "mutation_gremlins",
			Phase:          PhaseVerify,
			Order:          70,
			Category:       "testing",
			Name:           "Step 3.5 — Mutation Testing (gremlins)",
			FlowLabel:      "3.5 gremlins",
			WhatItProtects: "Mutates code to verify test assertions actually catch logic bugs; feeds LIVED mutants back to strengthen tests.",
			Explanation:    "After tests pass, gremlins introduces tiny faults (e.g. flipping > to >=). Any surviving mutant (LIVED) means your assertions are too weak and is fed back to harden the tests.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.Binaries["gremlins"] == "installed" {
					return GuardrailActive, "gremlins installed in PATH"
				}
				return GuardrailInactive, "gremlins not found in PATH (clean no-op)"
			},
		},
		{
			ID:             "short_fuzzing",
			Phase:          PhaseVerify,
			Order:          80,
			Category:       "testing",
			Name:           "Step 3.6 — Short Fuzz Testing (go test -fuzz)",
			FlowLabel:      "3.6 go test -fuzz",
			WhatItProtects: "Runs short 2s fuzz campaigns on discovered Fuzz* targets to catch panics and boundary crashes automatically.",
			Explanation:    "Scans *_test.go for Fuzz* functions and runs a quick 2-second fuzz campaign per target. If an edge-case input triggers a panic or failure, the crash trace is sent back into the repair loop.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.FuzzTargetCount > 0 {
					return GuardrailActive, fmt.Sprintf("%d Fuzz* target(s) discovered in workspace", snap.env.FuzzTargetCount)
				}
				return GuardrailOnDemand, "no Fuzz* targets in workspace yet (auto-runs when present)"
			},
		},
		{
			ID:             "escape_and_benchmarks",
			Phase:          PhaseVerify,
			Order:          90,
			Category:       "perf",
			Name:           "Step 3.7 — Escape Analysis & Quick Benchmarks (-gcflags=-m / -benchmem)",
			FlowLabel:      "3.7 escape + bench",
			WhatItProtects: "Reports heap escapes on touched files and runs quick allocation/latency telemetry on discovered Benchmark* functions.",
			Explanation:    "Runs the Go compiler's escape analysis (-gcflags=-m) on touched files and executes quick 100ms benchmarks (-benchmem) when Benchmark* functions exist, surfacing allocation regressions right in the receipt.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if snap.env.BenchmarkCount > 0 {
					return GuardrailActive, fmt.Sprintf("escape analysis active + %d Benchmark* target(s)", snap.env.BenchmarkCount)
				}
				return GuardrailActive, "escape analysis active (no Benchmark* targets yet)"
			},
		},

		// Phase 4: Deliver (Part 3 — Contracts, DB, Security, Living Docs & Verified PR)
		{
			ID:             "openapi_and_db_contracts",
			Phase:          PhaseDeliver,
			Order:          10,
			Category:       "contracts",
			Name:           "OpenAPI Contract-First & Deterministic SQL Safety (0-Token)",
			FlowLabel:      "OpenAPI + SQL Safety",
			WhatItProtects: "Checks OpenAPI 3.x specs for HTTP route drift against the Go AST and audits database/sql + SQL files for SQLi, SELECT *, and missing rows.Close().",
			Explanation:    "Validates openapi.yaml routes against Go AST HandleFunc registrations and statically audits database/sql calls and .sql files (plus sqlc vet when installed) so API and database contracts never silently drift.",
			ZeroToken:      true,
			Probe: func(_ context.Context, ws string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				spec, _ := CheckOpenAPIContracts(ws)
				if spec != "" {
					return GuardrailActive, fmt.Sprintf("spec=%s · SQL AST audit ready", spec)
				}
				return GuardrailOnDemand, "no openapi.yaml yet · SQL AST audit ready (-audit)"
			},
		},
		{
			ID:             "security_secret_scanner",
			Phase:          PhaseDeliver,
			Order:          20,
			Category:       "security",
			Name:           "Security & Secret Scanner (Native + govulncheck/gitleaks)",
			FlowLabel:      "Secret & Vuln Scan",
			WhatItProtects: "Blocks hardcoded API keys, private keys, and tokens from landing in commits or Pull Requests at 0 LLM tokens.",
			Explanation:    "Runs a fast zero-dependency secret scanner over source and config files (catching private keys, AWS/GitHub tokens, and hardcoded credentials) and integrates with govulncheck/gitleaks when available in PATH.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				return GuardrailActive, "native secret scanner active (0 tokens)"
			},
		},
		{
			ID:             "living_docs_and_pr_gate",
			Phase:          PhaseDeliver,
			Order:          30,
			Category:       "delivery",
			Name:           "Living Antora Docs Freshness & Verified PR Generator (go_prepare_pr)",
			FlowLabel:      "Living Docs + PR Gate",
			WhatItProtects: "Verifies AST hashes, dead-symbol checks, go vet, go test -race, and secret cleanliness before drafting a human-signed PR.",
			Explanation:    "Ensures living Antora docs (.clef/doc_state.json + .clef/repo-map.md) are fresh with zero hallucinated symbols, bundles go vet and go test -race evidence, and drafts a clean PR that always requires explicit human sign-off before pushing.",
			ZeroToken:      true,
			Probe: func(_ context.Context, ws string, _ *workspaceProbeSnapshot) (GuardrailStatus, string) {
				if _, err := os.Stat(filepath.Join(ws, docStateRelPath)); err == nil {
					return GuardrailActive, ".clef/doc_state.json active · go_prepare_pr gate ready"
				}
				return GuardrailOnDemand, "go_doc_next_slice / go_prepare_pr ready on demand"
			},
		},

		// Cross-Cutting Safety & Telemetry
		{
			ID:             "delve_and_stagnation",
			Phase:          PhaseCrossCutting,
			Order:          10,
			Category:       "debug",
			Name:           "One-Shot Delve Snapshots, Stagnation Breaker & Flight Recorder",
			FlowLabel:      "Delve + Stagnation + Traces",
			WhatItProtects: "Captures runtime locals/stack via dlv on test failures, aborts repeated identical errors early, and logs JSONL traces.",
			Explanation:    "When semantic tests fail, Delve captures exact runtime variable values in a single non-blocking shot. If the same error repeats 2 rounds in a row, the Stagnation Breaker stops early to save tokens, while every step is logged to traces.jsonl.",
			ZeroToken:      true,
			Probe: func(_ context.Context, _ string, snap *workspaceProbeSnapshot) (GuardrailStatus, string) {
				dlvState := snap.env.Binaries["dlv"]
				if dlvState == "installed" {
					return GuardrailActive, fmt.Sprintf("dlv installed · stagnation breaker · rule_mode=%s", snap.env.RuleInjectionMode)
				}
				return GuardrailDegraded, fmt.Sprintf("dlv not in PATH (runtime snapshots unavailable) · stagnation breaker active · rule_mode=%s", snap.env.RuleInjectionMode)
			},
		},
	}

	customGuardrailsMu.RLock()
	if len(customGuardrails) > 0 {
		base = append(base, customGuardrails...)
	}
	customGuardrailsMu.RUnlock()

	sort.SliceStable(base, func(i, j int) bool {
		ri, rj := phaseRank(base[i].Phase), phaseRank(base[j].Phase)
		if ri != rj {
			return ri < rj
		}
		if base[i].Order != base[j].Order {
			return base[i].Order < base[j].Order
		}
		return base[i].ID < base[j].ID
	})
	return base
}

// DefaultToolCatalog lists all MCP tools exposed by gojig.
func DefaultToolCatalog() []ToolCatalogEntry {
	return []ToolCatalogEntry{
		{Name: "go_explain_harness", Category: "Introspection", Purpose: "Explains active guardrails, workspace lint/rule/baseline state, ideal tool workflows, and last verification receipt."},
		{Name: "implement_go_feature", Category: "Core Pipeline", Purpose: "Macro-tool: runs Phase 1 (Plan) -> Phase 2 (Apply) -> Phase 3 (Verify & Autofix) with automatic Git rollback on failure."},
		{Name: "go_plan_impact", Category: "Core Pipeline", Purpose: "Phase 1 (read-only): identifies target symbol, referencing files, rename intent, and multi-package DAG without editing code."},
		{Name: "go_apply_feature", Category: "Core Pipeline", Purpose: "Phase 2: applies surgical diffs (or zero-token gopls rename) using AST skeletons, sibling contracts, and goimports."},
		{Name: "go_verify_and_autofix", Category: "Core Pipeline", Purpose: "Phase 3: runs the full Verification Ladder (gopls, vet, lint/ruleguard, ssa, tests, -race, leaks, gremlins, fuzz, escape) and heals failures."},
		{Name: "go_search_relative_code", Category: "Discovery", Purpose: "Level 0 workspace search: finds domain-proximate functions/types using embeddings or pure-Go BM25/trigram."},
		{Name: "go_discover_package", Category: "Discovery", Purpose: "Level 1 external search: finds vetted open-source Go libraries (Stdlib, Awesome-Go, GitHub, GitLab) with license checks."},
		{Name: "go_inspect_package", Category: "Discovery", Purpose: "Level 2 AST inspection: ephemerally downloads a Go module and extracts exact exported signatures (0 API hallucinations)."},
		{Name: "go_debug_snapshot", Category: "Runtime Debug", Purpose: "Non-blocking one-shot Delve breakpoint capturing locals, arguments, and stack trace on a failing test."},
		{Name: "go_lint_preset", Category: "Style & Legacy", Purpose: "Sets embedded golangci-lint v2 community preset (minimal, standard, strict, off) for repos without .golangci.yml."},
		{Name: "go_add_style_rule", Category: "Style & Legacy", Purpose: "Adds a golangci-lint linter and/or custom .clef/*.go ruleguard AST rule with optional Canonical example pointer."},
		{Name: "go_baseline_snapshot", Category: "Style & Legacy", Purpose: "Freezes existing lint/ruleguard violations into .clef/baseline.json (Shrinking Baseline) so only new violations block."},
		{Name: "go_mine_conventions", Category: "Style & Legacy", Purpose: "Mines competing Go patterns from AST + Git history ('Git proposes, the human decides') and optionally codifies approved rules."},
		{Name: "go_doc_next_slice", Category: "Living Docs", Purpose: "Deterministically inspects the Go AST (0 tokens) and returns the next missing or stale package slice with traits and targeted interview questions."},
		{Name: "go_doc_commit_slice", Category: "Living Docs", Purpose: "Validates a structured living-doc answer against the live AST (dead-symbol check), updates .clef/doc_state.json, and renders Antora AsciiDoc docs."},
		{Name: "go_doc_auto", Category: "Living Docs", Purpose: "Batch-documents all missing/stale Go packages via local SLM_ENDPOINT (JSON-constrained + dead-symbol self-heal) and renders Antora AsciiDoc docs."},
		{Name: "go_analyze_coverage", Category: "Core Pipeline", Purpose: "Runs 0-token Go statement coverage analysis across the workspace or target package and reports top uncovered code blocks (skipping generated.go)."},
		{Name: "go_sql_trace", Category: "Runtime Debug", Purpose: "Starts an ephemeral transparent Postgres v3 wire proxy around Go DB/E2E tests to capture exact SQL, params, SQLSTATE/constraints, N+1 loops, slow queries, and uncommitted transactions at 0 tokens."},
		{Name: "go_audit_contracts", Category: "Contracts & Security", Purpose: "Runs deterministic 0-token delivery checks: OpenAPI route drift, SQL injection/SELECT */rows.Close() safety, secret scanning, and benchmark regressions."},
		{Name: "go_generate_contracts", Category: "Contracts & Security", Purpose: "Runs 0-token OpenAPI (oapi-codegen/go generate) and SQL (sqlc generate) codegen and optionally installs .clef/contract_first.go ruleguard walls."},
		{Name: "go_init_workspace", Category: "Onboarding", Purpose: "Bootstraps gojig non-destructively in any Go repo: configures Continue by default, optionally configures Roo Code, sets the default lint preset, and generates .clef/repo-map.md."},
		{Name: "go_prepare_pr", Category: "Delivery", Purpose: "Verifies go vet, go test -race, secret scan, and living-docs freshness to draft an evidence-backed Pull Request with mandatory human sign-off."},
		{Name: "go_learn_stdlib", Category: "Learning", Purpose: "Parses a Go standard library package from GOROOT/src using go/ast and returns a compact Mermaid call-hierarchy diagram plus clickable file:// links."},
		{Name: "go_search_stdlib", Category: "Learning", Purpose: "Fast 0-token BM25 search over core Go stdlib packages (including unexported runtime/ helpers) to find entry points for go_learn_stdlib."},
		{Name: "go_search_repo", Category: "Learning", Purpose: "Shallow-clones a GitHub repo (--depth 1) into ~/.cache/gojig/repos and runs 0-token BM25 search over its .go and .md files."},
		{Name: "go_set_phase", Category: "Context Router", Purpose: "Switches active MCP tool phase ('design', 'build', 'delivery', 'all') and emits notifications/tools/list_changed to cut schema token overhead by ~65% on local 12 GB VRAM models."},
		{Name: "go_guide", Category: "Context Router", Purpose: "Natural-language 0-token router: describe your goal in plain Spanish/English, automatically activates the optimal MCP phase, and returns playbook + HATEOAS NEXT_STEP."},
	}
}

// DefaultWorkflowPlaybooks returns the recommended tool chaining patterns for humans and LLMs.
func DefaultWorkflowPlaybooks() []WorkflowPlaybook {
	return []WorkflowPlaybook{
		{
			ID:         "onboarding_legacy",
			Scenario:   "1. Onboarding a new or legacy repository",
			ToolChain:  []string{"go_explain_harness", "go_lint_preset", "go_mine_conventions", "go_baseline_snapshot", "go_doc_next_slice"},
			Why:        "Inspect what is active first, set a community linter baseline (enabling revive exported doc comments), let Git propose conventions, freeze legacy debt with Shrinking Baseline, and optionally capture an initial living-doc map before refactoring.",
			CLIExample: "./bin/gojig -explain -workspace /path/to/repo && ./bin/gojig -mine-conventions -workspace /path/to/repo && ./bin/gojig -baseline-snapshot -workspace /path/to/repo && ./bin/gojig -doc-next -workspace /path/to/repo",
			MCPExample: `go_explain_harness(scope="workspace") -> go_mine_conventions() -> go_baseline_snapshot() -> go_doc_next_slice()`,
		},
		{
			ID:         "standard_feature_fast",
			Scenario:   "2a. Standard feature or bugfix (fast end-to-end)",
			ToolChain:  []string{"implement_go_feature"},
			Why:        "Runs Plan -> Apply -> full Phase 3 Verification Ladder with automatic rollback if convergence fails.",
			CLIExample: `./bin/gojig -workspace sandboxes/01_task_service -goal "Add Priority field to Task and validate it"`,
			MCPExample: `implement_go_feature(goal="Add GET /api/v1/summary returning healthy/unhealthy endpoint counts")`,
		},
		{
			ID:         "standard_feature_controlled",
			Scenario:   "2b. High-risk or multi-package change (human-in-the-loop)",
			ToolChain:  []string{"go_plan_impact", "go_apply_feature", "go_verify_and_autofix"},
			Why:        "Inspect the exact target symbol, referencing files, and topological DAG before writing any code.",
			CLIExample: `./bin/gojig -human -workspace sandboxes/04_clean_arch -goal "Add Email validation to User"`,
			MCPExample: `go_plan_impact(goal="...") -> review DAG -> go_apply_feature() -> go_verify_and_autofix()`,
		},
		{
			ID:         "reuse_internal_code",
			Scenario:   "3. Reuse existing helpers before writing new code",
			ToolChain:  []string{"go_search_relative_code", "implement_go_feature"},
			Why:        "Locates existing workspace utilities and domain patterns (Level 0) so the LLM does not duplicate logic.",
			CLIExample: `./bin/gojig -workspace /path/to/repo -relative "send alert" -target-type "AlertProvider"`,
			MCPExample: `go_search_relative_code(query="send alert", target_type="AlertProvider", limit=5)`,
		},
		{
			ID:         "adopt_external_package",
			Scenario:   "4. Integrate an external Go library without API hallucinations",
			ToolChain:  []string{"go_discover_package", "go_inspect_package", "implement_go_feature"},
			Why:        "Vets license/reputation (Level 1) and extracts real exported AST signatures (Level 2) before generating a single line.",
			CLIExample: `./bin/gojig -discover "rate limiter" && ./bin/gojig -inspect-pkg "go.uber.org/ratelimit" -goal "take token"`,
			MCPExample: `go_discover_package(query="rate limiter") -> go_inspect_package(module_path="go.uber.org/ratelimit", query="take token")`,
		},
		{
			ID:         "zero_token_rename",
			Scenario:   "5. Workspace-wide symbol rename (0 LLM tokens)",
			ToolChain:  []string{"implement_go_feature (goal: 'rename OldSym to NewSym')"},
			Why:        "Triggers deterministic gopls rename across all packages with 0 generation tokens and 0 missed callers.",
			CLIExample: `./bin/gojig -workspace sandboxes/01_task_service -goal "rename CreateTask to AddTask"`,
			MCPExample: `implement_go_feature(goal="rename CreateTask to AddTask")`,
		},
		{
			ID:         "runtime_bug_investigation",
			Scenario:   "6. Subtle test or runtime state bug",
			ToolChain:  []string{"go_debug_snapshot", "go_verify_and_autofix"},
			Why:        "Captures exact runtime locals, arguments, and stack frame in one non-blocking Delve shot.",
			CLIExample: `# Triggered automatically on Phase 3 test failures, or invoke via MCP:`,
			MCPExample: `go_debug_snapshot(test_name="TestCreateTaskEmptyTitle", file="service.go", line=42)`,
		},
		{
			ID:         "codify_review_rule",
			Scenario:   "7. Turn a PR review comment into a permanent guardrail",
			ToolChain:  []string{"go_add_style_rule (with canonical_example)"},
			Why:        "Enforces the rule at 0 tokens until violated, and injects the real exemplar file only when the model trips on it.",
			CLIExample: `./bin/gojig -explain -workspace /path/to/repo -explain-scope=rules`,
			MCPExample: `go_add_style_rule(ruleguard_name="noStdLog", ruleguard_pattern="log.Printf($*_)", ruleguard_message="Use logr.Infof instead", canonical_example="watchdog/alerting.go")`,
		},
		{
			ID:         "living_docs_interview",
			Scenario:   "8. Incremental legacy refactoring & living Antora docs (Reverse MCP Interview)",
			ToolChain:  []string{"implement_go_feature", "go_doc_next_slice", "go_doc_commit_slice"},
			Why:        "Refactor or add Go doc comments to legacy packages (revive shrinks .clef/baseline.json automatically), then let gojig inspect the updated AST at 0 tokens, ask trait-driven questions, verify symbols, and render Antora AsciiDoc (.adoc) pages + evidence.",
			CLIExample: `./bin/gojig -workspace sandboxes/01_task_service -doc-next && make docs-serve`,
			MCPExample: `implement_go_feature(goal="Add Go doc comments to exported symbols in service.go") -> go_doc_next_slice() -> go_doc_commit_slice(answer_json="...")`,
		},
		{
			ID:         "verified_pr_delivery",
			Scenario:   "9. Audit contracts/security and prepare a verified Pull Request (Zero AI Slop)",
			ToolChain:  []string{"go_audit_contracts", "go_doc_next_slice", "go_prepare_pr"},
			Why:        "Runs 0-token OpenAPI, SQL, secret, and benchmark checks, confirms living docs are fresh, and generates an evidence-backed PR draft requiring human sign-off.",
			CLIExample: `./bin/gojig -workspace /path/to/repo -audit && ./bin/gojig -workspace /path/to/repo -prepare-pr -pr-title "fix: handle sql.ErrNoRows"`,
			MCPExample: `go_audit_contracts() -> go_prepare_pr(title="fix: handle sql.ErrNoRows")`,
		},
		{
			ID:         "contract_first_generation",
			Scenario:   "10. Contract-First API (OpenAPI) & SQL (sqlc) generation with spec-first walls",
			ToolChain:  []string{"go_init_workspace", "go_generate_contracts", "implement_go_feature"},
			Why:        "Generates ServerInterface, DTOs, and type-safe SQL Querier at 0 tokens from openapi.yaml and queries.sql, and installs .clef/contract_first.go + .clef/anti_stubs.go walls so the LLM edits specs instead of boilerplate or hollow stubs.",
			CLIExample: `./bin/gojig -init -workspace /path/to/repo && ./bin/gojig -generate-contracts -enforce-contract-rules -workspace /path/to/repo`,
			MCPExample: `go_init_workspace() -> go_generate_contracts(enforce_rules=true) -> implement_go_feature(goal="Implement new handler method")`,
		},
		{
			ID:         "dynamic_phase_low_vram",
			Scenario:   "11. Natural-language low-VRAM workflow (12 GB GPU, 1 file per turn)",
			ToolChain:  []string{"go_guide", "go_set_phase", "go_verify_and_autofix", "go_audit_contracts"},
			Why:        "Cuts MCP schema overhead from 21 tools to 6 per phase (~65% token savings), embeds surgical ±5-line snippets + HATEOAS NEXT_STEP in every failure, and catches deadlocks in 20s via -race -timeout 20s.",
			CLIExample: `./bin/gojig -serve-mcp -mcp-phase build -workspace /path/to/repo`,
			MCPExample: `go_guide(intent="implementar orquestador de sagas") -> edit 1 file -> go_verify_and_autofix() -> go_audit_contracts()`,
		},
	}
}

// BuildHarnessReport collects live introspection data for the requested scope.
func BuildHarnessReport(ctx context.Context, workspaceDir string, opts ExplainOptions) HarnessReport {
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = "all"
	}

	snap := probeWorkspace(ctx, workspaceDir, opts)
	report := HarnessReport{
		Scope:       scope,
		Environment: snap.env,
	}

	include := func(section string) bool {
		return scope == "all" || scope == section
	}

	if include("pipeline") || include("workspace") {
		registry := DefaultGuardrailRegistry()
		for i := range registry {
			if registry[i].Probe != nil {
				registry[i].Status, registry[i].Detail = registry[i].Probe(ctx, workspaceDir, snap)
			}
		}
		report.Guardrails = registry
	}

	if include("workflows") {
		report.Tools = DefaultToolCatalog()
		report.Workflows = DefaultWorkflowPlaybooks()
	}

	if include("last_run") {
		report.LastReceipt = opts.LastReceipt
		if opts.TracePath != "" {
			report.LastTrace = readLastExecutionTrace(opts.TracePath)
		}
	}

	return report
}

// ExplainHarness runs live introspection and formats the report as markdown, compact, or json.
func ExplainHarness(ctx context.Context, workspaceDir string, opts ExplainOptions) (string, error) {
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	switch scope {
	case "", "all", "pipeline", "workspace", "rules", "workflows", "last_run":
	default:
		return "", fmt.Errorf("invalid scope %q (valid: all, pipeline, workspace, rules, workflows, last_run)", opts.Scope)
	}

	format := strings.ToLower(strings.TrimSpace(opts.Format))
	switch format {
	case "", "markdown":
		format = "markdown"
	case "compact", "json", "mermaid", "html":
	default:
		return "", fmt.Errorf("invalid format %q (valid: markdown, compact, json, mermaid, html)", opts.Format)
	}

	report := BuildHarnessReport(ctx, workspaceDir, opts)
	switch format {
	case "json":
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data), nil
	case "compact":
		return formatHarnessCompact(report), nil
	case "mermaid":
		return formatHarnessMermaid(report), nil
	case "html":
		return formatHarnessHTML(report)
	default:
		return formatHarnessMarkdown(report), nil
	}
}

func formatHarnessMarkdown(r HarnessReport) string {
	var sb strings.Builder
	sb.WriteString("# gojig — Live Harness & Guardrails Report\n\n")
	sb.WriteString(fmt.Sprintf("**Workspace:** `%s` · **Scope:** `%s`\n\n", r.Environment.WorkspaceDir, r.Scope))

	show := func(section string) bool {
		return r.Scope == "all" || r.Scope == section
	}

	if show("workspace") {
		sb.WriteString("## 1. Live Workspace Environment\n\n")
		sb.WriteString("| Component | Live Status |\n| :--- | :--- |\n")
		for _, bin := range []string{"go", "gopls", "golangci-lint", "dlv", "gremlins", "git"} {
			icon := "✅"
			if strings.HasPrefix(r.Environment.Binaries[bin], "not found") {
				icon = "⚠️"
			}
			sb.WriteString(fmt.Sprintf("| `%s` | %s %s |\n", bin, icon, r.Environment.Binaries[bin]))
		}
		lintDesc := r.Environment.LintConfigSource
		if r.Environment.LintConfigSource == "embedded preset" {
			lintDesc = fmt.Sprintf("embedded preset `%s` (%s)", r.Environment.LintPreset, strings.Join(r.Environment.ActiveLinters, ", "))
		}
		sb.WriteString(fmt.Sprintf("| Linter config | %s |\n", lintDesc))
		sb.WriteString(fmt.Sprintf("| `.clef/*.go` rules | %d file(s), %d rule(s) |\n", len(r.Environment.RuleguardFiles), len(r.Environment.RuleguardRules)))
		if r.Environment.BaselinePresent {
			sb.WriteString(fmt.Sprintf("| Shrinking baseline | ✅ `.clef/baseline.json` (%d frozen legacy violation(s)) |\n", r.Environment.BaselineCount))
		} else {
			sb.WriteString("| Shrinking baseline | _none_ (run `go_baseline_snapshot` on legacy repos) |\n")
		}
		sb.WriteString(fmt.Sprintf("| Package DAG | %d package(s) |\n", r.Environment.PackageDAGCount))
		sb.WriteString(fmt.Sprintf("| Fuzz / Benchmark targets | %d `Fuzz*` · %d `Benchmark*` |\n", r.Environment.FuzzTargetCount, r.Environment.BenchmarkCount))
		sb.WriteString(fmt.Sprintf("| Inference & Router | SLM `%s` (`%s`) · Router: `%s` · Rule mode: `%s` · Human mode: `%v` |\n\n",
			r.Environment.SLMModel, r.Environment.SLMEndpoint, r.Environment.DecisionRouter, r.Environment.RuleInjectionMode, r.Environment.HumanMode))
	}

	if show("rules") {
		sb.WriteString("## 2. Active `.clef/*.go` Rules & Linter Policy\n\n")
		if len(r.Environment.RuleguardRules) == 0 {
			sb.WriteString("_No custom `.clef/*.go` ruleguard rules in this workspace yet. Use `go_mine_conventions` or `go_add_style_rule` to add them._\n\n")
		} else {
			for _, rule := range r.Environment.RuleguardRules {
				sb.WriteString(fmt.Sprintf("- %s\n", rule))
			}
			sb.WriteString("\n")
		}
	}

	if show("pipeline") && len(r.Guardrails) > 0 {
		sb.WriteString("## 3. Internal Pipeline & Guardrails Ladder\n\n")
		sb.WriteString("```mermaid\n")
		sb.WriteString(formatHarnessMermaid(r))
		sb.WriteString("```\n\n")
		var currentPhase HarnessPhase
		for _, g := range r.Guardrails {
			if g.Phase != currentPhase {
				currentPhase = g.Phase
				sb.WriteString(fmt.Sprintf("### %s\n\n| Order | Guardrail | Status | 0-Token | What It Protects | Live Detail |\n| :--- | :--- | :--- | :--- | :--- | :--- |\n", currentPhase))
			}
			zt := "no"
			if g.ZeroToken {
				zt = "yes"
			}
			sb.WriteString(fmt.Sprintf("| %d | **%s** | `%s` | %s | %s | %s |\n",
				g.Order, g.Name, g.Status, zt, g.WhatItProtects, g.Detail))
		}
		sb.WriteString("\n")
	}

	if show("workflows") && len(r.Workflows) > 0 {
		sb.WriteString("## 4. Ideal MCP Tool Workflows (Playbooks)\n\n")
		sb.WriteString("| Scenario | Ideal Tool Sequence | Why |\n| :--- | :--- | :--- |\n")
		for _, w := range r.Workflows {
			sb.WriteString(fmt.Sprintf("| **%s** | `%s` | %s |\n",
				w.Scenario, strings.Join(w.ToolChain, " -> "), w.Why))
		}
		sb.WriteString("\n### Usage Examples (CLI & MCP)\n\n")
		for _, w := range r.Workflows {
			sb.WriteString(fmt.Sprintf("- **%s**\n", w.Scenario))
			if w.CLIExample != "" {
				sb.WriteString(fmt.Sprintf("  - CLI: `%s`\n", w.CLIExample))
			}
			if w.MCPExample != "" {
				sb.WriteString(fmt.Sprintf("  - MCP: `%s`\n", w.MCPExample))
			}
		}
		sb.WriteString("\n### MCP Tool Catalog\n\n")
		for _, t := range r.Tools {
			sb.WriteString(fmt.Sprintf("- **`%s`** _(%s)_: %s\n", t.Name, t.Category, t.Purpose))
		}
		sb.WriteString("\n")
	}

	if show("last_run") {
		sb.WriteString("## 5. Last Verification Receipt\n\n")
		if r.LastReceipt != nil {
			sb.WriteString(r.LastReceipt.FormatMarkdown())
			sb.WriteString("\n")
		} else if r.LastTrace != nil {
			sb.WriteString(fmt.Sprintf("Last trace (`%s`): goal=%q · success=%v · rounds=%d · prompt_tokens=%d · output_tokens=%d · duration=%v\n\n",
				r.LastTrace.Mode, r.LastTrace.Goal, r.LastTrace.Success, r.LastTrace.VerificationRounds,
				r.LastTrace.TotalPromptTokens, r.LastTrace.TotalOutputTokens, r.LastTrace.TotalDuration))
		} else {
			sb.WriteString("_No verification run recorded in this session yet._\n\n")
		}
	}

	return sb.String()
}

func formatHarnessCompact(r HarnessReport) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("gojig(%s): lint=%s(preset=%s) clef_rules=%d baseline=%d dag=%d fuzz=%d bench=%d\n",
		filepath.Base(r.Environment.WorkspaceDir),
		r.Environment.LintConfigSource, r.Environment.LintPreset,
		len(r.Environment.RuleguardRules), r.Environment.BaselineCount,
		r.Environment.PackageDAGCount, r.Environment.FuzzTargetCount, r.Environment.BenchmarkCount))

	if len(r.Guardrails) > 0 {
		var active, inactive []string
		for _, g := range r.Guardrails {
			if g.Status == GuardrailActive {
				active = append(active, g.ID)
			} else {
				inactive = append(inactive, fmt.Sprintf("%s(%s)", g.ID, g.Status))
			}
		}
		sb.WriteString(fmt.Sprintf("active_guardrails[%d]: %s\n", len(active), strings.Join(active, ", ")))
		if len(inactive) > 0 {
			sb.WriteString(fmt.Sprintf("inactive_or_ondemand[%d]: %s\n", len(inactive), strings.Join(inactive, ", ")))
		}
	}

	if len(r.Workflows) > 0 {
		sb.WriteString("workflows:\n")
		for _, w := range r.Workflows {
			sb.WriteString(fmt.Sprintf("- %s: %s\n", w.ID, strings.Join(w.ToolChain, " -> ")))
		}
	}

	if r.LastReceipt != nil {
		sb.WriteString(r.LastReceipt.FormatCompact() + "\n")
	}
	return sb.String()
}

func readLastExecutionTrace(tracePath string) *ExecutionTrace {
	f, err := os.Open(tracePath)
	if err != nil {
		return nil
	}
	defer f.Close()

	var lastLine string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lastLine = line
		}
	}
	if lastLine == "" {
		return nil
	}
	var tr ExecutionTrace
	if err := json.Unmarshal([]byte(lastLine), &tr); err != nil {
		return nil
	}
	return &tr
}
