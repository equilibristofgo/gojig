package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// ProgressReporter is a function that reports progress during long-running tool execution
type ProgressReporter func(progress float64, total float64, message string)

type progressReporterKey struct{}

// VerifyFilter carries optional fast-iteration test filters for go_verify_and_autofix.
type VerifyFilter struct {
	TestRun string
	Pkg     string
}

type verifyFilterKey struct{}

// ContextWithVerifyFilter attaches optional test_run and pkg filters to ctx.
func ContextWithVerifyFilter(ctx context.Context, f VerifyFilter) context.Context {
	return context.WithValue(ctx, verifyFilterKey{}, f)
}

// GetVerifyFilter retrieves optional test_run and pkg filters from ctx.
func GetVerifyFilter(ctx context.Context) VerifyFilter {
	if f, ok := ctx.Value(verifyFilterKey{}).(VerifyFilter); ok {
		return f
	}
	return VerifyFilter{}
}

// ContextWithProgressReporter attaches a progress reporter to the context
func ContextWithProgressReporter(ctx context.Context, reporter ProgressReporter) context.Context {
	return context.WithValue(ctx, progressReporterKey{}, reporter)
}

// GetProgressReporter retrieves the progress reporter from context, or returns a no-op reporter
func GetProgressReporter(ctx context.Context) ProgressReporter {
	if rep, ok := ctx.Value(progressReporterKey{}).(ProgressReporter); ok && rep != nil {
		return rep
	}
	return func(progress, total float64, message string) {}
}

type WorkflowHandlers struct {
	ImplementFn         func(ctx context.Context, goal string) (string, error)
	PlanFn              func(ctx context.Context, goal string) (string, error)
	ApplyFn             func(ctx context.Context, planJSON string) (string, error)
	VerifyFn            func(ctx context.Context) (string, error)
	DebugFn             func(ctx context.Context, testName, file string, line int) (string, error)
	DiscoverFn          func(ctx context.Context, query string, limit int) (string, error)
	InspectFn           func(ctx context.Context, modulePath, query string, topK int) (string, error)
	RelativeFn          func(ctx context.Context, query, targetType string, limit int) (string, error)
	AddStyleRuleFn      func(ctx context.Context, linter, ruleguardName, ruleguardPattern, ruleguardWhere, ruleguardMessage, ruleguardFile, canonicalExample string) (string, error)
	LintPresetFn        func(ctx context.Context, preset string, writeConfig bool) (string, error)
	BaselineSnapshotFn  func(ctx context.Context) (string, error)
	MineConventionsFn   func(ctx context.Context, applyApproved []string, createBaseline bool) (string, error)
	ExplainHarnessFn    func(ctx context.Context, scope, format string) (string, error)
	DocNextSliceFn      func(ctx context.Context) (string, error)
	DocCommitSliceFn    func(ctx context.Context, answerJSON string, renderAntora bool) (string, error)
	DocAutoFn           func(ctx context.Context, outDir, moduleName string) (string, error)
	AnalyzeCoverageFn   func(ctx context.Context, pkgPattern string) (string, error)
	SQLTraceFn          func(ctx context.Context, upstream, pkgPattern, testRun, outPath string) (string, error)
	AuditContractsFn    func(ctx context.Context) (string, error)
	GenerateContractsFn func(ctx context.Context, enforceRules bool) (string, error)
	InitWorkspaceFn     func(ctx context.Context, includeRoo bool) (string, error)
	PreparePRFn         func(ctx context.Context, title string) (string, error)
	LearnStdlibFn       func(ctx context.Context, pkg, symbol string, depth int, direction string) (string, error)
	SearchStdlibFn      func(ctx context.Context, query string, limit int) (string, error)
	SearchRepoFn        func(ctx context.Context, repo, query string, limit int) (string, error)
}

type Server struct {
	workspaceDir string
	handlers     WorkflowHandlers
	outMu        sync.Mutex
	out          io.Writer
	phaseMu      sync.RWMutex
	activePhase  string
}

func normalizePhase(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "learning", "learn", "stdlib":
		return "learning"
	case "design", "contracts", "discover":
		return "design"
	case "build", "implement", "verify", "code", "test":
		return "build"
	case "delivery", "deliver", "docs", "pr", "ship":
		return "delivery"
	default:
		return "all"
	}
}

func phaseToolAllowlist(phase string) map[string]bool {
	switch normalizePhase(phase) {
	case "learning":
		return map[string]bool{
			"go_guide":            true,
			"go_set_phase":        true,
			"go_search_stdlib":    true,
			"go_search_repo":      true,
			"go_learn_stdlib":     true,
			"go_discover_package": true,
			"go_inspect_package":  true,
		}
	case "design":
		return map[string]bool{
			"go_guide":              true,
			"go_set_phase":          true,
			"go_discover_package":   true,
			"go_inspect_package":    true,
			"go_generate_contracts": true,
			"go_audit_contracts":    true,
		}
	case "build":
		return map[string]bool{
			"go_guide":                true,
			"go_set_phase":            true,
			"go_verify_and_autofix":   true,
			"go_analyze_coverage":     true,
			"go_sql_trace":            true,
			"go_search_relative_code": true,
			"go_debug_snapshot":       true,
			"go_add_style_rule":       true,
		}
	case "delivery":
		return map[string]bool{
			"go_guide":            true,
			"go_set_phase":        true,
			"go_doc_next_slice":   true,
			"go_doc_commit_slice": true,
			"go_doc_auto":         true,
			"go_audit_contracts":  true,
			"go_prepare_pr":       true,
		}
	default:
		return nil // nil => expose all tools
	}
}

func NewServerWithHandlers(workspaceDir string, handlers WorkflowHandlers) *Server {
	initPhase := normalizePhase(os.Getenv("GOJIG_MCP_PHASE"))
	return &Server{
		workspaceDir: workspaceDir,
		handlers:     handlers,
		activePhase:  initPhase,
	}
}

// SetPhase dynamically switches the active MCP tool phase and notifies the client via notifications/tools/list_changed.
func (s *Server) SetPhase(phase string) string {
	norm := normalizePhase(phase)
	s.phaseMu.Lock()
	s.activePhase = norm
	s.phaseMu.Unlock()
	s.SendToolsListChanged()
	return norm
}

// ActivePhase returns the currently active MCP tool phase ("design", "build", "delivery", or "all").
func (s *Server) ActivePhase() string {
	s.phaseMu.RLock()
	defer s.phaseMu.RUnlock()
	if s.activePhase == "" {
		return "all"
	}
	return s.activePhase
}

// SendToolsListChanged emits the standard MCP notifications/tools/list_changed event so IDEs reload the compact toolset.
func (s *Server) SendToolsListChanged() {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if s.out == nil {
		return
	}
	notif := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "notifications/tools/list_changed",
	}
	if data, err := json.Marshal(notif); err == nil {
		_, _ = s.out.Write(append(data, '\n'))
	}
}

// Legacy constructor for backward compatibility
func NewServer(workspaceDir string, executeFn func(ctx context.Context, goal string) (string, error)) *Server {
	return &Server{
		workspaceDir: workspaceDir,
		handlers: WorkflowHandlers{
			ImplementFn: executeFn,
		},
	}
}

func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	s.outMu.Lock()
	s.out = out
	s.outMu.Unlock()

	wireLogPath := os.Getenv("MCP_WIRE_LOG")
	logWire := func(dir string, payload []byte) {
		if wireLogPath == "" {
			return
		}
		if f, err := os.OpenFile(wireLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			_, _ = fmt.Fprintf(f, "%s %s\n", dir, string(payload))
			_ = f.Close()
		}
	}

	reader := bufio.NewReader(in)

	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		logWire("<<<", line)

		var req RPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}

		resp := s.handleRequest(ctx, req)
		if resp != nil {
			data, err := json.Marshal(resp)
			if err == nil {
				logWire(">>>", data)
				s.outMu.Lock()
				s.out.Write(append(data, '\n'))
				s.outMu.Unlock()
			}
		}
	}
}

// SendProgress transmits real-time progress notifications to the MCP client (e.g. Continue.dev, Cursor)
func (s *Server) SendProgress(progressToken interface{}, progress, total float64, message string) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if s.out == nil || progressToken == nil {
		return
	}

	params := map[string]interface{}{
		"progressToken": progressToken,
		"progress":      progress,
		"total":         total,
		"message":       message,
	}

	// 1. Standard MCP notification: notifications/progress
	notif := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "notifications/progress",
		"params":  params,
	}
	if data, err := json.Marshal(notif); err == nil {
		_, _ = s.out.Write(append(data, '\n'))
	}

	// 2. Also emit $/progress notification for LSP/Continue clients that expect $/progress
	lspNotif := map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "$/progress",
		"params":  params,
	}
	if data, err := json.Marshal(lspNotif); err == nil {
		_, _ = s.out.Write(append(data, '\n'))
	}
}

func (s *Server) handleRequest(ctx context.Context, req RPCRequest) *RPCResponse {
	if req.ID == nil {
		return nil
	}

	switch req.Method {
	case "ping":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{},
		}

	case "resources/list":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{"resources": []interface{}{}},
		}

	case "resources/templates/list":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{"resourceTemplates": []interface{}{}},
		}

	case "prompts/list":
		prompts := []map[string]interface{}{
			{
				"name":        "gojig_learn",
				"description": "Fase 0 (Aprendizaje): activa solo las tools de exploración (go_learn_stdlib, go_discover_package, go_inspect_package) y guía cómo mostrar Mermaid y enlaces vscode://.",
			},
			{
				"name":        "gojig_design",
				"description": "Fase 1 (Diseño & Contratos): activa solo las tools de diseño/contratos para ahorrar contexto y diseñar desde OpenAPI/AsyncAPI/SQL.",
			},
			{
				"name":        "gojig_build",
				"description": "Fase 2 (Implementación & Bucle Verde): activa solo las tools de verificación rápida (go build, vet, ruleguard, test -race) para trabajar 1 archivo por turno.",
			},
			{
				"name":        "gojig_harden",
				"description": "Fase 2b (Endurecimiento): revisa stubs vacíos, errores tragados (_, _ =), mutantes (gremlins) y contratos API/MQTT/SQL.",
			},
			{
				"name":        "gojig_deliver",
				"description": "Fase 3 (Documentación Viva & PR): activa las tools de Antora Reverse-MCP y go_prepare_pr con firma humana.",
			},
		}
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{"prompts": prompts},
		}

	case "prompts/get":
		var pParams struct {
			Name string `json:"name"`
		}
		pb, _ := json.Marshal(req.Params)
		_ = json.Unmarshal(pb, &pParams)
		promptText := buildPromptTemplate(pParams.Name)
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"description": fmt.Sprintf("GoJig phase workflow prompt: %s", pParams.Name),
				"messages": []map[string]interface{}{
					{
						"role": "user",
						"content": map[string]string{
							"type": "text",
							"text": promptText,
						},
					},
				},
			},
		}

	case "initialize":
		res := map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]interface{}{
				"tools": map[string]interface{}{
					"listChanged": true,
				},
				"prompts": map[string]interface{}{},
			},
			"serverInfo": map[string]string{
				"name":    "go-clef-agent",
				"version": "1.2.0",
			},
		}
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  res,
		}

	case "tools/list":
		tools := []map[string]interface{}{
			{
				"name":        "implement_go_feature",
				"description": "[Macro-Tool] Runs the full automated pipeline: Plan Impact -> Apply Changes -> Verify Diagnostics & Autofix.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"goal": map[string]interface{}{
							"type":        "string",
							"description": "The goal/feature to implement in the Go codebase",
						},
					},
					"required": []string{"goal"},
				},
			},
			{
				"name":        "go_plan_impact",
				"description": "[Phase 1: Read-Only] Uses Clef-Flash decision model and gopls LSP to inspect target symbols, files, and references without modifying any code.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"goal": map[string]interface{}{
							"type":        "string",
							"description": "The feature or modification to plan",
						},
					},
					"required": []string{"goal"},
				},
			},
			{
				"name":        "go_apply_feature",
				"description": "[Phase 2: Code Gen] Invokes Qwen Coder to generate and write the Go code modifications planned in Phase 1.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"plan": map[string]interface{}{
							"type":        "string",
							"description": "Optional JSON string of the plan from go_plan_impact. If empty, the active plan is used.",
						},
					},
				},
			},
			{
				"name":        "go_verify_and_autofix",
				"description": "[Phase 3: Verify & Heal] Runs go build, go vet, ruleguard (.clef/*.go), and go test -v -race with idle watchdog. Pass optional test_run and/or pkg for 2-second targeted iteration before running the full suite.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"test_run": map[string]interface{}{
							"type":        "string",
							"description": "Optional Go -run regex to run only matching tests during fast iteration (e.g. 'TestMyFeature'). Omit for full suite.",
						},
						"pkg": map[string]interface{}{
							"type":        "string",
							"description": "Optional Go package pattern to scope tests (e.g. './billing/...' or './notifications/...'). Omit for all packages.",
						},
					},
				},
			},
			{
				"name":        "go_debug_snapshot",
				"description": "[Debug / Runtime Context] Launches Delve (dlv) on tests with an ephemeral breakpoint, capturing local variables, arguments, and call stack in a single shot without blocking.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"test_name": map[string]interface{}{
							"type":        "string",
							"description": "The specific test name to debug (e.g. TestCreateTaskEmptyTitle).",
						},
						"file": map[string]interface{}{
							"type":        "string",
							"description": "Target source or test file path (e.g. service.go).",
						},
						"line": map[string]interface{}{
							"type":        "integer",
							"description": "Line number where the breakpoint should be set.",
						},
					},
					"required": []string{"file", "line"},
				},
			},
			{
				"name":        "go_discover_package",
				"description": "[Package Discovery] Discovers vetted open source Go libraries (Awesome-Go, GitHub, GitLab, Stdlib) for a specific capability with license and safety checks.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "The capability, domain, or library you are searching for (e.g. 'rate limiter', 'jwt authentication', 'sqlite')",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "Maximum number of library suggestions to return (default: 5)",
						},
					},
					"required": []string{"query"},
				},
			},
			{
				"name":        "go_inspect_package",
				"description": "[Level 2 AST Inspection] Ephemerally downloads a Go module, parses its AST signatures, and extracts the exact matching types/constructors for your goal.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"module_path": map[string]interface{}{
							"type":        "string",
							"description": "The canonical Go import/module path (e.g. 'go.uber.org/ratelimit' or 'github.com/golang-jwt/jwt/v5')",
						},
						"query": map[string]interface{}{
							"type":        "string",
							"description": "What specific capability or function you want to find inside the package (e.g. 'take token', 'parse jwt')",
						},
						"top_k": map[string]interface{}{
							"type":        "integer",
							"description": "Number of top matching exported symbols to extract (default: 3)",
						},
					},
					"required": []string{"module_path", "query"},
				},
			},
			{
				"name":        "go_search_relative_code",
				"description": "[Relative Proximity Search] Discovers functions, types, and helpers in your own workspace that share domain proximity or interact with a specific type.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "The action, utility, or logic you want to find in your workspace (e.g. 'parse date', 'save task')",
						},
						"target_type": map[string]interface{}{
							"type":        "string",
							"description": "Optional type or struct name to scope domain proximity (e.g. 'Task', 'User')",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "Maximum number of relative symbols to return (default: 5)",
						},
					},
					"required": []string{"query"},
				},
			},
			{
				"name":        "go_add_style_rule",
				"description": "[Style Harness] Adds a deterministic coding-style rule to .golangci.yml (standard linter) and/or .clef/rules.go (custom ruleguard AST rule) so future generations enforce it automatically.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"linter": map[string]interface{}{
							"type":        "string",
							"description": "Optional standard golangci-lint linter name to enable (e.g. 'errorlint', 'revive', 'bodyclose')",
						},
						"ruleguard_name": map[string]interface{}{
							"type":        "string",
							"description": "Optional custom ruleguard function name (e.g. 'noDirectTimeNow')",
						},
						"ruleguard_pattern": map[string]interface{}{
							"type":        "string",
							"description": "Ruleguard match pattern (e.g. 'time.Now()') required when ruleguard_name is set",
						},
						"ruleguard_where": map[string]interface{}{
							"type":        "string",
							"description": "Optional ruleguard Where(...) predicate expression (e.g. '!m.File().Name.Matches(\"_test.go$\")')",
						},
						"ruleguard_message": map[string]interface{}{
							"type":        "string",
							"description": "Diagnostic message reported when ruleguard_pattern matches",
						},
						"ruleguard_file": map[string]interface{}{
							"type":        "string",
							"description": "Optional filename inside .clef/ (defaults to 'rules.go', e.g. 'gof_strategy.go')",
						},
						"canonical_example": map[string]interface{}{
							"type":        "string",
							"description": "Optional relative path to a canonical exemplar file in the repo (e.g. 'alerting/provider/slack/slack.go') injected when this rule triggers",
						},
					},
				},
			},
			{
				"name":        "go_lint_preset",
				"description": "[Community Linter Baseline] Configures the embedded golangci-lint community preset (minimal, standard, strict, off) for repositories without a .golangci.yml.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"preset": map[string]interface{}{
							"type":        "string",
							"description": "Preset name: 'minimal', 'standard', 'strict', or 'off'",
						},
						"write_config": map[string]interface{}{
							"type":        "boolean",
							"description": "If true, writes a v2 .golangci.yml file; otherwise persists to .clef/lint_preset without touching .golangci.yml",
						},
					},
					"required": []string{"preset"},
				},
			},
			{
				"name":        "go_baseline_snapshot",
				"description": "[Shrinking Baseline] Snapshots existing golangci-lint and ruleguard violations into .clef/baseline.json so legacy debt does not block pipelines while new violations are blocked and resolved entries shrink automatically.",
				"inputSchema": map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
			},
			{
				"name":        "go_mine_conventions",
				"description": "[Git Convention Mining] Mines competing Go coding patterns from AST + Git history ('Git proposes, the human decides'). Optionally codifies approved proposal IDs into .clef/*.go and snapshots a shrinking baseline.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"apply_approved": map[string]interface{}{
							"type":        "array",
							"items":       map[string]interface{}{"type": "string"},
							"description": "Optional list of human-approved proposal IDs to codify into .clef/mined_conventions.go (omit to only propose)",
						},
						"create_baseline": map[string]interface{}{
							"type":        "boolean",
							"description": "When apply_approved is set, also snapshot existing legacy violations into .clef/baseline.json",
						},
					},
				},
			},
			{
				"name":        "go_explain_harness",
				"description": "[Live Introspection & Playbooks] Explains every internal guardrail active in this workspace (binaries, linter preset, .clef rules, shrinking baseline, fuzz/bench targets), recommended MCP tool workflows, and the last Phase 3 verification receipt.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"scope": map[string]interface{}{
							"type":        "string",
							"description": "Section to inspect: 'all' (default), 'pipeline', 'workspace', 'rules', 'workflows', or 'last_run'",
						},
						"format": map[string]interface{}{
							"type":        "string",
							"description": "Output format: 'markdown' (default, includes live Mermaid), 'compact' (token-efficient for LLMs), 'json', 'mermaid', or 'html' (self-contained visual guide)",
						},
					},
				},
			},
			{
				"name":        "go_doc_next_slice",
				"description": "[Living Docs Interview: Read-Only] Deterministically inspects the Go AST (0 tokens) and returns the next missing or stale package slice with exported symbols, detected AST traits, and targeted questions for the LLM to answer.",
				"inputSchema": map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
			},
			{
				"name":        "go_doc_commit_slice",
				"description": "[Living Docs Interview: Verify & Render] Validates the LLM's structured documentation answer against the live AST (dead-symbol check), persists .clef/doc_state.json, and renders Antora AsciiDoc (.adoc) pages and deterministic partials.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"answer_json": map[string]interface{}{
							"type":        "string",
							"description": "JSON object with slice_id, ast_hash, summary, answers (map of question_id -> answer), and optional usage_example.",
						},
						"render_antora": map[string]interface{}{
							"type":        "boolean",
							"description": "Whether to render/update the Antora AsciiDoc tree under docs/ (default: true).",
						},
					},
					"required": []string{"answer_json"},
				},
			},
			{
				"name":        "go_doc_auto",
				"description": "[Living Docs Batch Generator] Automatically documents all missing/stale Go packages via local SLM_ENDPOINT (JSON-constrained + dead-symbol self-heal) and renders Antora AsciiDoc docs in one call.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"out_dir": map[string]interface{}{
							"type":        "string",
							"description": "Antora output directory relative to workspace (default: 'docs').",
						},
						"module_name": map[string]interface{}{
							"type":        "string",
							"description": "Antora module name (default: 'ROOT'; e.g. 'tech' or 'tech-shop').",
						},
					},
				},
			},
			{
				"name":        "go_analyze_coverage",
				"description": "[Coverage Analysis: Read-Only, 0 Tokens] Runs go test -coverprofile across the workspace (or package pattern) and returns statement coverage % plus top uncovered code blocks (skipping generated.go).",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"pkg": map[string]interface{}{
							"type":        "string",
							"description": "Go package pattern (default: './...', e.g. './billing/...').",
						},
					},
				},
			},
			{
				"name":        "go_sql_trace",
				"description": "[DB E2E Debug Proxy: 0 Tokens] Starts an ephemeral transparent PostgreSQL v3 wire proxy, rewrites DATABASE_URL, runs target Go test(s), and returns exact SQL queries, bound params, SQLSTATE/constraint errors, N+1 patterns, slow queries, and uncommitted transactions.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"upstream": map[string]interface{}{
							"type":        "string",
							"description": "Upstream Postgres host:port (defaults to host:port from DATABASE_URL or 127.0.0.1:5432).",
						},
						"pkg": map[string]interface{}{
							"type":        "string",
							"description": "Go package pattern to test (default: './...').",
						},
						"test_run": map[string]interface{}{
							"type":        "string",
							"description": "Optional -run regex filter for go test (e.g. 'TestReceiveReturn').",
						},
						"out_path": map[string]interface{}{
							"type":        "string",
							"description": "Optional JSONL output path to persist captured SQL events.",
						},
					},
				},
			},
			{
				"name":        "go_audit_contracts",
				"description": "[Contracts, Security & Perf Audit: Read-Only, 0 Tokens] Audits OpenAPI 3.x route drift, database/sql injection & rows.Close() safety, hardcoded secrets, and benchmark regressions.",
				"inputSchema": map[string]interface{}{
					"type":       "object",
					"properties": map[string]interface{}{},
				},
			},
			{
				"name":        "go_generate_contracts",
				"description": "[Contract-First Codegen: 0 Tokens] Runs deterministic code generation from openapi.yaml (oapi-codegen/go generate) and sqlc.yaml (sqlc generate), and optionally writes .clef/contract_first.go ruleguard walls forcing API/SQL changes through specs first.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"enforce_rules": map[string]interface{}{
							"type":        "boolean",
							"description": "If true, writes .clef/contract_first.go ruleguard rules blocking handwritten HandleFunc and raw database/sql calls.",
						},
					},
				},
			},
			{
				"name":        "go_init_workspace",
				"description": "[New Repo Quickstart: 0 Tokens] Non-destructively bootstraps gojig in a Go repository: configures Continue by default, optionally configures Roo Code, sets the default lint preset, and generates .clef/repo-map.md.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"include_roo": map[string]interface{}{
							"type":        "boolean",
							"description": "Also create .roo/mcp.json when true.",
						},
					},
				},
			},
			{
				"name":        "go_prepare_pr",
				"description": "[Verified PR Delivery: Read-Only, 0 Tokens] Runs go vet, go test -race, secret scan, and living-docs freshness gate to draft an evidence-backed Pull Request (always requires human sign-off; never auto-pushes).",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"title": map[string]interface{}{
							"type":        "string",
							"description": "Optional conventional PR title hint (e.g. 'fix(storage): map sql.ErrNoRows').",
						},
					},
				},
			},
			{
				"name":        "go_search_stdlib",
				"description": "[Learning: Read-Only, 0 Tokens] Fast BM25 search over core Go stdlib packages (including unexported runtime/ helpers like makechan/chansend/newproc). Returns clickable vscode://file links and a NEXT_STEP for go_learn_stdlib.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "Concept or keyword to search in Go stdlib (e.g. 'channels', 'goroutines', 'graceful shutdown').",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "Maximum number of results (default 10, max 25).",
						},
					},
					"required": []string{"query"},
				},
			},
			{
				"name":        "go_search_repo",
				"description": "[Learning: Read-Only, 0 Tokens] Clones a GitHub repo (--depth 1) into ~/.cache/gojig/repos and runs fast BM25 search across its .go (including *_test.go) and .md files. Returns clickable vscode://file links and a NEXT_STEP for go_learn_stdlib.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"repo": map[string]interface{}{
							"type":        "string",
							"description": "GitHub repository (e.g. 'quii/learn-go-with-tests' or 'https://github.com/quii/learn-go-with-tests').",
						},
						"query": map[string]interface{}{
							"type":        "string",
							"description": "Concept or keyword to search inside the repo (e.g. 'channels', 'concurrency', 'waitgroup').",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": "Maximum number of results (default 10, max 25).",
						},
					},
					"required": []string{"repo", "query"},
				},
			},
			{
				"name":        "go_learn_stdlib",
				"description": "[Learning: Read-Only, 0 Tokens] Parses a Go standard library package from GOROOT/src using go/ast and returns a compact Mermaid call-hierarchy diagram plus clickable file:// links.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"pkg": map[string]interface{}{
							"type":        "string",
							"description": "Go stdlib package path (e.g. 'net/http', 'context', 'io').",
						},
						"symbol": map[string]interface{}{
							"type":        "string",
							"description": "Entry-point function or method (e.g. 'Server.Shutdown' or 'WithCancel').",
						},
						"depth": map[string]interface{}{
							"type":        "integer",
							"description": "BFS call-graph depth (default 2, max 3).",
						},
						"direction": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"down", "up", "both"},
							"description": "Traversal direction: 'down' (callees, default), 'up' (callers), or 'both'.",
						},
					},
					"required": []string{"pkg"},
				},
			},
			{
				"name":        "go_set_phase",
				"description": "[Dynamic Context Router] Switches the active MCP tool phase ('learning', 'design', 'build', 'delivery', 'all') and emits notifications/tools/list_changed so small local LLMs load only ~5-6 schemas instead of 21 (~70% schema token savings).",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"phase": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"learning", "design", "build", "delivery", "all"},
							"description": "Target development phase: 'learning' (stdlib AST/Mermaid), 'design' (contracts/discovery), 'build' (verify/debug/rules), 'delivery' (docs/PR), or 'all'.",
						},
					},
					"required": []string{"phase"},
				},
			},
			{
				"name":        "go_guide",
				"description": "[Natural-Language Router — 0 LLM tokens] Describe what you want to do in plain Spanish or English (e.g. 'diseñar saga con openapi', 'verificar tests y deadlocks', 'generar docs y PR'). Automatically activates the optimal MCP phase and returns exact next steps.",
				"inputSchema": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"intent": map[string]interface{}{
							"type":        "string",
							"description": "Plain-language goal or question from the developer.",
						},
					},
					"required": []string{"intent"},
				},
			},
		}
		if allow := phaseToolAllowlist(s.ActivePhase()); allow != nil {
			filtered := make([]map[string]interface{}, 0, len(allow))
			for _, t := range tools {
				if name, _ := t["name"].(string); allow[name] {
					filtered = append(filtered, t)
				}
			}
			tools = filtered
		}
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{"tools": tools},
		}

	case "tools/call":
		var params struct {
			Name      string                 `json:"name"`
			Arguments map[string]interface{} `json:"arguments"`
			Meta      struct {
				ProgressToken interface{} `json:"progressToken"`
			} `json:"_meta"`
		}
		paramBytes, _ := json.Marshal(req.Params)
		_ = json.Unmarshal(paramBytes, &params)

		toolCtx := ctx
		if params.Meta.ProgressToken != nil {
			token := params.Meta.ProgressToken
			s.SendProgress(token, 0.05, 1.0, fmt.Sprintf("Iniciando herramienta '%s'...", params.Name))
			reporter := func(progress, total float64, message string) {
				s.SendProgress(token, progress, total, message)
			}
			toolCtx = ContextWithProgressReporter(ctx, reporter)
		}

		var output string
		var err error
		startedAt := time.Now()

		switch params.Name {
		case "implement_go_feature":
			goal, _ := params.Arguments["goal"].(string)
			if s.handlers.ImplementFn != nil {
				output, err = s.handlers.ImplementFn(toolCtx, goal)
			} else {
				err = fmt.Errorf("implement_go_feature handler not configured")
			}

		case "go_plan_impact":
			goal, _ := params.Arguments["goal"].(string)
			if s.handlers.PlanFn != nil {
				output, err = s.handlers.PlanFn(toolCtx, goal)
			} else {
				err = fmt.Errorf("go_plan_impact handler not configured")
			}

		case "go_apply_feature":
			planStr, _ := params.Arguments["plan"].(string)
			if s.handlers.ApplyFn != nil {
				output, err = s.handlers.ApplyFn(toolCtx, planStr)
			} else {
				err = fmt.Errorf("go_apply_feature handler not configured")
			}

		case "go_verify_and_autofix":
			testRun, _ := params.Arguments["test_run"].(string)
			pkgFilter, _ := params.Arguments["pkg"].(string)
			if testRun != "" || pkgFilter != "" {
				toolCtx = ContextWithVerifyFilter(toolCtx, VerifyFilter{
					TestRun: strings.TrimSpace(testRun),
					Pkg:     strings.TrimSpace(pkgFilter),
				})
			}
			if s.handlers.VerifyFn != nil {
				output, err = s.handlers.VerifyFn(toolCtx)
			} else {
				err = fmt.Errorf("go_verify_and_autofix handler not configured")
			}

		case "go_debug_snapshot":
			testName, _ := params.Arguments["test_name"].(string)
			file, _ := params.Arguments["file"].(string)
			var line int
			if lineVal, ok := params.Arguments["line"].(float64); ok {
				line = int(lineVal)
			} else if lineVal, ok := params.Arguments["line"].(int); ok {
				line = lineVal
			}

			if s.handlers.DebugFn != nil {
				output, err = s.handlers.DebugFn(toolCtx, testName, file, line)
			} else {
				err = fmt.Errorf("go_debug_snapshot handler not configured")
			}

		case "go_discover_package":
			query, _ := params.Arguments["query"].(string)
			limit := 5
			if limVal, ok := params.Arguments["limit"].(float64); ok && limVal > 0 {
				limit = int(limVal)
			} else if limVal, ok := params.Arguments["limit"].(int); ok && limVal > 0 {
				limit = limVal
			}

			if s.handlers.DiscoverFn != nil {
				output, err = s.handlers.DiscoverFn(toolCtx, query, limit)
			} else {
				err = fmt.Errorf("go_discover_package handler not configured")
			}

		case "go_inspect_package":
			modPath, _ := params.Arguments["module_path"].(string)
			query, _ := params.Arguments["query"].(string)
			topK := 3
			if kVal, ok := params.Arguments["top_k"].(float64); ok && kVal > 0 {
				topK = int(kVal)
			} else if kVal, ok := params.Arguments["top_k"].(int); ok && kVal > 0 {
				topK = kVal
			}

			if s.handlers.InspectFn != nil {
				output, err = s.handlers.InspectFn(toolCtx, modPath, query, topK)
			} else {
				err = fmt.Errorf("go_inspect_package handler not configured")
			}

		case "go_search_relative_code":
			query, _ := params.Arguments["query"].(string)
			targetType, _ := params.Arguments["target_type"].(string)
			limit := 5
			if limVal, ok := params.Arguments["limit"].(float64); ok && limVal > 0 {
				limit = int(limVal)
			} else if limVal, ok := params.Arguments["limit"].(int); ok && limVal > 0 {
				limit = limVal
			}

			if s.handlers.RelativeFn != nil {
				output, err = s.handlers.RelativeFn(toolCtx, query, targetType, limit)
			} else {
				err = fmt.Errorf("go_search_relative_code handler not configured")
			}

		case "go_add_style_rule":
			if s.handlers.AddStyleRuleFn == nil {
				err = fmt.Errorf("go_add_style_rule handler not configured")
			} else {
				linter, _ := params.Arguments["linter"].(string)
				rgName, _ := params.Arguments["ruleguard_name"].(string)
				rgPattern, _ := params.Arguments["ruleguard_pattern"].(string)
				rgWhere, _ := params.Arguments["ruleguard_where"].(string)
				rgMsg, _ := params.Arguments["ruleguard_message"].(string)
				rgFile, _ := params.Arguments["ruleguard_file"].(string)
				canonEx, _ := params.Arguments["canonical_example"].(string)
				output, err = s.handlers.AddStyleRuleFn(toolCtx, linter, rgName, rgPattern, rgWhere, rgMsg, rgFile, canonEx)
			}

		case "go_lint_preset":
			if s.handlers.LintPresetFn == nil {
				err = fmt.Errorf("go_lint_preset handler not configured")
			} else {
				preset, _ := params.Arguments["preset"].(string)
				writeCfg, _ := params.Arguments["write_config"].(bool)
				output, err = s.handlers.LintPresetFn(toolCtx, preset, writeCfg)
			}

		case "go_baseline_snapshot":
			if s.handlers.BaselineSnapshotFn == nil {
				err = fmt.Errorf("go_baseline_snapshot handler not configured")
			} else {
				output, err = s.handlers.BaselineSnapshotFn(toolCtx)
			}

		case "go_mine_conventions":
			if s.handlers.MineConventionsFn == nil {
				err = fmt.Errorf("go_mine_conventions handler not configured")
			} else {
				var approved []string
				if rawList, ok := params.Arguments["apply_approved"].([]interface{}); ok {
					for _, item := range rawList {
						if s, ok := item.(string); ok && s != "" {
							approved = append(approved, s)
						}
					}
				}
				createBaseline, _ := params.Arguments["create_baseline"].(bool)
				output, err = s.handlers.MineConventionsFn(toolCtx, approved, createBaseline)
			}

		case "go_explain_harness":
			if s.handlers.ExplainHarnessFn == nil {
				err = fmt.Errorf("go_explain_harness handler not configured")
			} else {
				scope, _ := params.Arguments["scope"].(string)
				format, _ := params.Arguments["format"].(string)
				output, err = s.handlers.ExplainHarnessFn(toolCtx, scope, format)
			}

		case "go_doc_next_slice":
			if s.handlers.DocNextSliceFn == nil {
				err = fmt.Errorf("go_doc_next_slice handler not configured")
			} else {
				output, err = s.handlers.DocNextSliceFn(toolCtx)
			}

		case "go_doc_commit_slice":
			if s.handlers.DocCommitSliceFn == nil {
				err = fmt.Errorf("go_doc_commit_slice handler not configured")
			} else {
				answerJSON, _ := params.Arguments["answer_json"].(string)
				renderAntora := true
				if v, ok := params.Arguments["render_antora"].(bool); ok {
					renderAntora = v
				}
				output, err = s.handlers.DocCommitSliceFn(toolCtx, answerJSON, renderAntora)
			}

		case "go_doc_auto":
			if s.handlers.DocAutoFn == nil {
				err = fmt.Errorf("go_doc_auto handler not configured")
			} else {
				outDir, _ := params.Arguments["out_dir"].(string)
				moduleName, _ := params.Arguments["module_name"].(string)
				output, err = s.handlers.DocAutoFn(toolCtx, outDir, moduleName)
			}

		case "go_analyze_coverage":
			if s.handlers.AnalyzeCoverageFn == nil {
				err = fmt.Errorf("go_analyze_coverage handler not configured")
			} else {
				pkg, _ := params.Arguments["pkg"].(string)
				output, err = s.handlers.AnalyzeCoverageFn(toolCtx, pkg)
			}

		case "go_sql_trace":
			if s.handlers.SQLTraceFn == nil {
				err = fmt.Errorf("go_sql_trace handler not configured")
			} else {
				upstream, _ := params.Arguments["upstream"].(string)
				pkg, _ := params.Arguments["pkg"].(string)
				testRun, _ := params.Arguments["test_run"].(string)
				outPath, _ := params.Arguments["out_path"].(string)
				output, err = s.handlers.SQLTraceFn(toolCtx, upstream, pkg, testRun, outPath)
			}

		case "go_audit_contracts":
			if s.handlers.AuditContractsFn == nil {
				err = fmt.Errorf("go_audit_contracts handler not configured")
			} else {
				output, err = s.handlers.AuditContractsFn(toolCtx)
			}

		case "go_generate_contracts":
			if s.handlers.GenerateContractsFn == nil {
				err = fmt.Errorf("go_generate_contracts handler not configured")
			} else {
				enforce, _ := params.Arguments["enforce_rules"].(bool)
				output, err = s.handlers.GenerateContractsFn(toolCtx, enforce)
			}

		case "go_init_workspace":
			if s.handlers.InitWorkspaceFn == nil {
				err = fmt.Errorf("go_init_workspace handler not configured")
			} else {
				includeRoo, _ := params.Arguments["include_roo"].(bool)
				output, err = s.handlers.InitWorkspaceFn(toolCtx, includeRoo)
			}

		case "go_prepare_pr":
			if s.handlers.PreparePRFn == nil {
				err = fmt.Errorf("go_prepare_pr handler not configured")
			} else {
				title, _ := params.Arguments["title"].(string)
				output, err = s.handlers.PreparePRFn(toolCtx, title)
			}

		case "go_search_stdlib":
			if s.handlers.SearchStdlibFn == nil {
				err = fmt.Errorf("go_search_stdlib handler not configured")
			} else {
				query, _ := params.Arguments["query"].(string)
				limit := 10
				if l, ok := params.Arguments["limit"].(float64); ok && l > 0 {
					limit = int(l)
				}
				output, err = s.handlers.SearchStdlibFn(toolCtx, query, limit)
			}

		case "go_search_repo":
			if s.handlers.SearchRepoFn == nil {
				err = fmt.Errorf("go_search_repo handler not configured")
			} else {
				repo, _ := params.Arguments["repo"].(string)
				query, _ := params.Arguments["query"].(string)
				limit := 10
				if l, ok := params.Arguments["limit"].(float64); ok && l > 0 {
					limit = int(l)
				}
				output, err = s.handlers.SearchRepoFn(toolCtx, repo, query, limit)
			}

		case "go_learn_stdlib":
			if s.handlers.LearnStdlibFn == nil {
				err = fmt.Errorf("go_learn_stdlib handler not configured")
			} else {
				pkg, _ := params.Arguments["pkg"].(string)
				symbol, _ := params.Arguments["symbol"].(string)
				direction, _ := params.Arguments["direction"].(string)
				depth := 2
				if d, ok := params.Arguments["depth"].(float64); ok && d > 0 {
					depth = int(d)
				}
				output, err = s.handlers.LearnStdlibFn(toolCtx, pkg, symbol, depth, direction)
			}

		case "go_set_phase":
			phase, _ := params.Arguments["phase"].(string)
			active := s.SetPhase(phase)
			output = formatPhaseActivation(active)

		case "go_guide":
			intent, _ := params.Arguments["intent"].(string)
			recommended := inferPhaseFromIntent(intent)
			active := s.SetPhase(recommended)
			output = formatNaturalGuide(intent, active)

		default:
			return &RPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error: &RPCError{
					Code:    -32601,
					Message: fmt.Sprintf("tool '%s' not found", params.Name),
				},
			}
		}

		if params.Meta.ProgressToken != nil && err == nil {
			s.SendProgress(params.Meta.ProgressToken, 1.0, 1.0, fmt.Sprintf("Herramienta '%s' completada con éxito.", params.Name))
		}

		isError := false
		if err != nil {
			isError = true
			output = fmt.Sprintf("Tool error: %v", err)
		}

		writeDiagnosticEvent("tool_call", map[string]any{
			"tool":       params.Name,
			"elapsed_ms": time.Since(startedAt).Milliseconds(),
			"ok":         !isError,
		})

		toolRes := map[string]interface{}{
			"content": []map[string]string{
				{
					"type": "text",
					"text": output,
				},
			},
			"isError": isError,
		}
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  toolRes,
		}

	default:
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &RPCError{
				Code:    -32601,
				Message: fmt.Sprintf("method '%s' not found", req.Method),
			},
		}
	}
}
