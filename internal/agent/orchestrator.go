package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"go/ast"
	"go/parser"
	"go/token"

	"github.com/equilibristofgo/gojig/internal/decision"
	"github.com/equilibristofgo/gojig/internal/debug"
	"github.com/equilibristofgo/gojig/internal/embeddings"
	"github.com/equilibristofgo/gojig/internal/lsp"
	"github.com/equilibristofgo/gojig/internal/mcp"
	"github.com/equilibristofgo/gojig/internal/metrics"
	"github.com/equilibristofgo/gojig/internal/pkgs"
	"github.com/equilibristofgo/gojig/internal/slm"
)

type PlanAction string

const (
	ActionCreateNewFile  PlanAction = "create_new_file"
	ActionModifyExisting PlanAction = "modify_existing_code"
	ActionRenameSymbol   PlanAction = "refactor_rename"
)

// ImpactPlan encapsulates Phase 1 (Discovery & Planning without writing code)
type ImpactPlan struct {
	Goal                string             `json:"goal"`
	Action              PlanAction         `json:"action"`
	ActionProbabilities map[string]float64 `json:"action_probabilities"`
	TargetFile          string             `json:"target_file"`
	TargetSymbol        string             `json:"target_symbol,omitempty"`
	ReferencingFiles    []string           `json:"referencing_files,omitempty"`
	Summary             string             `json:"summary"`

	// Backward-compatibility fields
	ModelFile           string             `json:"model_file,omitempty"`
	ServiceFile         string             `json:"service_file,omitempty"`
	SymbolProbabilities map[string]float64 `json:"symbol_probabilities,omitempty"`
	FirstFileToEdit     string             `json:"first_file_to_edit,omitempty"`
}

type Orchestrator struct {
	mcpClient      *lsp.GoplsMCPClient
	decisionClient *decision.ClefClient
	slmClient      *slm.QwenCoderClient
	workspaceDir   string
	lastPlan       *ImpactPlan
	currentTx      *Transaction
	humanMode      bool
	autoCommit     bool
	tracePath      string
	ruleMode       RuleInjectionMode
	lastReceipt    *VerificationReceipt
}

func NewOrchestrator(
	mcpClient *lsp.GoplsMCPClient,
	decisionClient *decision.ClefClient,
	slmClient *slm.QwenCoderClient,
	workspaceDir string,
) *Orchestrator {
	return &Orchestrator{
		mcpClient:      mcpClient,
		decisionClient: decisionClient,
		slmClient:      slmClient,
		workspaceDir:   workspaceDir,
		currentTx:      NewTransaction(workspaceDir),
	}
}

func (o *Orchestrator) SetHumanMode(enabled bool) {
	o.humanMode = enabled
}

func (o *Orchestrator) SetAutoCommit(enabled bool) {
	o.autoCommit = enabled
}

func (o *Orchestrator) SetTracePath(path string) {
	o.tracePath = path
}

func (o *Orchestrator) SetRuleMode(mode RuleInjectionMode) {
	o.ruleMode = mode
}

// findExplicitGoFileInGoal checks if the user's goal explicitly mentions a relative .go
// file path that exists inside workspaceDir (e.g. "watchdog/alerting.go").
func findExplicitGoFileInGoal(workspaceDir, goal string) string {
	for _, tok := range strings.Fields(goal) {
		clean := strings.Trim(tok, ".,;:()[]\"'`")
		if !strings.HasSuffix(clean, ".go") || strings.Contains(clean, "..") {
			continue
		}
		cand := clean
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(workspaceDir, filepath.FromSlash(clean))
		}
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Phase 1: Plan & Impact Analysis (Dynamic Candidates + Clef + gopls MCP)
// ---------------------------------------------------------------------------

func (o *Orchestrator) PlanImpact(ctx context.Context, goal string) (*ImpactPlan, error) {
	progress := mcp.GetProgressReporter(ctx)
	progress(0.10, 1.0, "Fase 1: Planificando impacto con Clef-Flash...")

	fmt.Printf("\n📋 [PHASE 1: PLAN IMPACT] Analyzing workspace for goal:\n   \"%s\"\n", goal)

	// Fast path for large/legacy repos: if the goal explicitly names an existing .go file
	// in the workspace (e.g. "watchdog/alerting.go"), pin TargetFile directly to avoid
	// spurious substring matches against unrelated exported symbols across 200+ files.
	if explicitFile := findExplicitGoFileInGoal(o.workspaceDir, goal); explicitFile != "" {
		fmt.Printf("🎯 [NEURO-SYMBOLIC] Goal explicitly targets existing file '%s'. Scoping edit directly.\n", explicitFile)
		plan := &ImpactPlan{
			Goal:                goal,
			Action:              ActionModifyExisting,
			ActionProbabilities: map[string]float64{"modify_existing_code": 1.0, "create_new_file": 0.0, "refactor_rename": 0.0},
			TargetFile:          explicitFile,
			ModelFile:           explicitFile,
			FirstFileToEdit:     explicitFile,
			Summary:             fmt.Sprintf("Scoped modification directly to explicitly named file %s", filepath.Base(explicitFile)),
		}
		o.lastPlan = plan
		progress(0.35, 1.0, fmt.Sprintf("Fase 1 completada: objetivo acotado a %s", filepath.Base(explicitFile)))
		return plan, nil
	}

	// Step 1: Decision Model (Clef) decides if this is creating new code or modifying existing
	symbolNames, symbolFileMap, _ := o.discoverSymbols()

	// Neuro-Symbolic grounding: does the goal reference an existing domain symbol?
	var directSymbolMatch string
	for _, sym := range symbolNames {
		if strings.Contains(goal, sym) {
			directSymbolMatch = sym
			break
		}
	}

	lowerGoal := strings.ToLower(goal)
	isRenameIntent := strings.Contains(lowerGoal, "rename ") || strings.Contains(lowerGoal, "renombrar ")

	var chosenIntent string
	var intentProbs map[string]float64
	var err error

	state1 := fmt.Sprintf("User goal: %s\nExisting project symbols: %s", goal, strings.Join(symbolNames, ", "))
	if isRenameIntent {
		chosenIntent = "refactor_rename"
		intentProbs = map[string]float64{"refactor_rename": 1.0, "modify_existing_code": 0.0, "create_new_file": 0.0}
		fmt.Printf("🎯 [NEURO-SYMBOLIC] Goal indicates deterministic symbol rename. Intent: 'refactor_rename'.\n")
	} else if directSymbolMatch != "" {
		chosenIntent = "modify_existing_code"
		intentProbs = map[string]float64{"modify_existing_code": 1.0, "create_new_file": 0.0, "refactor_rename": 0.0}
		fmt.Printf("🎯 [NEURO-SYMBOLIC] Goal references existing domain entity '%s'. Intent: 'modify_existing_code'.\n", directSymbolMatch)
	} else {
		intentOptions := []string{"create_new_file", "modify_existing_code", "refactor_rename"}
		fmt.Printf("🧠 [CLEF] Deciding intent: create new file, modify existing code, or rename symbol?...\n")
		chosenIntent, intentProbs, err = o.decisionClient.DecideChoice(state1, "Does this goal ask to create a new file, modify existing code, or rename a symbol in the project?", intentOptions)
		if err != nil {
			return nil, fmt.Errorf("decision step 1 failed: %w", err)
		}

		// SOTA: Uncertainty threshold check
		if intentProbs != nil && intentProbs[chosenIntent] < 0.60 {
			fmt.Printf("⚠️ [CLEF] Low confidence decision for intent '%s' (%.2f). Proceeding with caution...\n", chosenIntent, intentProbs[chosenIntent])
		}
		fmt.Printf("🎯 [CLEF] Intent classified: '%s' (Probabilities: %+v)\n", chosenIntent, intentProbs)
	}
	progress(0.20, 1.0, fmt.Sprintf("Fase 1: Intención '%s' determinada", chosenIntent))

	if chosenIntent == "create_new_file" {
		// SOTA: Dynamic candidates extraction based on goal keywords + Go conventions
		fileOptions := o.generateDynamicFileOptions(goal)
		chosenFile, fileProbs, err := o.decisionClient.DecideChoice(state1, "What should the Go filename be for this goal?", fileOptions)
		if err != nil {
			chosenFile = "main.go"
		}
		if fileProbs != nil && fileProbs[chosenFile] < 0.60 {
			fmt.Printf("⚠️ [CLEF] Low confidence filename choice '%s' (%.2f)...\n", chosenFile, fileProbs[chosenFile])
		}
		fmt.Printf("🎯 [CLEF] Target filename chosen: '%s' (Probabilities: %+v)\n", chosenFile, fileProbs)

		// Determine target path. If it's a standalone main, place it in examples/ or cmd/ to avoid overwriting agent CLI
		var targetPath string
		if chosenFile == "main.go" {
			targetDir := filepath.Join(o.workspaceDir, "examples")
			_ = os.MkdirAll(targetDir, 0755)
			targetPath = filepath.Join(targetDir, "main.go")
		} else {
			targetPath = filepath.Join(o.workspaceDir, chosenFile)
		}

		summary := fmt.Sprintf("Action: Create new Go file at '%s' to satisfy: %s", targetPath, goal)
		plan := &ImpactPlan{
			Goal:                goal,
			Action:              ActionCreateNewFile,
			ActionProbabilities: intentProbs,
			TargetFile:          targetPath,
			Summary:             summary,
		}
		fmt.Printf("✅ [PHASE 1 COMPLETE] %s\n\n", summary)
		o.lastPlan = plan
		return plan, nil
	}

	// Case 2: Modify existing code
	if len(symbolNames) == 0 {
		symbolNames, symbolFileMap, _ = o.discoverSymbols()
	}
	if len(symbolNames) == 0 {
		symbolNames = []string{"Task", "TaskService", "MemoryTaskService"}
	}

	var chosenSymbol string
	var symbolProbs map[string]float64
	if directSymbolMatch != "" {
		chosenSymbol = directSymbolMatch
		symbolProbs = map[string]float64{directSymbolMatch: 1.0}
		fmt.Printf("🎯 [NEURO-SYMBOLIC] Selected target entity '%s' directly from goal match.\n", chosenSymbol)
	} else {
		fmt.Printf("🧠 [CLEF] Deciding target entity among workspace symbols (%v)...\n", symbolNames)
		chosenSymbol, symbolProbs, err = o.decisionClient.DecideChoice(state1, "Which symbol is the central domain entity for this goal?", symbolNames)
		if err != nil {
			chosenSymbol = symbolNames[0]
		}
		if symbolProbs != nil && symbolProbs[chosenSymbol] < 0.60 {
			fmt.Printf("⚠️ [CLEF] Low confidence entity choice '%s' (%.2f)...\n", chosenSymbol, symbolProbs[chosenSymbol])
		}
	}
	fmt.Printf("🎯 [CLEF] Target symbol chosen: '%s' (Probabilities: %+v)\n", chosenSymbol, symbolProbs)

	targetFile := symbolFileMap[chosenSymbol]
	if targetFile == "" {
		targetFile = filepath.Join(o.workspaceDir, "base_project", "model.go")
	}

	// Query gopls search
	fmt.Printf("🔍 [GOPLS MCP] Locating '%s' via go_search...\n", chosenSymbol)
	searchOutput, err := o.mcpClient.Search(chosenSymbol)
	if err == nil {
		fmt.Printf("📄 [GOPLS MCP] Search result:\n%s\n", strings.TrimSpace(searchOutput))
	}

	// Query gopls references
	fmt.Printf("🔗 [GOPLS MCP] Inspecting references for '%s' in '%s'...\n", chosenSymbol, filepath.Base(targetFile))
	refOutput, _ := o.mcpClient.SymbolReferences(targetFile, chosenSymbol)
	fmt.Printf("📌 [GOPLS MCP] References found:\n%s\n", strings.TrimSpace(refOutput))

	refFiles := parseReferencingFiles(refOutput, targetFile)

	// Multi-Package Topological Ordering: if workspace has multiple packages in a DAG,
	// ensure all non-test Go files in dependent packages are included and ordered topologically!
	if pkgs, err := DiscoverTopologicalPackages(o.workspaceDir); err == nil && len(pkgs) > 1 && len(pkgs) <= 8 {
		var topoOrderNames []string
		pkgRank := make(map[string]int)
		seenRef := make(map[string]bool)
		absTarget, _ := filepath.Abs(targetFile)
		seenRef[absTarget] = true
		var cleanRefs []string
		for _, rf := range refFiles {
			absRF, _ := filepath.Abs(rf)
			if !seenRef[absRF] {
				seenRef[absRF] = true
				cleanRefs = append(cleanRefs, rf)
			}
		}
		refFiles = cleanRefs

		for rank, pkg := range pkgs {
			topoOrderNames = append(topoOrderNames, pkg.Name)
			absPkgDir, _ := filepath.Abs(pkg.Dir)
			pkgRank[absPkgDir] = rank
			for _, gf := range pkg.GoFiles {
				absGF, _ := filepath.Abs(gf)
				if !seenRef[absGF] {
					seenRef[absGF] = true
					refFiles = append(refFiles, absGF)
				}
			}
		}

		// Sort refFiles by topological package rank (leaf -> middle -> top)
		for i := 0; i < len(refFiles); i++ {
			for j := i + 1; j < len(refFiles); j++ {
				absDirI, _ := filepath.Abs(filepath.Dir(refFiles[i]))
				absDirJ, _ := filepath.Abs(filepath.Dir(refFiles[j]))
				if pkgRank[absDirI] > pkgRank[absDirJ] {
					refFiles[i], refFiles[j] = refFiles[j], refFiles[i]
				}
			}
		}
		fmt.Printf("🕸️ [TOPOLOGICAL DAG] Multi-package edit order resolved: %s\n", strings.Join(topoOrderNames, " -> "))
	}

	if chosenIntent == "refactor_rename" {
		// Parse old and new symbol names from goal
		var oldSym, newSym string
		words := strings.Fields(goal)
		for i, w := range words {
			lower := strings.ToLower(w)
			if (lower == "rename" || lower == "renombrar") && i+1 < len(words) {
				oldSym = strings.Trim(words[i+1], "\"',;:")
			}
			if (lower == "to" || lower == "por" || lower == "a") && i+1 < len(words) {
				newSym = strings.Trim(words[i+1], "\"',;:")
			}
		}
		if oldSym == "" && directSymbolMatch != "" {
			oldSym = directSymbolMatch
		}

		targetFile := symbolFileMap[oldSym]
		if targetFile == "" && len(symbolNames) > 0 {
			targetFile = symbolFileMap[symbolNames[0]]
		}

		summary := fmt.Sprintf("Action: Deterministic Zero-Token Rename '%s' -> '%s' via gopls", oldSym, newSym)
		plan := &ImpactPlan{
			Goal:                goal,
			Action:              ActionRenameSymbol,
			ActionProbabilities: intentProbs,
			TargetSymbol:        oldSym,
			TargetFile:          targetFile,
			ReferencingFiles:    refFiles,
			Summary:             summary,
			FirstFileToEdit:     newSym,
		}
		fmt.Printf("✅ [PHASE 1 COMPLETE] %s\n\n", summary)
		o.lastPlan = plan
		return plan, nil
	}

	summary := fmt.Sprintf("Action: Modify existing code around '%s'. Target: %s. References: %d file(s).",
		chosenSymbol, filepath.Base(targetFile), len(refFiles))

	firstFileToEdit := filepath.Base(targetFile)

	plan := &ImpactPlan{
		Goal:                goal,
		Action:              ActionModifyExisting,
		ActionProbabilities: intentProbs,
		TargetSymbol:        chosenSymbol,
		TargetFile:          targetFile,
		ReferencingFiles:    refFiles,
		Summary:             summary,
		ModelFile:           targetFile,
		ServiceFile:         "",
		SymbolProbabilities: symbolProbs,
		FirstFileToEdit:     firstFileToEdit,
	}
	if len(refFiles) > 0 {
		plan.ServiceFile = refFiles[0]
	}

	fmt.Printf("✅ [PHASE 1 COMPLETE] %s\n\n", summary)
	o.lastPlan = plan
	return plan, nil
}

// ---------------------------------------------------------------------------
// Phase 2: Apply Feature (Surgical Diffs + go/format + Rollback Snapshot)
// ---------------------------------------------------------------------------

func (o *Orchestrator) ApplyFeature(ctx context.Context, plan *ImpactPlan) error {
	progress := mcp.GetProgressReporter(ctx)
	progress(0.45, 1.0, fmt.Sprintf("Fase 2: Generando código con Qwen-Coder para %s...", filepath.Base(plan.TargetFile)))

	fmt.Printf("✍️ [PHASE 2: APPLY FEATURE] Generating code with Qwen Coder for goal: \"%s\"...\n", plan.Goal)

	// Zero-Token Deterministic Rename Action
	if plan.Action == ActionRenameSymbol {
		oldSym := plan.TargetSymbol
		newSym := plan.FirstFileToEdit
		fmt.Printf("✏️ [ZERO-TOKEN RENAME] Executing gopls rename for '%s' -> '%s'...\n", oldSym, newSym)
		modified, err := ExecuteDeterministicRename(ctx, o.workspaceDir, plan.TargetFile, oldSym, newSym)
		if err != nil {
			return fmt.Errorf("deterministic rename failed: %w", err)
		}
		fmt.Printf("✅ [ZERO-TOKEN RENAME] Updated %d file(s) across workspace without LLM tokens: %v\n", len(modified), modified)
		return nil
	}
	if o.currentTx == nil {
		o.currentTx = NewTransaction(o.workspaceDir)
	}
	_ = o.currentTx.Snapshot(plan.TargetFile)
	_ = o.currentTx.Snapshot(plan.ReferencingFiles...)
	allDirs := map[string]bool{filepath.Dir(plan.TargetFile): true}
	for _, rf := range plan.ReferencingFiles {
		allDirs[filepath.Dir(rf)] = true
	}
	for d := range allDirs {
		if entries, err := os.ReadDir(d); err == nil {
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), "_test.go") {
					_ = o.currentTx.Snapshot(filepath.Join(d, e.Name()))
				}
			}
		}
	}

	// Human LLM Mode: Handshake and Pause for manual IDE editing
	if o.humanMode {
		var topoNames []string
		var upstreamContracts strings.Builder
		if pkgs, err := DiscoverTopologicalPackages(o.workspaceDir); err == nil && len(pkgs) > 1 {
			for _, pkg := range pkgs {
				topoNames = append(topoNames, pkg.Name)
				upstreamContracts.WriteString(ExtractExportedPackageSkeleton(pkg) + "\n")
			}
		}
		ifaceGaps, _ := CheckMissingInterfaceMethods(ctx, o.workspaceDir)
		beforeBytes, _ := os.ReadFile(plan.TargetFile)

		humanCtx := HumanPromptContext{
			Goal:              plan.Goal,
			TargetFile:        plan.TargetFile,
			TargetSymbol:      plan.TargetSymbol,
			TopologicalDAG:    topoNames,
			ReferencingFiles:  plan.ReferencingFiles,
			UpstreamContracts: upstreamContracts.String(),
			InterfaceGaps:     ifaceGaps,
			CurrentContent:    string(beforeBytes),
		}

		promptPath, err := GenerateHumanPromptFile(o.workspaceDir, humanCtx)
		if err == nil {
			WaitForHumanConfirmation(filepath.Base(plan.TargetFile), promptPath)
		}

		// After user pressed Enter, read updated content from disk
		afterBytes, err := os.ReadFile(plan.TargetFile)
		if err == nil {
			formatted, _, _ := ApplyPatchOrFullCodeForFile(plan.TargetFile, beforeBytes, string(afterBytes))
			_ = os.WriteFile(plan.TargetFile, formatted, 0644)
			diff := SimpleLineDiff(filepath.Base(plan.TargetFile), string(beforeBytes), string(formatted))
			if trace := GetCurrentTrace(); trace != nil {
				trace.RecordStep(TraceStep{
					Phase:        "phase2_apply",
					Actor:        "human",
					File:         filepath.Base(plan.TargetFile),
					BeforeCode:   string(beforeBytes),
					AfterCode:    string(formatted),
					DiffOrOutput: diff,
				})
			}
			fmt.Printf("📝 [HUMAN EDIT DETECTED] Cleaned and formatted %s with goimports\n", filepath.Base(plan.TargetFile))
		}

		// Also clean any referencing files the human might have edited
		for _, rf := range plan.ReferencingFiles {
			if rfBytes, err := os.ReadFile(rf); err == nil {
				formattedRF, _, _ := ApplyPatchOrFullCodeForFile(rf, rfBytes, string(rfBytes))
				_ = os.WriteFile(rf, formattedRF, 0644)
			}
		}

		fmt.Printf("✅ [PHASE 2 COMPLETE] Human edits recorded. Proceeding to automated verification.\n\n")
		return nil
	}

	systemPrompt := `You are an expert Go programmer. Write idiomatic, clean, compilable Go code for the requested goal.
You may output either surgical search-and-replace blocks using:
<<<<<<< SEARCH
[exact lines to replace]
=======
[replacement lines]
>>>>>>> REPLACE

OR you may output the complete updated Go code. Output ONLY valid Go code or patch blocks without markdown explanations.`

	ruleSection := BuildRulePromptContext(o.workspaceDir, o.ruleMode)
	if ruleSection != "" {
		fmt.Printf("📜 [RULE CONTEXT (%s)] Injecting architectural rules into initial prompt (%d bytes)\n", o.ruleMode, len(ruleSection))
	}

	if plan.Action == ActionCreateNewFile {
		userPrompt := fmt.Sprintf(`Goal:
%s
%s
Target file: %s
Package: main

Write the complete, executable Go program. Include package main, imports, func main(), and any helper functions needed:`, plan.Goal, ruleSection, filepath.Base(plan.TargetFile))

		fmt.Printf("🤖 [SLM QWEN-CODER] Generating new file: %s...\n", plan.TargetFile)
		code, err := o.slmClient.GenerateCode(systemPrompt, userPrompt)
		if err != nil {
			return fmt.Errorf("SLM generation failed: %w", err)
		}

		formatted, _, _ := ApplyPatchOrFullCodeForFile(plan.TargetFile, nil, code)
		_ = os.MkdirAll(filepath.Dir(plan.TargetFile), 0755)
		if err := os.WriteFile(plan.TargetFile, formatted, 0644); err != nil {
			return fmt.Errorf("failed to write %s: %w", plan.TargetFile, err)
		}

		fmt.Printf("📝 Written new file: %s (gofmt canonical with goimports)\n", plan.TargetFile)
		fmt.Printf("✅ [PHASE 2 COMPLETE] New file generated successfully.\n\n")
		return nil
	}

	// Modifying existing code: Primary file
	modelContent, err := os.ReadFile(plan.TargetFile)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", plan.TargetFile, err)
	}

	siblingContracts := BuildSiblingPackageContracts(plan.TargetFile)
	const maxSiblingContractBytes = 6144
	if len(siblingContracts) > maxSiblingContractBytes {
		siblingContracts = siblingContracts[:maxSiblingContractBytes] + "\n// ... (sibling contracts truncated to fit local 12 GB KV-cache budget)\n"
	}
	siblingSection := ""
	if siblingContracts != "" {
		fmt.Printf("🕸️ [SIBLING CONTRACTS] Injecting imported package API skeletons into %s (%d bytes)\n",
			filepath.Base(plan.TargetFile), len(siblingContracts))
		siblingSection = fmt.Sprintf("\nImported Internal Package Contracts (use ONLY these exact exported names and signatures):\n%s\n", siblingContracts)
	}

	testContext := BuildSamePackageTestContext(plan.TargetFile, 4096)
	testSection := ""
	if testContext != "" {
		fmt.Printf("🧪 [TDD CONTRACT] Injecting same-package *_test.go expectations into %s (%d bytes)\n",
			filepath.Base(plan.TargetFile), len(testContext))
		testSection = fmt.Sprintf("\nExisting Package Tests (your implementation MUST match these exact method names, signatures, and behavior):\n%s\n", testContext)
	}

	userPromptModel := fmt.Sprintf(`Current content of %s:
%s
%s%s%s
Goal to achieve:
%s

Update ONLY %s to satisfy the goal (do NOT output *_test.go code). Output either search-and-replace blocks or the complete updated Go code for %s:`, filepath.Base(plan.TargetFile), string(modelContent), siblingSection, testSection, ruleSection, plan.Goal, filepath.Base(plan.TargetFile), filepath.Base(plan.TargetFile))

	fmt.Printf("🤖 [SLM QWEN-CODER] Updating %s...\n", filepath.Base(plan.TargetFile))
	newModelCode, err := o.slmClient.GenerateCode(systemPrompt, userPromptModel)
	if err != nil {
		return fmt.Errorf("SLM model generation failed: %w", err)
	}

	formattedModel, isModelSurgical, _ := ApplyPatchOrFullCodeForFile(plan.TargetFile, modelContent, newModelCode)
	if isModelSurgical {
		fmt.Printf("✂️ [SURGICAL PATCH] Applied search-and-replace block to %s\n", filepath.Base(plan.TargetFile))
	} else {
		fmt.Printf("📝 [FULL UPDATE] Updated %s (gofmt canonical with goimports)\n", filepath.Base(plan.TargetFile))
	}

	if err := os.WriteFile(plan.TargetFile, formattedModel, 0644); err != nil {
		return fmt.Errorf("failed to write updated %s: %w", plan.TargetFile, err)
	}

	// Update referencing files if any (e.g. service.go or downstream topological packages)
	for _, refFile := range plan.ReferencingFiles {
		refContent, err := os.ReadFile(refFile)
		if err != nil {
			continue
		}

		samePkg := filepath.Clean(filepath.Dir(refFile)) == filepath.Clean(filepath.Dir(plan.TargetFile))
		var userPromptRef string

		if samePkg {
			// AST Skeletonizing for referencing context in same package
			skeletonModel, err := SkeletonizeFileAST(formattedModel, []string{plan.TargetSymbol})
			modelContextStr := string(formattedModel)
			if err == nil && len(skeletonModel) < len(formattedModel) {
				modelContextStr = string(skeletonModel)
				fmt.Printf("✂️ [AST SKELETON] Compressed context for %s (-%d bytes)\n",
					filepath.Base(plan.TargetFile), len(formattedModel)-len(skeletonModel))
			}

			userPromptRef = fmt.Sprintf(`Current content of %s:
%s

The other file in this package has been updated to:
%s

Goal to achieve:
%s

Update %s to implement all requirements of the goal:
CRITICAL RULES:
1. Do NOT redeclare ANY structs, types, constants, or errors (such as ErrInvalidPriority, Priority, or Task) already declared in %s! If ErrInvalidPriority is already declared in %s, USE IT DIRECTLY and do NOT redeclare it in %s!
2. Keep ALL existing methods, structs, and interfaces from %s (e.g. NewMemoryTaskService, CreateTask, GetTask, ListTasks, CompleteTask). Do not remove or omit any of them!
3. To filter by priority in ListTasks while keeping existing callers working, update ListTasks with an optional variadic parameter: ListTasks(priority ...Priority) []*Task. If priority is provided, filter tasks by that priority; if omitted, return all tasks. Update both TaskService interface and MemoryTaskService!
4. If priority validation is requested, validate priority (e.g. low, medium, high) and return the sentinel error if invalid.
5. Output the COMPLETE updated %s file starting with 'package ...', without markdown fences or explanations:`, filepath.Base(refFile), string(refContent), modelContextStr, plan.Goal, filepath.Base(refFile), filepath.Base(plan.TargetFile), filepath.Base(plan.TargetFile), filepath.Base(refFile), filepath.Base(refFile), filepath.Base(refFile))
		} else {
			// Multi-package Clean Architecture: build exported API contracts of upstream topological packages
			var upstreamContracts strings.Builder
			if pkgs, err := DiscoverTopologicalPackages(o.workspaceDir); err == nil {
				for _, pkg := range pkgs {
					if filepath.Clean(pkg.Dir) == filepath.Clean(filepath.Dir(refFile)) {
						break // Only include upstream packages already processed in topological order
					}
					upstreamContracts.WriteString(ExtractExportedPackageSkeleton(pkg) + "\n")
				}
			}
			fmt.Printf("🕸️ [TOPOLOGICAL CONTRACT] Passing exported API skeletons to %s (%d bytes)\n",
				filepath.Base(refFile), upstreamContracts.Len())

			userPromptRef = fmt.Sprintf(`Current content of %s:
%s

Upstream Imported Package Contracts (Updated in Topological Order):
%s

Goal to achieve:
%s

Update %s to fulfill its layer's responsibility for the goal:
CRITICAL RULES:
1. Respect package boundaries: reference exported structs, interfaces, and errors from upstream packages using their package qualifier (e.g., domain.Product, domain.ErrOutOfStock).
2. Keep ALL existing exported types, constructors, and methods in %s intact. If minimal changes or no changes are needed in this layer, keep the existing valid implementation.
3. Output either surgical search-and-replace blocks or the COMPLETE updated %s file starting with 'package ...', without markdown fences or explanations:`, filepath.Base(refFile), string(refContent), upstreamContracts.String(), plan.Goal, filepath.Base(refFile), filepath.Base(refFile), filepath.Base(refFile))
		}

		fmt.Printf("🤖 [SLM QWEN-CODER] Updating %s...\n", filepath.Base(refFile))
		newRefCode, err := o.slmClient.GenerateCode(systemPrompt, userPromptRef)
		if err == nil {
			formattedRef, isRefSurgical, _ := ApplyPatchOrFullCodeForFile(refFile, refContent, newRefCode)
			if isRefSurgical {
				fmt.Printf("✂️ [SURGICAL PATCH] Applied search-and-replace block to %s\n", filepath.Base(refFile))
			} else {
				fmt.Printf("📝 [FULL UPDATE] Updated %s (gofmt canonical with goimports)\n", filepath.Base(refFile))
			}
			_ = os.WriteFile(refFile, formattedRef, 0644)
		}
	}

	// Step 2.5: Guardrail - Check for missing interface methods scoped strictly to edited files (go/types)
	touchedFiles := map[string]bool{filepath.Clean(plan.TargetFile): true}
	for _, rf := range plan.ReferencingFiles {
		touchedFiles[filepath.Clean(rf)] = true
	}
	if allMissing, err := CheckMissingInterfaceMethods(ctx, o.workspaceDir); err == nil && len(allMissing) > 0 {
		missingMethods := allMissing[:0]
		for _, m := range allMissing {
			if m.TargetFile != "" && touchedFiles[filepath.Clean(m.TargetFile)] {
				missingMethods = append(missingMethods, m)
			}
		}
		if len(missingMethods) > 0 && len(missingMethods) <= 10 {
			fmt.Printf("🧩 [INTERFACE GUARDRAIL] Detected %d interface contract gap(s) in touched package(s). Generating stubs...\n", len(missingMethods))
			for _, m := range missingMethods {
				if m.TargetFile != "" && m.StubCode != "" {
					targetBytes, err := os.ReadFile(m.TargetFile)
					if err == nil {
						appendPrompt := fmt.Sprintf(`Goal: %s

Interface '%s' requires method '%s'.
The concrete struct '*%s' is missing this method.
Current content of %s:
%s

Exact stub needed:
%s

Append and implement this method stub cleanly in %s.
Output the complete updated Go code for %s ONLY, without markdown fences:`, plan.Goal, m.InterfaceName, m.MethodName, m.ConcreteTypeName, filepath.Base(m.TargetFile), string(targetBytes), m.StubCode, filepath.Base(m.TargetFile), filepath.Base(m.TargetFile))

						fmt.Printf("🤖 [SLM QWEN-CODER] Implementing missing method '%s' on %s...\n", m.MethodName, m.ConcreteTypeName)
						if stubbedCode, err := o.slmClient.GenerateCode(systemPrompt, appendPrompt); err == nil {
							formattedStub, _, _ := ApplyPatchOrFullCodeForFile(m.TargetFile, targetBytes, stubbedCode)
							_ = os.WriteFile(m.TargetFile, formattedStub, 0644)
						}
					}
				}
			}
		}
	}

	fmt.Printf("✅ [PHASE 2 COMPLETE] Code changes written and formatted canonically.\n\n")
	return nil
}

// ---------------------------------------------------------------------------
// Phase 3: Verify & Auto-fix (gopls Diagnostics + go vet + Semantic TDD + Rollback)
// ---------------------------------------------------------------------------

func (o *Orchestrator) VerifyAndAutofix(ctx context.Context, plan *ImpactPlan) (bool, string, error) {
	if plan == nil {
		return false, "", fmt.Errorf("plan cannot be nil")
	}
	progress := mcp.GetProgressReporter(ctx)
	progress(0.70, 1.0, "Fase 3: Verificando workspace con gopls MCP, go vet y tests TDD...")

	fmt.Printf("🩺 [PHASE 3: VERIFY & AUTOFIX] Checking workspace with gopls MCP + go vet + Semantic TDD Tests...\n")

	filesToCheck := []string{plan.TargetFile}
	filesToCheck = append(filesToCheck, plan.ReferencingFiles...)
	targetDir := filepath.Dir(plan.TargetFile)

	// Discover _test.go files across all impacted directories
	checkedDirs := map[string]bool{targetDir: true}
	for _, rf := range plan.ReferencingFiles {
		checkedDirs[filepath.Dir(rf)] = true
	}
	for d := range checkedDirs {
		if entries, err := os.ReadDir(d); err == nil {
			for _, entry := range entries {
				if strings.HasSuffix(entry.Name(), "_test.go") {
					filesToCheck = append(filesToCheck, filepath.Join(d, entry.Name()))
				}
			}
		}
	}

	maxRounds := 6
	var lastErrorReport string
	testsGenerated := false
	stagnation := newStagnationTracker(2)
	receipt := &VerificationReceipt{
		Goal:      plan.Goal,
		Timestamp: time.Now(),
	}
	o.lastReceipt = receipt

	for round := 1; round <= maxRounds; round++ {
		receipt.Rounds = round
		if tr := GetCurrentTrace(); tr != nil {
			tr.VerificationRounds = round
		}
		progress(0.70+float64(round)*0.06, 1.0, fmt.Sprintf("Fase 3: Ronda de verificación %d/%d...", round, maxRounds))
		fmt.Printf("\n🔁 [VERIFICATION ROUND %d/%d]\n", round, maxRounds)

		// Step 1: Static Compilation Diagnostics via gopls
		_ = o.mcpClient.Restart(ctx)
		diagOutputAll, err := o.mcpClient.Diagnostics(filesToCheck)
		if err != nil {
			return false, "", fmt.Errorf("diagnostics check failed: %w", err)
		}

		filteredDiag := filterDiagnosticsForFiles(diagOutputAll, filesToCheck)
		var diagStatus string
		var probs map[string]float64
		if strings.TrimSpace(filteredDiag) == "" || strings.Contains(filteredDiag, "No diagnostics") {
			filteredDiag = "No diagnostics."
			diagStatus = "clean_success"
			probs = map[string]float64{"clean_success": 1.0, "has_errors": 0.0}
		} else {
			state := fmt.Sprintf("Diagnostics report: %s", strings.TrimSpace(filteredDiag))
			diagStatus, probs, err = o.decisionClient.DecideChoice(state, "Are there any build or compiler errors in the diagnostics report?", []string{"clean_success", "has_errors"})
			if err != nil {
				return false, "", fmt.Errorf("decision step failed: %w", err)
			}
		}
		fmt.Printf("🎯 [CLEF] Compilation Status: '%s' (Probabilities: %+v)\n", diagStatus, probs)

		if diagStatus == "has_errors" {
			receipt.Record("gopls", "gopls", ReceiptHealed, "repaired compile errors")
			fmt.Printf("🔧 [AUTOCORRECTION] Detected compilation errors:\n%s\n", strings.TrimSpace(filteredDiag))
			lastErrorReport = fmt.Sprintf("Compilation errors in round %d:\n%s", round, filteredDiag)
			if stagnation.Record("compile", filteredDiag) {
				receipt.Record("gopls", "gopls", ReceiptFailed, "stagnation breaker")
				fmt.Printf("🛑 [STAGNATION BREAKER] Identical compilation error repeated %d rounds in a row; aborting early to save tokens.\n", stagnation.repeats)
				break
			}
			o.repairCompilationErrors(ctx, plan, filesToCheck, filteredDiag)
			continue
		}
		receipt.Record("gopls", "gopls", ReceiptPassed, "")

		// Determine root directory for vet and test execution (multi-package vs single-package)
		checkRootDir := targetDir
		if len(checkedDirs) > 1 {
			checkRootDir = o.workspaceDir
		}

		// Step 1.5: Static Semantic & Concurrency Analysis via 'go vet'
		vetPassed, vetReport := RunGoVet(ctx, checkRootDir)
		if !vetPassed {
			receipt.Record("go_vet", "go vet", ReceiptHealed, "repaired vet defect")
			fmt.Printf("🛡️ [GO VET] Detected static design/concurrency defect:\n%s\n", vetReport)
			lastErrorReport = fmt.Sprintf("go vet defects in round %d:\n%s", round, vetReport)
			if stagnation.Record("vet", vetReport) {
				receipt.Record("go_vet", "go vet", ReceiptFailed, "stagnation breaker")
				fmt.Printf("🛑 [STAGNATION BREAKER] Identical go vet error repeated %d rounds in a row; aborting early to save tokens.\n", stagnation.repeats)
				break
			}
			o.repairCompilationErrors(ctx, plan, filesToCheck, vetReport)
			continue
		}
		receipt.Record("go_vet", "go vet", ReceiptPassed, "")
		fmt.Printf("🛡️ [GO VET] Static analysis clean (0 copylocks / printf / atomic defects).\n")

		// Step 1.5b: Deterministic Style Harness via 'golangci-lint' (scoped to touched packages + shrinking baseline at workspace root)
		lintPkgs := PackagePatternsForFiles(o.workspaceDir, filesToCheck)
		lintPassed, lintReport := RunGolangciLintForPackages(ctx, o.workspaceDir, lintPkgs)
		if !lintPassed {
			if scopedReport := filterLintReportForFiles(lintReport, filesToCheck); scopedReport == "" {
				fmt.Printf("ℹ️ [STYLE HARNESS] Skipping pre-existing lint in untouched sibling file(s).\n")
				lintPassed = true
			} else {
				lintReport = scopedReport
			}
		}
		if !lintPassed {
			receipt.Record("golangci_lint", "golangci-lint", ReceiptHealed, "repaired style/ruleguard")
			fmt.Printf("🎨 [STYLE HARNESS] Detected style/ruleguard violation:\n%s\n", lintReport)
			lastErrorReport = fmt.Sprintf("golangci-lint style violations in round %d:\n%s", round, lintReport)
			if stagnation.Record("lint", lintReport) {
				receipt.Record("golangci_lint", "golangci-lint", ReceiptFailed, "stagnation breaker")
				fmt.Printf("🛑 [STAGNATION BREAKER] Identical style violation repeated %d rounds in a row; aborting early to save tokens.\n", stagnation.repeats)
				break
			}
			o.repairCompilationErrors(ctx, plan, filesToCheck, lintReport)
			continue
		}
		if _, lookErr := exec.LookPath("golangci-lint"); lookErr != nil {
			receipt.Record("golangci_lint", "golangci-lint", ReceiptSkipped, "not in PATH")
		} else {
			receipt.Record("golangci_lint", "golangci-lint", ReceiptPassed, string(ResolveLintPreset(o.workspaceDir)))
		}

		// Step 1.6: Advanced SSA Nilness & Struct Memory Alignment Analyzers
		if ssaRes, ssaErr := RunSSAAndAlignmentAnalyzers(ctx, checkRootDir); ssaErr == nil && ssaRes != nil {
			if len(ssaRes.NilnessIssues) > 0 {
				receipt.Record("ssa_nilness", "ssa/nilness", ReceiptHealed, "repaired nil dereference")
				nilnessPrompt := ssaRes.FormatNilnessPrompt()
				fmt.Printf("🚨 [SSA NILNESS] Detected nil dereference hazard:\n%s\n", nilnessPrompt)
				o.repairCompilationErrors(ctx, plan, filesToCheck, nilnessPrompt)
				lastErrorReport = fmt.Sprintf("SSA nilness defects in round %d:\n%s", round, nilnessPrompt)
				continue
			}
			alignDetail := ""
			if len(ssaRes.FieldAligns) > 0 {
				fmt.Print(ssaRes.FormatFieldAlignReport())
				alignDetail = fmt.Sprintf("%d align hint(s)", len(ssaRes.FieldAligns))
			}
			receipt.Record("ssa_nilness", "ssa/nilness", ReceiptPassed, alignDetail)
		}

		// Keep module tidy
		_ = o.runGoModTidy(ctx, checkRootDir)

		// If standalone main.go, execute it to show output
		if plan.Action == ActionCreateNewFile && strings.HasSuffix(plan.TargetFile, "main.go") {
			cmd := exec.CommandContext(ctx, "go", "run", plan.TargetFile)
			out, err := cmd.CombinedOutput()
			if err == nil {
				fmt.Printf("▶️ [PROGRAM OUTPUT]:\n%s\n", strings.TrimSpace(string(out)))
				if o.currentTx != nil {
					o.currentTx.Commit()
				}
				return true, fmt.Sprintf("Clean compilation. Execution output:\n%s", strings.TrimSpace(string(out))), nil
			}
		}

		// Step 2: Closed-Loop TDD - Ensure comprehensive test coverage for the goal
		if !testsGenerated && plan.Action == ActionModifyExisting {
			generated := o.ensureFeatureTests(ctx, plan, targetDir, &filesToCheck)
			testsGenerated = true
			if generated {
				// Re-verify static diagnostics on the newly added tests
				continue
			}
		}

		// Step 3: Semantic Test Execution (TDD Verification + Race Detector)
		testPassed, testReport := o.runPackageTests(ctx, checkRootDir)
		if testPassed {
			receipt.Record("go_test", "go test", ReceiptPassed, "")

			// Check for data races with -race
			cmdCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
			raceCmd := exec.CommandContext(cmdCtx, "go", "test", "-race", "./...")
			raceCmd.Dir = checkRootDir
			raceOut, raceErr := raceCmd.CombinedOutput()
			cancel()

			if raceErr != nil && strings.Contains(string(raceOut), "WARNING: DATA RACE") {
				receipt.Record("go_race", "go test -race", ReceiptHealed, "repaired data race")
				fmt.Printf("⚠️ [DATA RACE DETECTED] Concurrency hazard found during 'go test -race'!\n")
				raceDetail := ParseRaceReport(string(raceOut))
				targetBase := ""
				if raceDetail != nil {
					if raceDetail.WriteFile != "" {
						targetBase = raceDetail.WriteFile
					} else if raceDetail.ReadFile != "" {
						targetBase = raceDetail.ReadFile
					}
				}
				if targetBase == "" && plan != nil && plan.TargetFile != "" {
					targetBase = filepath.Base(plan.TargetFile)
				}
				if raceDetail != nil && targetBase != "" {
					raceTargetFile := filepath.Join(checkRootDir, targetBase)
					for _, fc := range filesToCheck {
						if filepath.Base(fc) == targetBase {
							raceTargetFile = fc
							break
						}
					}
					raceSrc, err := os.ReadFile(raceTargetFile)
					if err == nil {
						racePrompt := raceDetail.BuildRaceFixPrompt(string(raceSrc), targetBase)
						fmt.Printf("🤖 [SLM QWEN-CODER] Fixing data race in %s...\n", targetBase)
						fixedCode, err := o.slmClient.GenerateCode(`You are a Go concurrency expert. Fix the data race cleanly using surgical <<<<<<< SEARCH / ======= / >>>>>>> REPLACE blocks (mandatory for files over 100 lines). Output ONLY patch blocks or valid Go code.`, racePrompt)
						if err == nil {
							formattedRace, isSurg, patchErr := ApplyPatchOrFullCodeForFile(raceTargetFile, raceSrc, fixedCode)
							if isSurg {
								fmt.Printf("✂️ [SURGICAL PATCH] Applied race fix patch to %s\n", targetBase)
							}
							if isSurg || patchErr == nil || len(formattedRace) >= len(raceSrc)*8/10 {
								_ = os.WriteFile(raceTargetFile, formattedRace, 0644)
							} else {
								fmt.Printf("⚠️ [TRUNCATION GUARD] Skipping broken/truncated race rewrite of %s (%d -> %d bytes: %v)\n", targetBase, len(raceSrc), len(formattedRace), patchErr)
							}
						}
					}
				}
				lastErrorReport = fmt.Sprintf("Data race detected in round %d:\n%s", round, string(raceOut))
				continue // NEVER fall through to ReceiptPassed when raceErr != nil
			}
			if raceErr != nil {
				receipt.Record("go_race", "go test -race", ReceiptFailed, "go test -race failed")
				lastErrorReport = fmt.Sprintf("go test -race failed in round %d:\n%s", round, string(raceOut))
				continue
			}
			receipt.Record("go_race", "go test -race", ReceiptPassed, "")

			// Check for Goroutine Leaks if package uses concurrency constructs
			if HasConcurrentConstructs(checkRootDir) {
				if leakRes, _ := CheckGoroutineLeaks(ctx, checkRootDir); leakRes != nil && leakRes.LeakedCount > 0 {
					receipt.Record("goroutine_leaks", "leaks", ReceiptHealed, fmt.Sprintf("%d leak(s)", leakRes.LeakedCount))
					leakPrompt := leakRes.FormatLeakPrompt()
					fmt.Printf("🚰 [GOROUTINE LEAK] Lingering goroutines detected in %s:\n%s\n", filepath.Base(checkRootDir), leakPrompt)
					o.repairCompilationErrors(ctx, plan, filesToCheck, leakPrompt)
					lastErrorReport = fmt.Sprintf("Goroutine leaks in round %d:\n%s", round, leakPrompt)
					continue
				}
				receipt.Record("goroutine_leaks", "leaks", ReceiptPassed, "0 leaks")
				fmt.Printf("🚰 [GOROUTINE LEAK] Goroutine termination clean (0 leaks detected).\n")
			} else {
				receipt.Record("goroutine_leaks", "leaks", ReceiptSkipped, "no concurrency")
			}

			// Step 3.5: Mutation Testing via 'gremlins' (validates test assertion strength)
			mutPassed, mutReport := RunMutationTesting(ctx, checkRootDir)
			if !mutPassed {
				receipt.Record("gremlins", "gremlins", ReceiptHealed, "strengthened assertions")
				fmt.Printf("🧬 [MUTATION TESTING] Surviving mutant(s) detected by gremlins:\n%s\n", mutReport)
				lastErrorReport = fmt.Sprintf("Surviving mutants in round %d:\n%s", round, mutReport)
				if stagnation.Record("mutant", mutReport) {
					receipt.Record("gremlins", "gremlins", ReceiptFailed, "stagnation breaker")
					fmt.Printf("🛑 [STAGNATION BREAKER] Identical surviving mutants repeated %d rounds in a row; aborting early to save tokens.\n", stagnation.repeats)
					break
				}
				testFiles, _ := filepath.Glob(filepath.Join(targetDir, "*_test.go"))
				repairTargets := filesToCheck
				if len(testFiles) > 0 {
					repairTargets = testFiles
				}
				o.repairCompilationErrors(ctx, plan, repairTargets, mutReport)
				continue
			}
			if mutReport != "" {
				receipt.Record("gremlins", "gremlins", ReceiptPassed, mutReport)
				fmt.Printf("🧬 [MUTATION TESTING] Clean (%s).\n", mutReport)
			} else {
				receipt.Record("gremlins", "gremlins", ReceiptSkipped, "not in PATH")
			}

			// Step 3.6: Short Fuzz Testing via 'go test -fuzz' (auto-runs when Fuzz* targets exist)
			if fuzzRan, fuzzFailed, fuzzSummary := RunPackageShortFuzz(ctx, targetDir, 2*time.Second); fuzzRan > 0 {
				if len(fuzzFailed) > 0 {
					receipt.Record("fuzz", "go test -fuzz", ReceiptHealed, fmt.Sprintf("%d crash(es)", len(fuzzFailed)))
					fmt.Printf("🧪 [FUZZ TESTING] Crash/panic detected:\n%s\n", fuzzSummary)
					lastErrorReport = fmt.Sprintf("Fuzz crash in round %d:\n%s", round, fuzzSummary)
					if stagnation.Record("fuzz", fuzzSummary) {
						receipt.Record("fuzz", "go test -fuzz", ReceiptFailed, "stagnation breaker")
						fmt.Printf("🛑 [STAGNATION BREAKER] Identical fuzz crash repeated %d rounds in a row; aborting early.\n", stagnation.repeats)
						break
					}
					o.repairCompilationErrors(ctx, plan, filesToCheck, fuzzSummary)
					continue
				}
				receipt.Record("fuzz", "go test -fuzz", ReceiptPassed, fuzzSummary)
				fmt.Printf("🧪 [FUZZ TESTING] Clean (%s).\n", fuzzSummary)
			} else {
				receipt.Record("fuzz", "go test -fuzz", ReceiptSkipped, "no Fuzz* targets")
			}

			// Step 3.7: Escape Analysis (-gcflags=-m) & Quick Benchmarks (-benchmem)
			if escapes, escErr := RunEscapeAnalysis(ctx, targetDir); escErr == nil {
				escSummary := FormatEscapeSummary(escapes, filesToCheck)
				receipt.Record("escape", "escape", ReceiptInfo, escSummary)
				fmt.Printf("📦 [ESCAPE ANALYSIS] %s\n", escSummary)
			}
			if benches, benchErr := RunQuickBenchmarks(ctx, targetDir); benchErr == nil && len(benches) > 0 {
				benchSummary := FormatBenchmarkSummary(benches)
				receipt.Record("bench", "benchmem", ReceiptInfo, benchSummary)
				fmt.Printf("⚡ [BENCHMARKS] %s\n", benchSummary)
			}

			receipt.Succeeded = true
			receiptStr := receipt.FormatCompact()
			fmt.Println("🎉 [TDD SUCCESS] All compiler diagnostics clean, go vet clean, tests passed 100%, and race detector clean!")
			fmt.Println(receiptStr)
			if o.currentTx != nil {
				if o.autoCommit {
					_ = o.currentTx.CommitWithGoal(plan.Goal)
				} else {
					o.currentTx.Commit()
				}
			}
			return true, fmt.Sprintf("All compiler diagnostics clean, go vet clean, and all unit tests passed successfully.\n%s", receiptStr), nil
		}

		receipt.Record("go_test", "go test", ReceiptHealed, "repaired test failure")

		fmt.Printf("⚠️ [SEMANTIC TEST FAILURE] Unit tests failed after clean compilation:\n%s\n", testReport)
		lastErrorReport = fmt.Sprintf("Test assertion failure in round %d:\n%s", round, testReport)

		// In Human Mode: Capture Delve snapshot and present failure context to human developer
		if o.humanMode {
			var snapPrompt string
			targetDir := filepath.Dir(plan.TargetFile)
			failures := ParseTestFailures(testReport, targetDir)
			if len(failures) > 0 && failures[0].LineNumber > 0 && failures[0].TestFile != "" {
				f := failures[0]
				testDir := targetDir
				for _, fc := range filesToCheck {
					if filepath.Base(fc) == filepath.Base(f.TestFile) {
						testDir = filepath.Dir(fc)
						break
					}
				}
				snapCtx, snapCancel := context.WithTimeout(ctx, 8*time.Second)
				snapshot, err := debug.CaptureTestSnapshot(snapCtx, debug.OneShotSession{
					TargetDir: testDir,
					TestName:  f.TestName,
					File:      f.TestFile,
					Line:      f.LineNumber,
				})
				snapCancel()
				if err == nil && snapshot != nil {
					snapPrompt = snapshot.FormatSnapshotPrompt()
					fmt.Printf("   ✅ [DELVE] Snapshot captured successfully (%d locals, %d args)\n", len(snapshot.Locals), len(snapshot.Arguments))
				}
			}

			humanFixCtx := HumanPromptContext{
				Goal:           plan.Goal,
				TargetFile:     plan.TargetFile,
				TestFailures:   testReport,
				DelveSnapshot:  snapPrompt,
				Round:          round,
			}
			promptPath, _ := GenerateHumanPromptFile(o.workspaceDir, humanFixCtx)
			WaitForHumanConfirmation(filepath.Base(plan.TargetFile), promptPath)

			// Clean and format edits
			for _, fc := range filesToCheck {
				if fcBytes, err := os.ReadFile(fc); err == nil {
					formattedFC, _, _ := ApplyPatchOrFullCodeForFile(fc, fcBytes, string(fcBytes))
					_ = os.WriteFile(fc, formattedFC, 0644)
				}
			}
			continue
		}

		// Ask Qwen-Coder to repair the test failure
		fmt.Printf("🤖 [SLM QWEN-CODER] Repairing semantic logic based on test failure trace...\n")
		o.repairTestFailures(ctx, plan, filesToCheck, testReport)
	}

	receipt.Succeeded = false
	if receiptStr := receipt.FormatCompact(); receiptStr != "" {
		lastErrorReport = lastErrorReport + "\n" + receiptStr
	}

	// SOTA: If max rounds exceeded, trigger Rollback
	if o.currentTx != nil {
		fmt.Printf("🔄 [TRANSACTION ROLLBACK] Reverting workspace changes due to unresolvable errors after %d rounds...\n", maxRounds)
		_ = o.currentTx.Rollback()
	}

	return false, lastErrorReport, nil
}

func (o *Orchestrator) repairCompilationErrors(ctx context.Context, plan *ImpactPlan, filesToCheck []string, filteredDiag string) {
	systemPrompt := `You are an expert Go programmer. Fix the reported compiler, vet, or linter errors in the provided Go file.
PREFER surgical search-and-replace blocks (mandatory for files over 100 lines to avoid truncation):
<<<<<<< SEARCH
[exact lines to replace]
=======
[replacement lines]
>>>>>>> REPLACE

You may output multiple SEARCH/REPLACE blocks. Output ONLY the patch blocks (or full Go code for tiny files), with no markdown fences or explanations.`

	seenFiles := make(map[string]bool)
	for _, f := range filesToCheck {
		baseName := filepath.Base(f)
		cleanPath := filepath.Clean(f)
		if seenFiles[cleanPath] {
			continue
		}
		seenFiles[cleanPath] = true
		if strings.Contains(filteredDiag, cleanPath) || strings.Contains(filteredDiag, baseName) {
			var otherFilesContext strings.Builder
			for _, otherFile := range filesToCheck {
				if otherFile != f && !strings.HasSuffix(otherFile, "_test.go") {
					otherBytes, err := os.ReadFile(otherFile)
					if err == nil {
						otherFilesContext.WriteString(fmt.Sprintf("\n--- Content of %s (already declared in package) ---\n%s\n", filepath.Base(otherFile), string(otherBytes)))
					}
				}
			}

			content, err := os.ReadFile(f)
			if err != nil {
				continue
			}

			canonicalCtx := BuildCanonicalExampleContext(o.workspaceDir, filteredDiag, 2500)
			if canonicalCtx != "" {
				fmt.Printf("📖 [CANONICAL EXAMPLE] Injecting real repo exemplar into repair prompt (%d bytes)\n", len(canonicalCtx))
			}

			// Chunked multi-hunk guard for 9B SLMs: if a single file has >6 simultaneous errors,
			// focus this round on the first 5 errors so Qwen emits small, 100%-accurate SEARCH/REPLACE blocks.
			focusedDiag, chunkNote := focusDiagnosticsChunk(filteredDiag, 5)
			if chunkNote != "" {
				fmt.Printf("🧩 [CHUNKED REPAIR] %s\n", chunkNote)
			}

			userPromptFix := fmt.Sprintf(`File to fix: %s
Current content:
%s

Compiler error output:
%s%s

Package Context (types and functions already declared in this package):
%s%s

Goal was:
%s

Fix all errors shown above in %s.
CRITICAL RULES:
1. Do NOT redeclare ANY types, structs, interfaces, methods, or variables already defined in the package context above.
2. In data model files (such as model.go), ONLY define data structures, types, and constants (like Task, Priority). Do NOT declare services or service methods (like MemoryTaskService or its methods) in model.go!
3. If this is a test file, ONLY call methods and functions declared in the Package Context above. Note that ListTasks is a method on svc (e.g. svc.ListTasks() or svc.ListTasks(priority)), NOT a standalone function!
4. In Go, unused local variables cause compiler errors ("declared and not used"). Ensure every declared variable is meaningfully used in logic or assertions (do NOT blindly mask return values or errors with '_' when they should be checked).
5. PREFER surgical <<<<<<< SEARCH / ======= / >>>>>>> REPLACE blocks targeting ONLY the broken lines in %s (do NOT rewrite the whole file if it is long, to avoid truncation). Output ONLY the patch blocks or valid Go code, without markdown fences or explanations:`, baseName, string(content), focusedDiag, chunkNote, otherFilesContext.String(), canonicalCtx, plan.Goal, baseName, baseName)

			fmt.Printf("🤖 [SLM QWEN-CODER] Repairing %s based on compiler feedback...\n", baseName)
			fixedCode, err := o.slmClient.GenerateCode(systemPrompt, userPromptFix)
			if err == nil {
				formatted, isSurg, patchErr := ApplyPatchOrFullCodeForFile(f, content, fixedCode)
				if isSurg {
					fmt.Printf("✂️ [SURGICAL PATCH] Applied search-and-replace block to %s\n", baseName)
				} else if patchErr != nil && len(content) > 0 && len(formatted) < len(content)*8/10 {
					fmt.Printf("⚠️ [TRUNCATION GUARD] Skipping broken/truncated whole-file rewrite of %s (%d -> %d bytes: %v)\n", baseName, len(content), len(formatted), patchErr)
					continue
				}
				_ = os.WriteFile(f, formatted, 0644)
			}
		}
	}
}

func (o *Orchestrator) repairTestFailures(ctx context.Context, plan *ImpactPlan, filesToCheck []string, testReport string) {
	systemPrompt := `You are an expert Go programmer. The code compiles without syntax errors, but the unit tests failed. Analyze the failure trace and fix the logic in either the implementation or the test assertion.
PREFER surgical search-and-replace blocks (mandatory for files over 100 lines to avoid truncation):
<<<<<<< SEARCH
[exact lines to replace]
=======
[replacement lines]
>>>>>>> REPLACE

Output ONLY the patch blocks (or full Go code for tiny files), without markdown fences or explanations.`

	targetDir := filepath.Dir(plan.TargetFile)
	failures := ParseTestFailures(testReport, targetDir)
	if len(failures) > 0 {
		fmt.Printf("✂️ [SURGICAL TEST FILTER] Extracted %d failing test assertion(s):\n", len(failures))
		for i := range failures {
			f := &failures[i]
			fmt.Printf("   • %s at %s:%d: %s\n", f.TestName, f.TestFile, f.LineNumber, f.FailureMessage)

			// Resolve the directory where the failing test file actually resides
			testDir := targetDir
			for _, fc := range filesToCheck {
				if filepath.Base(fc) == filepath.Base(f.TestFile) {
					testDir = filepath.Dir(fc)
					break
				}
			}

			// One-shot Ephemeral Delve Snapshot
			if f.LineNumber > 0 && f.TestFile != "" {
				fmt.Printf("   🐛 [DELVE] Capturing ephemeral runtime snapshot at %s:%d...\n", filepath.Base(f.TestFile), f.LineNumber)
				snapCtx, snapCancel := context.WithTimeout(ctx, 8*time.Second)
				snapshot, err := debug.CaptureTestSnapshot(snapCtx, debug.OneShotSession{
					TargetDir: testDir,
					TestName:  f.TestName,
					File:      f.TestFile,
					Line:      f.LineNumber,
				})
				snapCancel()
				if err == nil && snapshot != nil {
					f.RuntimeSnapshot = snapshot.FormatSnapshotPrompt()
					fmt.Printf("   ✅ [DELVE] Snapshot captured successfully (%d locals, %d args)\n", len(snapshot.Locals), len(snapshot.Arguments))
				} else if err != nil {
					fmt.Printf("   ⚠️ [DELVE] Snapshot skipped: %v\n", err)
				}
			}
		}
	}

	// Determine candidate files to repair
	candidateFiles := make(map[string]bool)
	failingDirs := make(map[string]bool)
	if len(failures) > 0 {
		for _, fail := range failures {
			if fail.TestFile != "" {
				candidateFiles[filepath.Base(fail.TestFile)] = true
				candidateFiles[fail.TestFile] = true
				for _, fc := range filesToCheck {
					if filepath.Base(fc) == filepath.Base(fail.TestFile) {
						absD, _ := filepath.Abs(filepath.Dir(fc))
						failingDirs[absD] = true
					}
				}
			}
			if strings.Contains(fail.TestedFuncSnippet, "// Found in ") {
				lines := strings.Split(fail.TestedFuncSnippet, "\n")
				if len(lines) > 0 {
					target := strings.TrimPrefix(lines[0], "// Found in ")
					target = strings.TrimSuffix(target, ":")
					target = strings.TrimSpace(target)
					if target != "" {
						candidateFiles[target] = true
					}
				}
			}
		}
		// Include referencing implementation files in the failing package (e.g. service.go)
		for _, refFile := range plan.ReferencingFiles {
			absRefDir, _ := filepath.Abs(filepath.Dir(refFile))
			if len(failingDirs) == 0 || failingDirs[absRefDir] {
				candidateFiles[filepath.Base(refFile)] = true
				candidateFiles[refFile] = true
			}
		}
	}

	seenFiles := make(map[string]bool)
	for _, f := range filesToCheck {
		baseName := filepath.Base(f)
		cleanPath := filepath.Clean(f)
		if seenFiles[cleanPath] {
			continue
		}
		seenFiles[cleanPath] = true

		// Do not mutate plan.TargetFile (e.g. model.go) during test failure repair unless explicitly named in test report
		if f == plan.TargetFile && !strings.Contains(testReport, baseName) {
			continue
		}

		shouldRepair := false
		if len(candidateFiles) > 0 {
			shouldRepair = candidateFiles[baseName] || candidateFiles[cleanPath] || candidateFiles[f]
		} else {
			shouldRepair = strings.Contains(testReport, baseName)
		}

		if !shouldRepair {
			continue
		}

		content, err := os.ReadFile(f)
		if err != nil {
			continue
		}

		var otherFilesContext strings.Builder
		for _, otherFile := range filesToCheck {
			if otherFile != f && !strings.HasSuffix(otherFile, "_test.go") {
				otherBytes, err := os.ReadFile(otherFile)
				if err == nil {
					otherFilesContext.WriteString(fmt.Sprintf("\n--- Content of %s (already declared in package) ---\n%s\n", filepath.Base(otherFile), string(otherBytes)))
				}
			}
		}

		var userPrompt string
		if len(failures) > 0 {
			userPrompt = BuildSurgicalTestPrompt(plan.Goal, failures, f, string(content))
			if otherFilesContext.Len() > 0 {
				userPrompt += fmt.Sprintf("\n\nPackage Context (types and functions already declared in this package):\n%s\nCRITICAL: Do NOT redeclare ANY types, structs, or functions already declared in package context above.\nPREFER surgical <<<<<<< SEARCH / ======= / >>>>>>> REPLACE blocks for %s ONLY, without markdown fences:", otherFilesContext.String(), baseName)
			}
		} else {
			userPrompt = fmt.Sprintf(`Goal: %s

Unit test execution failure:
%s

You are fixing: %s
Current content of %s:
%s

Package Context (types already declared in this package):
%s

Fix the discrepancy so that all tests pass. Do NOT redeclare structs or types from other files.
PREFER surgical <<<<<<< SEARCH / ======= / >>>>>>> REPLACE blocks targeting ONLY the failing lines in %s, without markdown fences or explanations:`, plan.Goal, testReport, baseName, baseName, string(content), otherFilesContext.String(), baseName)
		}

		fixedCode, err := o.slmClient.GenerateCode(systemPrompt, userPrompt)
		if err == nil {
			formatted, isSurg, patchErr := ApplyPatchOrFullCodeForFile(f, content, fixedCode)
			if isSurg {
				fmt.Printf("✂️ [SURGICAL PATCH] Applied search-and-replace block to %s\n", baseName)
			} else if patchErr != nil && len(content) > 0 && len(formatted) < len(content)*8/10 {
				fmt.Printf("⚠️ [TRUNCATION GUARD] Skipping broken/truncated whole-file rewrite of %s (%d -> %d bytes: %v)\n", baseName, len(content), len(formatted), patchErr)
				continue
			}
			_ = os.WriteFile(f, formatted, 0644)
			fmt.Printf("📝 Repaired %s for test failure.\n", baseName)
		}
	}
}

func (o *Orchestrator) ensureFeatureTests(ctx context.Context, plan *ImpactPlan, targetDir string, filesToCheck *[]string) bool {
	if plan != nil && strings.HasSuffix(plan.TargetFile, "_test.go") {
		fmt.Printf("ℹ️ [CLOSED-LOOP TDD] Goal already targets test file %s; skipping extra test generation.\n", filepath.Base(plan.TargetFile))
		return false
	}
	if plan != nil && strings.Contains(filepath.ToSlash(plan.TargetFile), "/mocks/") {
		fmt.Printf("ℹ️ [CLOSED-LOOP TDD] Target %s is in a mocks/ package; skipping test generation.\n", filepath.Base(plan.TargetFile))
		return false
	}
	fmt.Printf("🧪 [CLOSED-LOOP TDD] Evaluating test coverage for goal: \"%s\"...\n", plan.Goal)

	// 1. Locate primary test file in target directory or across impacted packages
	var testFile string
	entries, err := os.ReadDir(targetDir)
	if err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), "_test.go") {
				testFile = filepath.Join(targetDir, e.Name())
				break
			}
		}
	}

	if testFile == "" {
		for _, f := range *filesToCheck {
			if strings.HasSuffix(f, "_test.go") {
				testFile = f
				break
			}
		}
	}

	if testFile == "" {
		baseName := strings.TrimSuffix(filepath.Base(plan.TargetFile), ".go")
		testFile = filepath.Join(targetDir, baseName+"_test.go")
	}

	// 2. Discover existing test functions via AST
	var existingTestNames []string
	fset := token.NewFileSet()
	if node, err := parser.ParseFile(fset, testFile, nil, 0); err == nil {
		for _, decl := range node.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && strings.HasPrefix(fn.Name.Name, "Test") {
				existingTestNames = append(existingTestNames, fn.Name.Name)
			}
		}
	}

	// 2.5 Check coverage of the test file's package
	testPkgDir := filepath.Dir(testFile)
	var coverageHint string
	if uncoveredBlocks, covErr := AnalyzeCoverage(ctx, testPkgDir); covErr == nil && len(uncoveredBlocks) > 0 {
		fmt.Printf("📊 [COVERAGE] Found %d uncovered code block(s) in %s\n", len(uncoveredBlocks), filepath.Base(testPkgDir))
		coverageHint = "\n" + FormatUncoveredPrompt(uncoveredBlocks) + "\n"
	}

	// 3. Ask Clef decision model if new tests are needed for the goal
	state := fmt.Sprintf("Goal: %s\nExisting test functions in %s:\n%s",
		plan.Goal, filepath.Base(testFile), strings.Join(existingTestNames, ", "))
	query := "Do the existing tests verify all new behaviors and edge cases described in the goal, or do we need new unit tests?"
	options := []string{"needs_new_tests", "already_covered"}

	decision, probs, err := o.decisionClient.DecideChoice(state, query, options)
	if err != nil {
		decision = "needs_new_tests"
	}
	fmt.Printf("🎯 [CLEF] Test Coverage Evaluation: '%s' (Probabilities: %+v)\n", decision, probs)

	if decision == "already_covered" && coverageHint == "" {
		fmt.Printf("ℹ️ [CLOSED-LOOP TDD] Existing tests already cover the goal. Proceeding with execution.\n")
		return false
	}

	// 4. Read package context (implementation files)
	var pkgContext strings.Builder
	for _, f := range *filesToCheck {
		if !strings.HasSuffix(f, "_test.go") {
			if content, err := os.ReadFile(f); err == nil {
				pkgContext.WriteString(fmt.Sprintf("\n--- %s ---\n%s\n", filepath.Base(f), string(content)))
			}
		}
	}

	testFileBytes, _ := os.ReadFile(testFile)
	if len(testFileBytes) == 0 {
		pkgName := "main"
		if node, err := parser.ParseFile(fset, plan.TargetFile, nil, parser.PackageClauseOnly); err == nil {
			pkgName = node.Name.Name
		}
		testFileBytes = []byte(fmt.Sprintf("package %s\n\nimport (\n\t\"testing\"\n)\n", pkgName))
	}

	// 5. Ask Qwen-Coder to generate the new test functions
	systemPrompt := `You are an expert Go programmer writing idiomatic, production-grade unit tests.
Write clear Go unit test functions (TestXxx(t *testing.T)) verifying the new functionality and edge cases.
Output search-and-replace blocks (<<<<<<< SEARCH ... >>>>>>> REPLACE) to append the new tests, OR output the complete updated test file. Do not include markdown fences or explanations.`

	userPrompt := fmt.Sprintf(`Goal:
%s

Package Implementation:
%s
%s
Current content of %s:
%s

Existing test functions: %s

Task:
Write new unit test function(s) in %s specifically testing the new features, edge cases, and validations required by the goal.
CRITICAL RULES:
1. ONLY call functions, methods, and constructors that actually exist in the Package Implementation above. Note that ListTasks is a method on svc (e.g. svc.ListTasks() or svc.ListTasks(priority)), NOT a standalone function!
2. Keep the new test suite concise: 1-2 focused test functions (<60 lines total). Do NOT invent mocks for third-party libraries not already mocked in the package.
3. Ensure proper assertions with t.Errorf, t.Fatalf, or table-driven subtests (t.Run). Never leave empty if-branches (SA9003) and never pass nil context (use context.Background()).
4. Every declared variable must be used in an assertion or call (avoid "declared and not used" compiler errors).
5. Keep all existing test functions intact.
6. Output surgical search-and-replace blocks or the complete updated test file:`,
		plan.Goal, pkgContext.String(), coverageHint, filepath.Base(testFile), string(testFileBytes), strings.Join(existingTestNames, ", "), filepath.Base(testFile))

	fmt.Printf("🤖 [SLM QWEN-CODER] Generating new unit tests in %s...\n", filepath.Base(testFile))
	newTestCode, err := o.slmClient.GenerateCode(systemPrompt, userPrompt)
	if err != nil {
		fmt.Printf("⚠️ [CLOSED-LOOP TDD] Failed to generate tests: %v. Continuing with existing tests.\n", err)
		return false
	}

	// Snapshot test file before modifying
	if o.currentTx != nil {
		_ = o.currentTx.Snapshot(testFile)
	}

	formattedTest, isSurgical, err := ApplyPatchOrFullCodeForFile(testFile, testFileBytes, newTestCode)
	if err == nil {
		if err := os.WriteFile(testFile, formattedTest, 0644); err == nil {
			if isSurgical {
				fmt.Printf("✂️ [CLOSED-LOOP TDD] Appended new tests surgically to %s\n", filepath.Base(testFile))
			} else {
				fmt.Printf("📝 [CLOSED-LOOP TDD] Updated %s with new test suite\n", filepath.Base(testFile))
			}
			// Ensure test file is in filesToCheck
			found := false
			for _, f := range *filesToCheck {
				if f == testFile {
					found = true
					break
				}
			}
			if !found {
				*filesToCheck = append(*filesToCheck, testFile)
			}
			return true
		}
	} else {
		fmt.Printf("⚠️ [CLOSED-LOOP TDD] Patching test file returned warning: %v\n", err)
	}

	return false
}

func (o *Orchestrator) runPackageTests(ctx context.Context, dir string) (bool, string) {
	cmd := exec.CommandContext(ctx, "go", "test", "-v", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	outStr := strings.TrimSpace(string(out))
	if err == nil && !strings.Contains(outStr, "--- FAIL:") {
		return true, outStr
	}
	return false, outStr
}

func (o *Orchestrator) runGoModTidy(ctx context.Context, dir string) error {
	cmd := exec.CommandContext(ctx, "go", "mod", "tidy")
	cmd.Dir = dir
	return cmd.Run()
}

func (o *Orchestrator) generateDynamicFileOptions(goal string) []string {
	baseOptions := []string{"main.go", "service.go", "client.go", "model.go", "handler.go", "util.go"}
	seen := make(map[string]bool)
	for _, opt := range baseOptions {
		seen[opt] = true
	}

	words := strings.Fields(strings.ToLower(goal))
	for _, w := range words {
		clean := strings.Trim(w, ",.;:\"'()[]{}")
		if len(clean) > 3 && !seen[clean+".go"] {
			if clean != "with" && clean != "from" && clean != "that" && clean != "this" && clean != "file" && clean != "code" && clean != "make" && clean != "create" {
				candidate := clean + ".go"
				baseOptions = append(baseOptions, candidate)
				seen[candidate] = true
			}
		}
	}

	return baseOptions
}

// ---------------------------------------------------------------------------
// Monolithic Flow & MCP Handlers
// ---------------------------------------------------------------------------

func (o *Orchestrator) RunGoal(ctx context.Context, goal string) error {
	modeStr := "neuro-symbolic"
	if o.humanMode {
		modeStr = "human"
	}
	trace := InitTrace(modeStr, goal, o.workspaceDir, o.tracePath)
	if o.ruleMode != "" {
		trace.RuleInjectionMode = string(o.ruleMode)
	} else {
		trace.RuleInjectionMode = string(RuleModeZeroToken)
	}
	startMetrics := metrics.DefaultTracker.GetSummary()
	finishTrace := func(success bool, errMsg string) {
		endMetrics := metrics.DefaultTracker.GetSummary()
		trace.TotalPromptTokens = endMetrics.TotalPromptToks - startMetrics.TotalPromptToks
		trace.TotalOutputTokens = endMetrics.TotalOutputToks - startMetrics.TotalOutputToks
		trace.FirstPassSuccess = success && trace.VerificationRounds <= 1
		_ = trace.Finish(success, errMsg)
	}

	fmt.Printf("\n🚀 [ORCHESTRATOR] Starting %s Execution for:\n   \"%s\"\n\n", strings.ToUpper(modeStr), goal)

	plan, err := o.PlanImpact(ctx, goal)
	if err != nil {
		finishTrace(false, err.Error())
		return err
	}
	trace.TargetFile = plan.TargetFile

	if err := o.ApplyFeature(ctx, plan); err != nil {
		finishTrace(false, err.Error())
		return err
	}

	clean, report, err := o.VerifyAndAutofix(ctx, plan)
	if err != nil {
		finishTrace(false, err.Error())
		return err
	}
	if !clean {
		finishTrace(false, report)
		return fmt.Errorf("verification incomplete: %s", report)
	}

	finishTrace(true, "")
	return nil
}

func (o *Orchestrator) RunGoalWithSummary(ctx context.Context, goal string) (string, error) {
	if err := o.RunGoal(ctx, goal); err != nil {
		return "", err
	}
	summary := fmt.Sprintf("✅ Goal successfully executed: '%s'. Code changes applied and verified with gopls and unit tests.", goal)
	if o.lastReceipt != nil {
		if rc := o.lastReceipt.FormatCompact(); rc != "" {
			summary += "\n" + rc
		}
	}
	return summary, nil
}

// ExplainHarness returns a live introspection report of active guardrails, rules, tool workflows, and last receipt.
func (o *Orchestrator) ExplainHarness(ctx context.Context, scope, format string) (string, error) {
	return ExplainHarness(ctx, o.workspaceDir, ExplainOptions{
		Scope:       scope,
		Format:      format,
		HumanMode:   o.humanMode,
		RuleMode:    o.ruleMode,
		TracePath:   o.tracePath,
		LastReceipt: o.lastReceipt,
	})
}

// LastReceipt returns the most recent Phase 3 VerificationReceipt, if any.
func (o *Orchestrator) LastReceipt() *VerificationReceipt {
	return o.lastReceipt
}

func (o *Orchestrator) PlanImpactJSON(ctx context.Context, goal string) (string, error) {
	plan, err := o.PlanImpact(ctx, goal)
	if err != nil {
		return "", err
	}
	o.lastPlan = plan
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return plan.Summary, nil
	}
	return string(data), nil
}

func (o *Orchestrator) ApplyFeatureFromPlan(ctx context.Context, planJSON string) (string, error) {
	plan := o.lastPlan
	if planJSON != "" {
		var customPlan ImpactPlan
		if err := json.Unmarshal([]byte(planJSON), &customPlan); err == nil && customPlan.TargetFile != "" {
			plan = &customPlan
		}
	}
	if plan == nil {
		return "", fmt.Errorf("no active plan found; please run go_plan_impact first")
	}

	// In Human Mode over MCP: do not block stdio reading stdin!
	// Return the complete surgical prompt for the IDE/Continue chat so the human or IDE agent can apply it.
	if o.humanMode {
		var topoNames []string
		var upstreamContracts strings.Builder
		if pkgs, err := DiscoverTopologicalPackages(o.workspaceDir); err == nil && len(pkgs) > 1 {
			for _, pkg := range pkgs {
				topoNames = append(topoNames, pkg.Name)
				upstreamContracts.WriteString(ExtractExportedPackageSkeleton(pkg) + "\n")
			}
		}
		ifaceGaps, _ := CheckMissingInterfaceMethods(ctx, o.workspaceDir)
		beforeBytes, _ := os.ReadFile(plan.TargetFile)

		humanCtx := HumanPromptContext{
			Goal:              plan.Goal,
			TargetFile:        plan.TargetFile,
			TargetSymbol:      plan.TargetSymbol,
			TopologicalDAG:    topoNames,
			ReferencingFiles:  plan.ReferencingFiles,
			UpstreamContracts: upstreamContracts.String(),
			InterfaceGaps:     ifaceGaps,
			CurrentContent:    string(beforeBytes),
		}

		promptPath, _ := GenerateHumanPromptFile(o.workspaceDir, humanCtx)
		promptBytes, _ := os.ReadFile(promptPath)
		return fmt.Sprintf("🧑‍💻 [HUMAN LLM MODE - READY]\nSurgical Context generated at: %s\n\n%s\n👉 Apply your edits in the IDE and then call 'go_verify_and_autofix' to run the verification pipeline.", promptPath, string(promptBytes)), nil
	}

	if err := o.ApplyFeature(ctx, plan); err != nil {
		return "", err
	}
	return fmt.Sprintf("✅ [PHASE 2 SUCCESS] Code changes successfully applied to %s.", plan.TargetFile), nil
}

func (o *Orchestrator) VerifyAndAutofixSummary(ctx context.Context) (string, error) {
	plan := o.lastPlan
	if plan == nil {
		clean, report := o.verifyWorkspaceDeterministic(ctx)
		return fmt.Sprintf("Clean: %v. Report:\n%s", clean, report), nil
	}

	clean, report, err := o.VerifyAndAutofix(ctx, plan)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Clean: %v. Report: %s", clean, report), nil
}

// VerifyWorkspaceDeterministic runs 0-token workspace verification (go build, go vet, ruleguard, go test -v -race with idle watchdog)
// without requiring gopls or an SLM client.
func VerifyWorkspaceDeterministic(ctx context.Context, workspaceDir string) (bool, string) {
	o := &Orchestrator{workspaceDir: workspaceDir}
	return o.verifyWorkspaceDeterministic(ctx)
}

// verifyWorkspaceDeterministic runs 0-token workspace verification (go build, go vet, ruleguard, go test -race with idle watchdog)
// with HATEOAS compact output (STATUS + surgical ±5-line SNIPPETs + NEXT_STEP) so small local SLMs chain autofix loops cleanly.
func (o *Orchestrator) verifyWorkspaceDeterministic(ctx context.Context) (bool, string) {
	var sections []string
	var failDiag strings.Builder
	allClean := true
	firstFailedStep := ""

	runStep := func(name string, bin string, args ...string) bool {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = o.workspaceDir
		out, err := cmd.CombinedOutput()
		trimmed := strings.TrimSpace(string(out))
		if err != nil {
			allClean = false
			if firstFailedStep == "" {
				firstFailedStep = name
			}
			if trimmed == "" {
				trimmed = err.Error()
			}
			// Keep deadlock/stack traces compact for small context windows without hiding actual test failures at the tail
			trimmed = compactStepFailureOutput(name, trimmed, 3200)
			sections = append(sections, fmt.Sprintf("❌ [%s] FAILED:\n%s", name, trimmed))
			failDiag.WriteString(trimmed)
			failDiag.WriteString("\n")
			return false
		}
		if trimmed == "" {
			sections = append(sections, fmt.Sprintf("✅ [%s] PASS", name))
		} else {
			sections = append(sections, fmt.Sprintf("✅ [%s] PASS:\n%s", name, trimmed))
		}
		return true
	}

	filter := mcp.GetVerifyFilter(ctx)
	pkgPattern := filter.Pkg
	if pkgPattern == "" {
		pkgPattern = strings.TrimSpace(os.Getenv("GOJIG_TEST_PKG"))
	}
	buildPattern := pkgPattern
	if buildPattern == "" {
		buildPattern = "./..."
	}

	// Build scoped (or all non-ignored) packages using `go test -run=^$` (compiles both main and test packages
	// without writing any compiled binaries into the working tree).
	verifyPkgs := listWorkspacePackages(ctx, o.workspaceDir, buildPattern, false)
	if len(verifyPkgs) == 0 {
		verifyPkgs = []string{buildPattern}
	}
	buildArgs := append([]string{"test", "-run=^$"}, verifyPkgs...)
	if !runStep("go build", "go", buildArgs...) {
		snippets := extractSurgicalSnippets(o.workspaceDir, failDiag.String(), 3)
		if snippets != "" {
			sections = append(sections, snippets)
		}
		sections = append(sections, buildVerifyNextStep(false, firstFailedStep, failDiag.String()))
		return false, strings.Join(sections, "\n\n")
	}
	vetArgs := append([]string{"vet"}, verifyPkgs...)
	runStep("go vet", "go", vetArgs...)

	if ruleFiles, err := filepath.Glob(filepath.Join(o.workspaceDir, ".clef", "*.go")); err == nil && len(ruleFiles) > 0 {
		var absRules []string
		for _, rf := range ruleFiles {
			if abs, aerr := filepath.Abs(rf); aerr == nil {
				absRules = append(absRules, filepath.ToSlash(abs))
			}
		}
		if _, err := exec.LookPath("ruleguard"); err == nil && len(absRules) > 0 {
			cmd := exec.CommandContext(ctx, "ruleguard", "-rules", strings.Join(absRules, ","), "./...")
			cmd.Dir = o.workspaceDir
			cmd.Env = ruleguardEnv()
			out, rerr := cmd.CombinedOutput()
			trimmed := strings.TrimSpace(string(out))
			if rerr != nil {
				filteredDiag := trimmed
				blocked := true
				if HasBaseline(o.workspaceDir) && trimmed != "" {
					parsed := parseLintDiagnostics(o.workspaceDir, strings.Split(trimmed, "\n"))
					if len(parsed) > 0 {
						if b, berr := LoadBaseline(o.workspaceDir); berr == nil {
							type bKey struct{ file, rule, fp string }
							bCounts := make(map[bKey]int, len(b.Entries))
							for _, e := range b.Entries {
								bCounts[bKey{e.File, e.Rule, e.Fingerprint}]++
							}
							seen := make(map[bKey]int)
							var newRaw []string
							for _, d := range parsed {
								k := bKey{d.File, d.Rule, d.Fingerprint}
								if seen[k] < bCounts[k] {
									seen[k]++
								} else {
									newRaw = append(newRaw, d.Raw)
								}
							}
							if len(newRaw) == 0 {
								blocked = false
								sections = append(sections, fmt.Sprintf("✅ [ruleguard] PASS (%d legacy violation(s) frozen in baseline)", len(parsed)))
							} else {
								filteredDiag = strings.Join(newRaw, "\n")
							}
						}
					}
				}
				if blocked {
					allClean = false
					if firstFailedStep == "" {
						firstFailedStep = "ruleguard"
					}
					if filteredDiag == "" {
						filteredDiag = rerr.Error()
					}
					filteredDiag = compactStepFailureOutput("ruleguard", filteredDiag, 3200)
					sections = append(sections, fmt.Sprintf("❌ [ruleguard] FAILED:\n%s", filteredDiag))
					failDiag.WriteString(filteredDiag)
					failDiag.WriteString("\n")
				}
			} else {
				sections = append(sections, "✅ [ruleguard] PASS")
			}
		}
	}

	// Idle-timeout watchdog: run per-package `go test -v -race` so cmd/go streams output live instead of
	// buffering entire packages (which `go test -v ./...` does when multiple packages match).
	// That lets large real-world suites finish naturally while still catching true deadlocks via SIGQUIT.
	idleTimeout := 30 * time.Second
	if rawIdle := strings.TrimSpace(os.Getenv("GOJIG_TEST_IDLE_TIMEOUT")); rawIdle != "" {
		if d, err := time.ParseDuration(rawIdle); err == nil && d > 0 {
			idleTimeout = d
		}
	}
	testPkgs := listTestPackages(ctx, o.workspaceDir, pkgPattern)
	if len(testPkgs) == 0 {
		sections = append(sections, "✅ [go test -race] PASS (no test packages)")
	} else {
		testRun := filter.TestRun
		if testRun == "" {
			testRun = strings.TrimSpace(os.Getenv("GOJIG_TEST_RUN"))
		}
		var failedPkgs []string
		for _, pkg := range testPkgs {
			testArgs := []string{"test", "-v", "-race", "-count=1", "-timeout", "5m"}
			if testRun != "" {
				testArgs = append(testArgs, "-run", testRun)
			}
			testArgs = append(testArgs, pkg)
			testOut, timedOutIdle, testErr := runCmdWithIdleTimeout(ctx, o.workspaceDir, idleTimeout, "go", testArgs...)
			if testErr != nil {
				allClean = false
				if firstFailedStep == "" {
					firstFailedStep = "go test -race"
				}
				trimmed := strings.TrimSpace(string(testOut))
				if trimmed == "" {
					trimmed = testErr.Error()
				} else if timedOutIdle {
					trimmed = trimmed + "\n" + testErr.Error()
				}
				trimmed = compactStepFailureOutput("go test -race", trimmed, 3200)
				failedPkgs = append(failedPkgs, fmt.Sprintf("--- package %s ---\n%s", pkg, trimmed))
			}
		}
		if len(failedPkgs) > 0 {
			joined := strings.Join(failedPkgs, "\n\n")
			sections = append(sections, fmt.Sprintf("❌ [go test -race] FAILED:\n%s", joined))
			failDiag.WriteString(joined)
			failDiag.WriteString("\n")
		} else {
			sections = append(sections, fmt.Sprintf("✅ [go test -race] PASS (%d packages)", len(testPkgs)))
		}
	}

	if !allClean {
		if snippets := extractSurgicalSnippets(o.workspaceDir, failDiag.String(), 3); snippets != "" {
			sections = append(sections, snippets)
		}
	}
	fullReport := strings.Join(sections, "\n\n")
	sections = append(sections, buildVerifyNextStep(allClean, firstFailedStep, fullReport))
	return allClean, strings.Join(sections, "\n\n")
}

func (o *Orchestrator) discoverSymbols() ([]string, map[string]string, error) {
	fset := token.NewFileSet()
	var symbolNames []string
	symbolFileMap := make(map[string]string)
	seen := make(map[string]bool)

	err := filepath.Walk(o.workspaceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			name := info.Name()
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "bin" || name == "node_modules" || name == "poc" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		node, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}

		for _, decl := range node.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if ok && genDecl.Tok == token.TYPE {
				for _, spec := range genDecl.Specs {
					typeSpec, ok := spec.(*ast.TypeSpec)
					if ok {
						name := typeSpec.Name.Name
						if !seen[name] {
							seen[name] = true
							symbolNames = append(symbolNames, name)
							symbolFileMap[name] = path
						}
					}
				}
			}
		}
		return nil
	})

	return symbolNames, symbolFileMap, err
}

func parseReferencingFiles(refOutput string, targetFile string) []string {
	var refFiles []string
	cleanTarget := filepath.Clean(targetFile)
	seen := map[string]bool{cleanTarget: true}

	lines := strings.Split(refOutput, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var filePath string
		if strings.HasPrefix(line, "Located in the file:") {
			filePath = strings.TrimSpace(strings.TrimPrefix(line, "Located in the file:"))
		} else if colonIdx := strings.Index(line, ".go:"); colonIdx != -1 {
			filePath = line[:colonIdx+3]
		}

		if filePath != "" {
			clean := filepath.Clean(filePath)
			if !seen[clean] && !strings.HasSuffix(clean, "_test.go") {
				seen[clean] = true
				refFiles = append(refFiles, clean)
			}
		}
	}
	return refFiles
}

func (o *Orchestrator) DebugSnapshot(ctx context.Context, testName, file string, line int) (string, error) {
	targetDir := o.workspaceDir
	if o.lastPlan != nil && o.lastPlan.TargetFile != "" {
		targetDir = filepath.Dir(o.lastPlan.TargetFile)
	}

	snapCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	snapshot, err := debug.CaptureTestSnapshot(snapCtx, debug.OneShotSession{
		TargetDir: targetDir,
		TestName:  testName,
		File:      file,
		Line:      line,
	})
	if err != nil {
		return "", fmt.Errorf("failed to capture debug snapshot: %w", err)
	}

	raw, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return snapshot.FormatSnapshotPrompt(), nil
	}

	return string(raw), nil
}

func filterDiagnosticsForFiles(rawDiag string, files []string) string {
	trimmed := strings.TrimSpace(rawDiag)
	if trimmed == "" || strings.Contains(trimmed, "No diagnostics") {
		return ""
	}

	fileMap := make(map[string]bool)
	for _, f := range files {
		abs, err := filepath.Abs(f)
		if err == nil {
			fileMap[abs] = true
		}
		fileMap[filepath.Clean(f)] = true
	}

	var relevant []string
	lines := strings.Split(trimmed, "\n")
	currentFileHeader := ""
	var currentFileErrors []string
	inErrorDiag := false

	for _, line := range lines {
		if strings.HasPrefix(line, "File `") {
			if len(currentFileErrors) > 0 && currentFileHeader != "" {
				relevant = append(relevant, currentFileHeader)
				relevant = append(relevant, currentFileErrors...)
			}
			currentFileHeader = ""
			currentFileErrors = nil
			inErrorDiag = false

			parts := strings.Split(line, "`")
			if len(parts) >= 2 {
				f := filepath.Clean(parts[1])
				if fileMap[f] {
					currentFileHeader = line
				}
			}
		} else if currentFileHeader != "" {
			if strings.Contains(line, "[Error]") {
				inErrorDiag = true
				currentFileErrors = append(currentFileErrors, line)
			} else if strings.Contains(line, "[Hint]") || strings.Contains(line, "[Info]") || strings.Contains(line, "[Warning]") {
				inErrorDiag = false
			} else if inErrorDiag && strings.TrimSpace(line) != "" {
				currentFileErrors = append(currentFileErrors, line)
			}
		}
	}
	if len(currentFileErrors) > 0 && currentFileHeader != "" {
		relevant = append(relevant, currentFileHeader)
		relevant = append(relevant, currentFileErrors...)
	}

	return strings.Join(relevant, "\n")
}

// DiscoverPackages executes the multi-source package discovery workflow.
func (o *Orchestrator) DiscoverPackages(ctx context.Context, query string, limit int) (string, error) {
	searcher := pkgs.NewSearcher()
	report, err := searcher.Discover(ctx, o.workspaceDir, query, limit)
	if err != nil {
		return "", fmt.Errorf("package discovery failed: %w", err)
	}

	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return report.Summary, nil
	}
	return string(raw), nil
}

// InspectPackage downloads and analyzes an external Go module's exported AST.
func (o *Orchestrator) InspectPackage(ctx context.Context, modulePath, query string, topK int) (string, error) {
	embedClient := embeddings.NewClient("", "embeddings")
	inspector := embeddings.NewPackageInspector(embedClient)
	report, err := inspector.InspectAndExtract(ctx, modulePath, query, topK)
	if err != nil {
		return "", fmt.Errorf("package inspection failed: %w", err)
	}

	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return report.UsageStub, nil
	}
	return string(raw), nil
}

// SearchRelativeCode searches the workspace AST for relative symbols and domain proximity.
func (o *Orchestrator) SearchRelativeCode(ctx context.Context, query, targetType string, limit int) (string, error) {
	embedClient := embeddings.NewClient("", "embeddings")
	searcher := embeddings.NewWorkspaceRelativeSearcher(o.workspaceDir, embedClient)
	result, err := searcher.SearchRelative(ctx, query, targetType, limit)
	if err != nil {
		return "", fmt.Errorf("relative code search failed: %w", err)
	}

	raw, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return result.Summary, nil
	}
	return string(raw), nil
}

// compactStepFailureOutput keeps failure diagnostics within maxChars without hiding
// actual test failures, panics, timeouts, or data races behind verbose setup/migration logs.
func compactStepFailureOutput(stepName, raw string, maxChars int) string {
	if len(raw) <= maxChars || maxChars <= 0 {
		return raw
	}
	if !strings.Contains(strings.ToLower(stepName), "test") {
		return raw[:maxChars] + "\n... [truncated for compact context]"
	}

	lines := strings.Split(raw, "\n")
	keep := make([]bool, len(lines))
	matched := false
	for i, line := range lines {
		l := strings.TrimSpace(line)
		isFailHeader := strings.HasPrefix(l, "--- FAIL:")
		isHighSignal := isFailHeader ||
			strings.HasPrefix(l, "FAIL\t") ||
			strings.HasPrefix(l, "FAIL ") ||
			l == "FAIL" ||
			strings.Contains(l, "WARNING: DATA RACE") ||
			strings.Contains(l, "panic:") ||
			strings.Contains(l, "fatal error:") ||
			strings.Contains(l, "SIGQUIT:") ||
			strings.Contains(l, "test timed out") ||
			strings.Contains(l, "idle timeout:") ||
			(strings.HasPrefix(l, "goroutine ") && (strings.Contains(l, "semacquire") ||
				strings.Contains(l, "Mutex") ||
				strings.Contains(l, "chan ") ||
				strings.Contains(l, "select") ||
				strings.Contains(l, "deadlock")))

		if isFailHeader {
			matched = true
			keep[i] = true
			// In `go test -v`, assertion details can appear either immediately before or immediately after `--- FAIL:`.
			for j := i - 1; j >= 0 && j >= i-12; j-- {
				prev := strings.TrimSpace(lines[j])
				if strings.HasPrefix(prev, "--- PASS:") || strings.HasPrefix(prev, "--- FAIL:") {
					break
				}
				keep[j] = true
				if strings.HasPrefix(prev, "=== RUN") {
					break
				}
			}
			for j := i + 1; j < len(lines) && j <= i+8; j++ {
				next := strings.TrimSpace(lines[j])
				if strings.HasPrefix(next, "=== RUN") || strings.HasPrefix(next, "--- PASS:") || strings.HasPrefix(next, "--- FAIL:") {
					break
				}
				keep[j] = true
			}
		} else if isHighSignal {
			matched = true
			for j := i - 1; j <= i+8; j++ {
				if j >= 0 && j < len(lines) {
					keep[j] = true
				}
			}
		}
	}

	if matched {
		var out []string
		for i, line := range lines {
			if keep[i] {
				out = append(out, line)
			}
		}
		filtered := strings.Join(out, "\n")
		if len(filtered) <= maxChars {
			return "... [setup/passing logs omitted for compact context]\n" + filtered
		}
		return "... [earlier failure lines truncated for compact context]\n" + filtered[len(filtered)-maxChars:]
	}

	// Fallback: keep the tail (where Go prints test errors, timeouts, and FAIL summaries).
	return "... [earlier output truncated for compact context]\n" + raw[len(raw)-maxChars:]
}

// runCmdWithIdleTimeout runs a command while streaming combined output and resetting an
// inactivity watchdog on every chunk received. If the command stops producing output for
// idleTimeout, it sends SIGQUIT (to trigger Go goroutine stack dumps) and then SIGKILL.
func runCmdWithIdleTimeout(ctx context.Context, dir string, idleTimeout time.Duration, bin string, args ...string) ([]byte, bool, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, false, err
	}

	var (
		mu  sync.Mutex
		buf bytes.Buffer
	)
	activityCh := make(chan struct{}, 1)
	readDone := make(chan struct{})

	go func() {
		defer close(readDone)
		tmp := make([]byte, 4096)
		for {
			n, err := pr.Read(tmp)
			if n > 0 {
				mu.Lock()
				buf.Write(tmp[:n])
				mu.Unlock()
				select {
				case activityCh <- struct{}{}:
				default:
				}
			}
			if err != nil {
				return
			}
		}
	}()

	waitDone := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		<-readDone
		_ = pr.Close()
		waitDone <- err
	}()

	timer := time.NewTimer(idleTimeout)
	defer timer.Stop()

	for {
		select {
		case err := <-waitDone:
			mu.Lock()
			out := append([]byte(nil), buf.Bytes()...)
			mu.Unlock()
			return out, false, err
		case <-activityCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idleTimeout)
		case <-timer.C:
			pgid := cmd.Process.Pid
			_ = syscall.Kill(-pgid, syscall.SIGQUIT)
			select {
			case <-waitDone:
			case <-time.After(1500 * time.Millisecond):
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
				<-waitDone
			}
			mu.Lock()
			out := append([]byte(nil), buf.Bytes()...)
			mu.Unlock()
			return out, true, fmt.Errorf("idle timeout: test produced no output for %s (possible deadlock)", idleTimeout)
		}
	}
}

// loadClefIgnorePrefixes reads optional `.clef/ignore` path prefixes (plus default `sandboxes`).
func loadClefIgnorePrefixes(dir string) []string {
	prefixes := []string{"sandboxes"}
	b, err := os.ReadFile(filepath.Join(dir, ".clef", "ignore"))
	if err != nil {
		return prefixes
	}
	for _, line := range strings.Split(string(b), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		p = strings.Trim(filepath.ToSlash(p), "/")
		if p != "" {
			prefixes = append(prefixes, p)
		}
	}
	return prefixes
}

// listWorkspacePackages lists Go packages under dir matching pkgPattern, excluding `.clef/ignore`
// prefixes (including `sandboxes/` by default). When onlyWithTests is true, only packages with
// at least one *_test.go file are returned.
func listWorkspacePackages(ctx context.Context, dir, pkgPattern string, onlyWithTests bool) []string {
	if strings.TrimSpace(pkgPattern) == "" {
		pkgPattern = "./..."
	}
	tmpl := "{{.ImportPath}}\t{{.Dir}}"
	if onlyWithTests {
		tmpl = "{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}\t{{.Dir}}{{end}}"
	}
	cmd := exec.CommandContext(ctx, "go", "list", "-f", tmpl, pkgPattern)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if onlyWithTests {
			return []string{"."}
		}
		return []string{pkgPattern}
	}
	absRoot, _ := filepath.Abs(dir)
	ignores := loadClefIgnorePrefixes(dir)
	var pkgs []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		imp := strings.TrimSpace(parts[0])
		if imp == "" {
			continue
		}
		if len(parts) == 2 && absRoot != "" {
			if rel, rerr := filepath.Rel(absRoot, strings.TrimSpace(parts[1])); rerr == nil {
				relSlash := filepath.ToSlash(rel)
				ignored := false
				for _, ig := range ignores {
					if relSlash == ig || strings.HasPrefix(relSlash, ig+"/") {
						ignored = true
						break
					}
				}
				if ignored {
					continue
				}
			}
		}
		pkgs = append(pkgs, imp)
	}
	return pkgs
}

// listTestPackages returns all non-ignored Go packages matching pkgPattern (default "./...")
// that contain at least one test file.
func listTestPackages(ctx context.Context, dir, pkgPattern string) []string {
	return listWorkspacePackages(ctx, dir, pkgPattern, true)
}

// focusDiagnosticsChunk caps large multi-error diagnostic outputs to maxErrors lines so
// smaller local SLMs (7B-9B) can resolve large refactors cleanly in small surgical batches.
func focusDiagnosticsChunk(diag string, maxErrors int) (string, string) {
	if maxErrors <= 0 {
		return diag, ""
	}
	lines := strings.Split(strings.TrimSpace(diag), "\n")
	var headerLines, errLines []string
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "[Error]") || strings.Contains(trimmed, ".go:") {
			errLines = append(errLines, l)
		} else {
			headerLines = append(headerLines, l)
		}
	}
	if len(errLines) <= maxErrors+1 {
		return diag, ""
	}
	var sb strings.Builder
	for _, h := range headerLines {
		sb.WriteString(h)
		sb.WriteString("\n")
	}
	for _, e := range errLines[:maxErrors] {
		sb.WriteString(e)
		sb.WriteString("\n")
	}
	note := fmt.Sprintf("\n(Focused on first %d of %d errors — fix ONLY these %d errors cleanly with surgical SEARCH/REPLACE blocks; remaining errors will be repaired in the next round.)", maxErrors, len(errLines), maxErrors)
	return strings.TrimSpace(sb.String()), note
}

// ruleguardEnv returns os.Environ() augmented with a cached GOPATH shim pointing to
// github.com/quasilyte/go-ruleguard/dsl from GOMODCACHE so `.clef/*.go` rules work
// without requiring target repositories to add go-ruleguard/dsl to their go.mod.
func ruleguardEnv() []string {
	env := os.Environ()
	modCacheOut, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return env
	}
	modCache := strings.TrimSpace(string(modCacheOut))
	if modCache == "" {
		return env
	}
	matches, err := filepath.Glob(filepath.Join(modCache, "github.com", "quasilyte", "go-ruleguard", "dsl@*"))
	if err != nil || len(matches) == 0 {
		return env
	}
	dslSrc := matches[len(matches)-1]
	cacheBase, err := os.UserCacheDir()
	if err != nil || cacheBase == "" {
		cacheBase = os.TempDir()
	}
	shimGopath := filepath.Join(cacheBase, "gojig", "ruleguard-gopath")
	dslParent := filepath.Join(shimGopath, "src", "github.com", "quasilyte", "go-ruleguard")
	dslLink := filepath.Join(dslParent, "dsl")
	if err := os.MkdirAll(dslParent, 0o755); err != nil {
		return env
	}
	if target, lerr := os.Readlink(dslLink); lerr != nil || target != dslSrc {
		_ = os.Remove(dslLink)
		if serr := os.Symlink(dslSrc, dslLink); serr != nil {
			return env
		}
	}
	// Compile dsl.a once into the shim GOPATH so go/importer.Default() can typecheck .clef/*.go rules
	// without requiring target repositories to add go-ruleguard/dsl to their go.mod.
	dslArchiveMatches, _ := filepath.Glob(filepath.Join(shimGopath, "pkg", "*", "github.com", "quasilyte", "go-ruleguard", "dsl.a"))
	if len(dslArchiveMatches) == 0 {
		installCmd := exec.Command("go", "install", "github.com/quasilyte/go-ruleguard/dsl")
		installCmd.Env = append(os.Environ(), "GO111MODULE=off", "GOPATH="+shimGopath)
		_ = installCmd.Run()
	}

	existingGopath := os.Getenv("GOPATH")
	if existingGopath == "" {
		if out, gerr := exec.Command("go", "env", "GOPATH").Output(); gerr == nil {
			existingGopath = strings.TrimSpace(string(out))
		}
	}
	newGopath := shimGopath
	if existingGopath != "" {
		newGopath = shimGopath + string(os.PathListSeparator) + existingGopath
	}
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "GOPATH=") {
			out = append(out, "GOPATH="+newGopath)
			replaced = true
		} else {
			out = append(out, kv)
		}
	}
	if !replaced {
		out = append(out, "GOPATH="+newGopath)
	}
	return out
}



