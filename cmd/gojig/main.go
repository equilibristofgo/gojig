package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/equilibristofgo/gojig/internal/agent"
	"github.com/equilibristofgo/gojig/internal/decision"
	"github.com/equilibristofgo/gojig/internal/lsp"
	"github.com/equilibristofgo/gojig/internal/mcp"
	"github.com/equilibristofgo/gojig/internal/metrics"
	"github.com/equilibristofgo/gojig/internal/slm"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error getting working directory: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	var goalFlag string
	var workspaceFlag string
	var discoverFlag string
	var inspectFlag string
	var relativeFlag string
	var targetTypeFlag string
	var serveMCPFlag bool
	var vanillaFlag bool
	var humanFlag bool
	var traceFileFlag string
	var ruleModeFlag string
	var lintPresetFlag string
	var baselineSnapshotFlag bool
	var mineConventionsFlag bool
	var abSummaryFlag string
	flag.StringVar(&goalFlag, "goal", "", "Goal / instruction for the agent")
	flag.StringVar(&workspaceFlag, "workspace", "", "Path to the target Go workspace (defaults to current directory)")
	flag.StringVar(&discoverFlag, "discover", "", "Search vetted Go libraries for a capability (e.g. -discover 'rate limiter')")
	flag.StringVar(&inspectFlag, "inspect-pkg", "", "Inspect external package AST and extract stubs (e.g. -inspect-pkg 'go.uber.org/ratelimit')")
	flag.StringVar(&relativeFlag, "relative", "", "Search relative code in workspace (e.g. -relative 'create task')")
	flag.StringVar(&targetTypeFlag, "target-type", "", "Type to scope relative search (e.g. -target-type 'Task')")
	flag.BoolVar(&serveMCPFlag, "serve-mcp", false, "Run as an MCP stdio server for Continue / AI agents")
	flag.BoolVar(&vanillaFlag, "vanilla", false, "Run in vanilla mode (direct whole-file LLM prompt without LSP/Delve surgical context)")
	flag.BoolVar(&humanFlag, "human", false, "Run in Human LLM mode (developer manually applies changes using surgical prompt, 0 Qwen tokens)")
	flag.StringVar(&traceFileFlag, "trace-file", "", "Path to output JSONL execution trace for auditing human vs Qwen diffs")
	flag.StringVar(&ruleModeFlag, "rule-mode", "zero-token", "Rule injection mode for A/B benchmarking: zero-token, full-dsl, or one-liner")
	flag.StringVar(&lintPresetFlag, "lint-preset", "", "Set workspace community golangci-lint preset (minimal, standard, strict, off)")
	flag.BoolVar(&baselineSnapshotFlag, "baseline-snapshot", false, "Snapshot current lint/ruleguard violations into .clef/baseline.json (shrinking baseline)")
	flag.BoolVar(&mineConventionsFlag, "mine-conventions", false, "Mine competing Go conventions from AST + Git history and print JSON proposals")
	flag.StringVar(&abSummaryFlag, "ab-summary", "", "Summarize an A/B benchmark JSONL trace file as a Markdown comparison table")
	flag.Parse()

	var realStdout *os.File
	if serveMCPFlag {
		realStdout = os.Stdout
		os.Stdout = os.Stderr
	}

	targetWorkspace := filepath.Clean(cwd)
	if workspaceFlag != "" {
		targetWorkspace = filepath.Clean(workspaceFlag)
	}

	// Fast zero-LLM CLI subcommands (do not require gopls or LLM server)
	if abSummaryFlag != "" {
		summaries, err := agent.SummarizeTracesJSONL(abSummaryFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ A/B summary error: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(agent.FormatABSummaryMarkdown(summaries))
		return
	}
	if lintPresetFlag != "" {
		msg, err := agent.SetLintPreset(targetWorkspace, lintPresetFlag, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Lint preset error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("✅", msg)
		return
	}
	if baselineSnapshotFlag {
		_, msg, err := agent.SnapshotBaseline(ctx, targetWorkspace)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Baseline snapshot error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("✅", msg)
		return
	}
	if mineConventionsFlag {
		report, err := agent.MineConventions(ctx, targetWorkspace)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Convention mining error: %v\n", err)
			os.Exit(1)
		}
		out, err := agent.FormatConventionReportJSON(report)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Format error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(out)
		return
	}

	fmt.Println("=============================================================")
	if vanillaFlag {
		fmt.Println("🧪 Benchmark: Vanilla Mode (Direct whole-file LLM prompt)")
	} else {
		fmt.Println("🚀 gojig — Deterministic Agent Harness for Go (gopls + Delve + Linters + Local LLM)")
	}
	fmt.Println("=============================================================")

	// 1. Initialize Clients
	slmEndpoint := os.Getenv("SLM_ENDPOINT")
	if slmEndpoint == "" {
		slmEndpoint = "http://localhost:8000/v3/chat/completions"
	}
	slmModel := os.Getenv("SLM_MODEL")
	if slmModel == "" {
		slmModel = "qwen2.5-coder:7b"
	}
	slmClient := slm.NewQwenCoderClient(slmEndpoint, slmModel)

	clefEndpoint := strings.TrimSpace(os.Getenv("CLEF_ENDPOINT"))
	var decisionClient *decision.ClefClient
	switch strings.ToLower(clefEndpoint) {
	case "", "qwen", "slm", "off", "disabled", "none":
		// Default to primary SLM for lightweight routing choices (saves ~6.8 GB VRAM on 12 GB GPUs)
		decisionClient = decision.NewOpenAIDecisionClient(slmEndpoint, slmModel)
		fmt.Printf("🧠 Decision Router: %s (%s)\n", slmModel, slmEndpoint)
	default:
		decisionClient = decision.NewClefClient(clefEndpoint)
		fmt.Printf("🧠 Decision Router: %s\n", clefEndpoint)
	}

	// 2. Start gopls LSP client (if not vanilla)
	var lspClient *lsp.GoplsMCPClient
	if !vanillaFlag {
		fmt.Println("🔌 Starting gopls LSP client...")
		lspClient, err = lsp.StartGoplsMCP(ctx, targetWorkspace)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Failed to start gopls LSP: %v\n", err)
			os.Exit(1)
		}
		defer lspClient.Close()
		fmt.Println("✅ Connected to gopls LSP server.")
	}

	orchestrator := agent.NewOrchestrator(lspClient, decisionClient, slmClient, targetWorkspace)
	if humanFlag {
		orchestrator.SetHumanMode(true)
	}
	if traceFileFlag != "" {
		orchestrator.SetTracePath(traceFileFlag)
	} else if envTrace := os.Getenv("CLEF_TRACE_FILE"); envTrace != "" {
		orchestrator.SetTracePath(envTrace)
	}
	parsedRuleMode, err := agent.ParseRuleInjectionMode(ruleModeFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Invalid -rule-mode: %v\n", err)
		os.Exit(1)
	}
	orchestrator.SetRuleMode(parsedRuleMode)

	if serveMCPFlag {
		fmt.Fprintf(os.Stderr, "🚀 [MCP SERVER] gojig listening on stdio (workspace: %s)...\n", targetWorkspace)
		handlers := mcp.WorkflowHandlers{
			ImplementFn: orchestrator.RunGoalWithSummary,
			PlanFn:      orchestrator.PlanImpactJSON,
			ApplyFn:     orchestrator.ApplyFeatureFromPlan,
			VerifyFn:    orchestrator.VerifyAndAutofixSummary,
			DebugFn:     orchestrator.DebugSnapshot,
			DiscoverFn:  orchestrator.DiscoverPackages,
			InspectFn:   orchestrator.InspectPackage,
			RelativeFn:  orchestrator.SearchRelativeCode,
			AddStyleRuleFn: func(ctx context.Context, linter, rgName, rgPattern, rgWhere, rgMsg, rgFile, canonicalExample string) (string, error) {
				return agent.AddStyleRule(targetWorkspace, agent.StyleRuleRequest{
					Linter:           linter,
					RuleguardName:    rgName,
					RuleguardPattern: rgPattern,
					RuleguardWhere:   rgWhere,
					RuleguardMessage: rgMsg,
					RuleguardFile:    rgFile,
					CanonicalExample: canonicalExample,
				})
			},
			LintPresetFn: func(ctx context.Context, preset string, writeConfig bool) (string, error) {
				return agent.SetLintPreset(targetWorkspace, preset, writeConfig)
			},
			BaselineSnapshotFn: func(ctx context.Context) (string, error) {
				_, summary, err := agent.SnapshotBaseline(ctx, targetWorkspace)
				return summary, err
			},
			MineConventionsFn: func(ctx context.Context, applyApproved []string, createBaseline bool) (string, error) {
				report, err := agent.MineConventions(ctx, targetWorkspace)
				if err != nil {
					return "", err
				}
				if len(applyApproved) > 0 {
					return agent.ApplyConventionProposals(ctx, targetWorkspace, report, applyApproved, createBaseline)
				}
				return agent.FormatConventionReportJSON(report)
			},
		}
		server := mcp.NewServerWithHandlers(targetWorkspace, handlers)
		if err := server.ServeStdio(ctx, os.Stdin, realStdout); err != nil {
			fmt.Fprintf(os.Stderr, "MCP server error: %v\n", err)
		}
		fmt.Fprint(os.Stderr, metrics.DefaultTracker.FormatSummary())
		return
	}

	if discoverFlag != "" {
		fmt.Printf("🔍 [PACKAGE DISCOVERY] Searching vetted Go libraries for: '%s'...\n\n", discoverFlag)
		reportJSON, err := orchestrator.DiscoverPackages(ctx, discoverFlag, 5)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Discovery error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(reportJSON)
		return
	}

	if inspectFlag != "" {
		fmt.Printf("🔬 [PACKAGE INSPECTOR] Ephemerally inspecting AST of: '%s'...\n\n", inspectFlag)
		query := goalFlag
		if query == "" {
			query = inspectFlag
		}
		reportJSON, err := orchestrator.InspectPackage(ctx, inspectFlag, query, 3)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Inspection error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(reportJSON)
		return
	}

	if relativeFlag != "" {
		fmt.Printf("🧭 [RELATIVE CODE SEARCH] Searching workspace for: '%s' (type: '%s')...\n\n", relativeFlag, targetTypeFlag)
		reportJSON, err := orchestrator.SearchRelativeCode(ctx, relativeFlag, targetTypeFlag, 5)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Relative search error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(reportJSON)
		return
	}

	goal := "Add an Age int field to User and validate in Create that Age is at least 18."
	if goalFlag != "" {
		goal = goalFlag
	}

	var runErr error
	if vanillaFlag {
		runErr = agent.RunVanillaBaseline(ctx, slmClient, targetWorkspace, goal)
	} else {
		runErr = orchestrator.RunGoal(ctx, goal)
	}

	// Print Telemetry & Token Consumption Report
	fmt.Print(metrics.DefaultTracker.FormatSummary())

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "\n❌ Agent failed: %v\n", runErr)
		os.Exit(1)
	}

	fmt.Println("\n🎉 [SUCCESS] Pipeline completed successfully!")
	fmt.Println("=============================================================")
}

