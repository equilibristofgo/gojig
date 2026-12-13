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
)

// AntoraRenderOptions controls where and how Antora AsciiDoc files are written so gojig
// can add a technical module (e.g. -doc-module=tech) without overwriting an existing docs/ tree.
type AntoraRenderOptions struct {
	OutDir     string // default: "docs"
	ModuleName string // default: "ROOT"
}

// RenderAntoraDocs generates/updates a complete Antora component tree under <workspace>/docs/ (module ROOT).
func RenderAntoraDocs(workspaceDir string) ([]string, error) {
	return RenderAntoraDocsWithOptions(workspaceDir, AntoraRenderOptions{})
}

// RenderAntoraDocsWithOptions renders Antora pages, partials, glossary, rules, and evidence into
// <workspace>/<OutDir>/modules/<ModuleName>/. If <OutDir>/antora.yml already exists, it is preserved
// and the module's nav.adoc entry is appended only if missing.
func RenderAntoraDocsWithOptions(workspaceDir string, opts AntoraRenderOptions) ([]string, error) {
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return nil, err
	}

	outDir := strings.TrimSpace(opts.OutDir)
	if outDir == "" {
		outDir = "docs"
	}
	moduleName := strings.TrimSpace(opts.ModuleName)
	if moduleName == "" {
		moduleName = "ROOT"
	}

	slices, err := ScanWorkspaceDocSlices(absRoot)
	if err != nil {
		return nil, err
	}
	state, err := LoadDocState(absRoot)
	if err != nil {
		return nil, err
	}

	componentName := sanitizeAntoraName(filepath.Base(absRoot))
	title := filepath.Base(absRoot)
	gitSrc := resolveGitSourceContext(absRoot)

	docsDir := filepath.Join(absRoot, outDir)
	modRel := filepath.Join(outDir, "modules", moduleName)
	pagesDir := filepath.Join(absRoot, modRel, "pages")
	partialsDir := filepath.Join(absRoot, modRel, "partials")
	for _, d := range []string{pagesDir, partialsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}

	var written []string
	writeRel := func(relPath, content string) error {
		full := filepath.Join(absRoot, relPath)
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
		written = append(written, filepath.ToSlash(relPath))
		return nil
	}

	// 1. <outDir>/antora.yml — non-destructive if an existing antora.yml is already present!
	antoraRel := filepath.Join(outDir, "antora.yml")
	antoraAbs := filepath.Join(docsDir, "antora.yml")
	navRef := fmt.Sprintf("modules/%s/nav.adoc", moduleName)
	if existingRaw, err := os.ReadFile(antoraAbs); err == nil {
		existing := string(existingRaw)
		if !strings.Contains(existing, navRef) {
			updated := strings.TrimRight(existing, "\n") + "\n"
			if strings.Contains(existing, "\nnav:") || strings.HasPrefix(existing, "nav:") {
				updated += fmt.Sprintf("  - %s\n", navRef)
			} else {
				updated += fmt.Sprintf("nav:\n  - %s\n", navRef)
			}
			if err := writeRel(antoraRel, updated); err != nil {
				return nil, err
			}
		}
	} else {
		antoraYML := fmt.Sprintf("name: %s\ntitle: %s\nversion: 'dev'\nstart_page: %s:index.adoc\nnav:\n  - %s\n", componentName, title, moduleName, navRef)
		if err := writeRel(antoraRel, antoraYML); err != nil {
			return nil, err
		}
	}

	// 2. Per-package partials (100% deterministic AST) & pages (narrative + include::partial$)
	var navEntries []string
	var indexRows []string
	freshCount := 0
	staleCount := 0
	missingCount := 0

	for _, slice := range slices {
		slug := sliceSlug(slice)
		rec, hasRec := state.Slices[slice.SliceID]
		switch slice.Status {
		case "fresh":
			freshCount++
		case "stale":
			staleCount++
		default:
			missingCount++
		}

		factsContent := renderAntoraFactsPartial(slice, gitSrc)
		factsRel := filepath.Join(modRel, "partials", slug+"-facts.adoc")
		if err := writeRel(factsRel, factsContent); err != nil {
			return nil, err
		}

		pageContent := renderAntoraPackagePage(slice, slug, rec, hasRec)
		pageRel := filepath.Join(modRel, "pages", slug+".adoc")
		if err := writeRel(pageRel, pageContent); err != nil {
			return nil, err
		}

		navEntries = append(navEntries, fmt.Sprintf("* xref:%s.adoc[Package `%s` (%s)]", slug, slice.PackageName, slice.RelDir))

		summary := "_Pending interview (`go_doc_next_slice`)_"
		if hasRec && strings.TrimSpace(rec.Answer.Summary) != "" {
			summary = sanitizeAdocTableCell(rec.Answer.Summary)
		}
		indexRows = append(indexRows, fmt.Sprintf("| xref:%s.adoc[`%s`] | `%s` | %s | `%s` | %s",
			slug, slice.PackageName, slice.RelDir, slice.Status, slice.ASTHash, summary))
	}

	// 3. <modRel>/pages/evidence.adoc
	evidenceContent := renderAntoraEvidencePage(absRoot, title, slices, state, gitSrc)
	if err := writeRel(filepath.Join(modRel, "pages", "evidence.adoc"), evidenceContent); err != nil {
		return nil, err
	}

	// 3b. <modRel>/pages/rules.adoc (Executable ADRs from .clef/*.go, 0 tokens)
	clefRules := ParseClefRuleADRs(absRoot)
	if len(clefRules) > 0 {
		rulesContent := renderAntoraRulesPage(title, clefRules, gitSrc)
		if err := writeRel(filepath.Join(modRel, "pages", "rules.adoc"), rulesContent); err != nil {
			return nil, err
		}
	}

	// 3c. <modRel>/pages/glossary.adoc (Antora [glossary] Ubiquitous Domain Dictionary, 0 tokens + LLM terms)
	glossaryContent := renderAntoraGlossaryPage(title, slices, state, gitSrc)
	if err := writeRel(filepath.Join(modRel, "pages", "glossary.adoc"), glossaryContent); err != nil {
		return nil, err
	}

	// 3d. .clef/repo-map.md (Dual-audience LLM-ready compact index, 0 tokens)
	repoMapContent := renderLLMRepoMap(title, slices, state, clefRules)
	if err := os.MkdirAll(filepath.Join(absRoot, ".clef"), 0o755); err == nil {
		_ = writeRel(filepath.Join(".clef", "repo-map.md"), repoMapContent)
	}

	// 4. <modRel>/nav.adoc
	var nav strings.Builder
	nav.WriteString("* xref:index.adoc[Overview]\n")
	for _, entry := range navEntries {
		nav.WriteString(entry + "\n")
	}
	nav.WriteString("* xref:glossary.adoc[Domain Glossary]\n")
	if len(clefRules) > 0 {
		nav.WriteString("* xref:rules.adoc[Architecture Rules (ADRs)]\n")
	}
	nav.WriteString("* xref:evidence.adoc[Verification & Evidence]\n")
	if err := writeRel(filepath.Join(modRel, "nav.adoc"), nav.String()); err != nil {
		return nil, err
	}

	// 5. <modRel>/pages/index.adoc
	var idx strings.Builder
	idx.WriteString(fmt.Sprintf("= %s — Living Documentation\n", title))
	idx.WriteString(":gojig-generated: true\n")
	idx.WriteString(":toc:\n\n")

	idx.WriteString("== About This Documentation\n\n")
	idx.WriteString(fmt.Sprintf("This Antora component documents the `%s` Go workspace using **`gojig`'s reverse MCP interview workflow**:\n\n", title))
	idx.WriteString(". *Deterministic AST Inspection (0 LLM tokens)*: `gojig` parses every Go package, extracts exported signatures and structural traits, and computes an `:gojig-ast-hash:` fingerprint.\n")
	idx.WriteString(". *Targeted MCP Interview (`go_doc_next_slice`)*: Instead of asking an LLM to read the whole repository blindly, `gojig` sends one bounded package slice at a time with questions derived directly from AST traits.\n")
	idx.WriteString(". *Dead-Symbol Verification (`go_doc_commit_slice`)*: Every backticked Go symbol in the narrative is verified against the live AST before saving `.clef/doc_state.json` and rendering AsciiDoc.\n")
	idx.WriteString(". *Zero-Drift Separation*: Deterministic API tables and traits live in `partials/*-facts.adoc` and regenerate at 0 tokens, while verified narrative lives in `pages/*.adoc`.\n\n")

	idx.WriteString("== Documentation Health\n\n")
	idx.WriteString("[cols=\"1,1,1,1\", options=\"header\"]\n")
	idx.WriteString("|===\n")
	idx.WriteString("| Total Packages | Fresh | Stale | Pending\n\n")
	idx.WriteString(fmt.Sprintf("| %d | %d | %d | %d\n", len(slices), freshCount, staleCount, missingCount))
	idx.WriteString("|===\n\n")
	idx.WriteString("See xref:evidence.adoc[Verification & Evidence] for AST hash checks, dead-symbol validation status, workspace guardrails, and recorded execution evidence.\n\n")

	idx.WriteString("== Package Inventory\n\n")
	idx.WriteString("[cols=\"2,2,1,1,5\", options=\"header\"]\n")
	idx.WriteString("|===\n")
	idx.WriteString("| Package | Directory | Status | AST Hash | Summary\n\n")
	for _, row := range indexRows {
		idx.WriteString(row + "\n")
	}
	idx.WriteString("|===\n")

	if len(slices) > 1 {
		idx.WriteString("\n== Package Dependency DAG (Leaf → Root)\n\n")
		idx.WriteString("Packages are interviewed and documented in topological order so lower layers establish contracts first:\n\n")
		for i, s := range slices {
			slug := sliceSlug(s)
			if len(s.InternalDeps) == 0 {
				idx.WriteString(fmt.Sprintf(". xref:%s.adoc[`%s`] (`%s`) — _leaf package (0 internal deps)_\n", slug, s.PackageName, s.RelDir))
			} else {
				var depLinks []string
				for _, d := range s.InternalDeps {
					depLinks = append(depLinks, fmt.Sprintf("xref:%s.adoc[`%s`]", sanitizeAntoraName(d), d))
				}
				idx.WriteString(fmt.Sprintf(". xref:%s.adoc[`%s`] (`%s`) → depends on %s\n", slug, s.PackageName, s.RelDir, strings.Join(depLinks, ", ")))
			}
			_ = i
		}
	}
	if err := writeRel(filepath.Join(modRel, "pages", "index.adoc"), idx.String()); err != nil {
		return nil, err
	}

	return written, nil
}

func renderAntoraEvidencePage(absRoot, title string, slices []DocSlice, state *DocState, gitSrc gitSourceContext) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("= %s — Verification & Evidence\n", title))
	sb.WriteString(":gojig-generated: true\n")
	sb.WriteString(":toc:\n\n")

	sb.WriteString("This page aggregates deterministic verification evidence for both the Go codebase and its living documentation.\n\n")

	// 1. Living Doc Integrity Table
	sb.WriteString("== Living Documentation Integrity (0 LLM Tokens)\n\n")
	sb.WriteString("[cols=\"2,1,1,2,2\", options=\"header\"]\n")
	sb.WriteString("|===\n")
	sb.WriteString("| Slice | Status | Live AST Hash | Dead-Symbol Check | Last Verified (UTC)\n\n")
	for _, slice := range slices {
		slug := sliceSlug(slice)
		rec, hasRec := state.Slices[slice.SliceID]
		deadCheck := "Pending interview"
		updated := "—"
		if hasRec {
			unknown := ValidateDocAnswer(slice, rec.Answer)
			if len(unknown) == 0 {
				deadCheck = "PASS (0 unknown symbols)"
			} else {
				deadCheck = fmt.Sprintf("FAIL (%s)", sanitizeAdocTableCell(strings.Join(unknown, ", ")))
			}
			if !rec.Answer.UpdatedAt.IsZero() {
				updated = rec.Answer.UpdatedAt.UTC().Format("2006-01-02 15:04:05")
			}
		}
		sb.WriteString(fmt.Sprintf("| xref:%s.adoc[`%s`] | %s | `%s` | %s | `%s`\n",
			slug, slice.SliceID, slice.Status, slice.ASTHash, deadCheck, updated))
	}
	sb.WriteString("|===\n\n")

	// 2. Documentation Telemetry (Tokens & Time)
	sb.WriteString("== Documentation Telemetry (Tokens & Time)\n\n")
	sb.WriteString("[cols=\"2,2,2,1,1,1\", options=\"header\"]\n")
	sb.WriteString("|===\n")
	sb.WriteString("| Phase / Slice | Mode | Model | Prompt Tok | Output Tok | Time\n\n")
	sb.WriteString("| AST Inspection + Antora Render | `deterministic` | `go/parser (local)` | 0 | 0 | `<50ms`\n")
	totalPrompt := 0
	totalOutput := 0
	var totalMS int64
	for _, slice := range slices {
		rec, hasRec := state.Slices[slice.SliceID]
		if !hasRec {
			continue
		}
		mode := "mcp-interview"
		model := "host-llm"
		pTok, oTok := 0, 0
		var dur int64
		if rec.Answer.Telemetry != nil {
			if rec.Answer.Telemetry.Mode != "" {
				mode = rec.Answer.Telemetry.Mode
			}
			if rec.Answer.Telemetry.Model != "" {
				model = rec.Answer.Telemetry.Model
			}
			pTok = rec.Answer.Telemetry.PromptTokens
			oTok = rec.Answer.Telemetry.OutputTokens
			dur = rec.Answer.Telemetry.DurationMS
		}
		totalPrompt += pTok
		totalOutput += oTok
		totalMS += dur
		durStr := "—"
		if dur > 0 {
			durStr = fmt.Sprintf("%.2fs", float64(dur)/1000.0)
		}
		sb.WriteString(fmt.Sprintf("| `%s` | `%s` | `%s` | %d | %d | %s\n",
			slice.SliceID, mode, sanitizeAdocTableCell(model), pTok, oTok, durStr))
	}
	totalDurStr := "—"
	if totalMS > 0 {
		totalDurStr = fmt.Sprintf("%.2fs", float64(totalMS)/1000.0)
	}
	sb.WriteString(fmt.Sprintf("| *Total* | — | — | *%d* | *%d* | *%s*\n", totalPrompt, totalOutput, totalDurStr))
	sb.WriteString("|===\n\n")

	// 3. Test Coverage Evidence (0 LLM Tokens)
	sb.WriteString("== Test Coverage Evidence (0 LLM Tokens)\n\n")
	cov := probeWorkspaceTestCoverage(absRoot)
	if cov.Available {
		sb.WriteString(fmt.Sprintf("* *Command*: `%s`\n", cov.Command))
		sb.WriteString(fmt.Sprintf("* *Total statement coverage*: *%s*\n\n", cov.TotalPercent))
		if len(cov.Functions) > 0 {
			sb.WriteString("[cols=\"3,3,1\", options=\"header\"]\n")
			sb.WriteString("|===\n")
			sb.WriteString("| Location | Function | Coverage\n\n")
			for _, fn := range cov.Functions {
				sb.WriteString(fmt.Sprintf("| %s | `%s` | `%s`\n", formatCoverageLocationLink(absRoot, fn.Location, gitSrc), fn.Name, fn.Percent))
			}
			sb.WriteString("|===\n\n")
		}
	} else {
		sb.WriteString("[NOTE]\n====\n")
		sb.WriteString(fmt.Sprintf("Live `go test -cover` unavailable in this workspace (%s). Falling back to static AST test-gap signals listed in each package's `partials/*-facts.adoc`.\n", escapeAdocAttrRefs(cov.Reason)))
		sb.WriteString("====\n\n")
	}

	// 4. Workspace Guardrails & Signals
	sb.WriteString("== Workspace Harness Signals\n\n")
	lintCfg := "none (embedded `gojig` preset applies)"
	if _, err := os.Stat(filepath.Join(absRoot, ".golangci.yml")); err == nil {
		lintCfg = "`.golangci.yml` present"
	}
	sb.WriteString(fmt.Sprintf("* *Linter config*: %s\n", lintCfg))

	var ruleFiles []string
	if entries, err := os.ReadDir(filepath.Join(absRoot, ".clef")); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
				ruleFiles = append(ruleFiles, ".clef/"+e.Name())
			}
		}
	}
	sort.Strings(ruleFiles)
	if len(ruleFiles) > 0 {
		sb.WriteString(fmt.Sprintf("* *Active `.clef/*.go` ruleguard files*: %s\n", formatCodeList(ruleFiles)))
	} else {
		sb.WriteString("* *Active `.clef/*.go` ruleguard files*: none\n")
	}

	if _, err := os.Stat(filepath.Join(absRoot, ".clef", "baseline.json")); err == nil {
		sb.WriteString("* *Shrinking baseline*: `.clef/baseline.json` present\n")
	} else {
		sb.WriteString("* *Shrinking baseline*: none\n")
	}

	totalSymbols := 0
	totalTraits := 0
	for _, s := range slices {
		totalSymbols += len(s.ExportedSymbols)
		totalTraits += len(s.Traits)
	}
	sb.WriteString(fmt.Sprintf("* *Exported symbols indexed*: %d across %d package(s)\n", totalSymbols, len(slices)))
	sb.WriteString(fmt.Sprintf("* *AST traits detected*: %d\n\n", totalTraits))

	// 3. Recorded EVIDENCE.md (if present in the workspace/sandbox)
	evidencePath := filepath.Join(absRoot, "EVIDENCE.md")
	if raw, err := os.ReadFile(evidencePath); err == nil && strings.TrimSpace(string(raw)) != "" {
		sb.WriteString("== Recorded Execution Evidence (`EVIDENCE.md`)\n\n")
		sb.WriteString("Imported automatically from `EVIDENCE.md` in this workspace:\n\n")
		sb.WriteString("[source,markdown]\n----\n")
		sb.WriteString(strings.TrimSpace(string(raw)) + "\n")
		sb.WriteString("----\n\n")
	} else {
		sb.WriteString("== Recorded Execution Evidence\n\n")
		sb.WriteString("[NOTE]\n====\n")
		sb.WriteString("No `EVIDENCE.md` file was found in this workspace yet. When an `EVIDENCE.md` report (tests, `-race`, `gremlins`, token telemetry) is added to the repository root, `gojig -doc-render` imports it here automatically.\n")
		sb.WriteString("====\n")
	}

	return sb.String()
}

type funcCoverageRow struct {
	Location string
	Name     string
	Percent  string
}

type workspaceCoverageReport struct {
	Available    bool
	Command      string
	TotalPercent string
	Functions    []funcCoverageRow
	Reason       string
}

func probeWorkspaceTestCoverage(absRoot string) workspaceCoverageReport {
	if !hasGoModInAncestors(absRoot) {
		return workspaceCoverageReport{
			Available: false,
			Reason:    "no go.mod in workspace or parent directories",
		}
	}
	if _, err := exec.LookPath("go"); err != nil {
		return workspaceCoverageReport{
			Available: false,
			Reason:    "go binary not found in PATH",
		}
	}

	tmpFile, err := os.CreateTemp("", "gojig-cover-*.out")
	if err != nil {
		return workspaceCoverageReport{Available: false, Reason: err.Error()}
	}
	covPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(covPath)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "test", "-coverpkg=./...", "-coverprofile="+covPath, "./...")
	cmd.Dir = absRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		firstLine := strings.TrimSpace(strings.Split(string(out), "\n")[0])
		if firstLine == "" {
			firstLine = err.Error()
		}
		return workspaceCoverageReport{
			Available: false,
			Reason:    fmt.Sprintf("go test -cover failed: %s", firstLine),
		}
	}

	funcCmd := exec.CommandContext(ctx, "go", "tool", "cover", "-func="+covPath)
	funcCmd.Dir = absRoot
	funcOut, err := funcCmd.CombinedOutput()
	if err != nil {
		return workspaceCoverageReport{Available: false, Reason: fmt.Sprintf("go tool cover failed: %v", err)}
	}

	rep := workspaceCoverageReport{
		Available: true,
		Command:   "go test -coverpkg=./... -coverprofile=... ./... && go tool cover -func=...",
	}
	for _, line := range strings.Split(string(funcOut), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		if fields[0] == "total:" {
			rep.TotalPercent = fields[len(fields)-1]
			continue
		}
		rep.Functions = append(rep.Functions, funcCoverageRow{
			Location: fields[0],
			Name:     fields[1],
			Percent:  fields[2],
		})
	}
	if rep.TotalPercent == "" {
		rep.TotalPercent = "0.0%"
	}
	return rep
}

func renderAntoraFactsPartial(slice DocSlice, gitSrc gitSourceContext) string {
	var sb strings.Builder
	sb.WriteString("// Auto-generated by gojig (0 LLM tokens). Do not edit manually.\n")
	sb.WriteString(fmt.Sprintf("// slice_id=%s ast_hash=%s\n\n", slice.SliceID, slice.ASTHash))

	sb.WriteString("== Deterministic AST Facts\n\n")
	sb.WriteString(fmt.Sprintf("* *Package*: `%s` (`%s`)\n", slice.PackageName, slice.RelDir))
	sb.WriteString(fmt.Sprintf("* *Source files*: %s\n", formatCodeList(slice.Files)))
	if len(slice.TestFiles) > 0 {
		sb.WriteString(fmt.Sprintf("* *Test files*: %s\n", formatCodeList(slice.TestFiles)))
	}
	if len(slice.InternalDeps) > 0 {
		var depLinks []string
		for _, d := range slice.InternalDeps {
			depLinks = append(depLinks, fmt.Sprintf("xref:%s.adoc[`%s`]", sanitizeAntoraName(d), d))
		}
		sb.WriteString(fmt.Sprintf("* *Internal dependencies*: %s\n", strings.Join(depLinks, ", ")))
	}
	if len(slice.Benchmarks) > 0 {
		sb.WriteString(fmt.Sprintf("* *Benchmarks*: %s\n", formatCodeList(slice.Benchmarks)))
	}
	if len(slice.FuzzTargets) > 0 {
		sb.WriteString(fmt.Sprintf("* *Fuzz targets*: %s\n", formatCodeList(slice.FuzzTargets)))
	}
	sb.WriteString(fmt.Sprintf("* *AST fingerprint*: `%s`\n\n", slice.ASTHash))

	if len(slice.ExportedSymbols) > 0 {
		sb.WriteString("=== Exported API\n\n")
		sb.WriteString("[cols=\"2,1,5,2\", options=\"header\"]\n")
		sb.WriteString("|===\n")
		sb.WriteString("| Symbol | Kind | Signature | Location\n\n")
		for _, sym := range slice.ExportedSymbols {
			displayName := sym.Name
			if sym.Receiver != "" {
				displayName = sym.Receiver + "." + sym.Name
			}
			locLink := formatSourceLocationLink(slice.RelDir, sym.File, sym.Line, gitSrc)
			sb.WriteString(fmt.Sprintf("| `%s` | `%s` | `%s` | %s\n",
				sanitizeAdocTableCell(displayName),
				sym.Kind,
				sanitizeAdocTableCell(sym.Signature),
				locLink,
			))
		}
		sb.WriteString("|===\n\n")
	}

	if len(slice.Traits) > 0 {
		sb.WriteString("=== Detected AST Traits\n\n")
		for _, t := range slice.Traits {
			sb.WriteString(fmt.Sprintf("* *[%s]* %s\n", t.Category, t.Summary))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

func renderAntoraPackagePage(slice DocSlice, slug string, rec DocSliceRecord, hasRec bool) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("= Package `%s`\n", slice.PackageName))
	sb.WriteString(fmt.Sprintf(":gojig-slice: %s\n", slice.SliceID))
	sb.WriteString(fmt.Sprintf(":gojig-ast-hash: %s\n", slice.ASTHash))
	sb.WriteString(fmt.Sprintf(":gojig-status: %s\n", slice.Status))
	sb.WriteString(":toc:\n\n")

	if !hasRec {
		sb.WriteString("[NOTE]\n====\n")
		sb.WriteString("This package has not been interviewed yet. Run `go_doc_next_slice` (MCP) or `gojig -doc-next` (CLI) to generate verified narrative documentation.\n")
		sb.WriteString("====\n\n")
	} else {
		if slice.Status == "stale" {
			sb.WriteString("[WARNING]\n====\n")
			sb.WriteString(fmt.Sprintf("AST changed since last interview (recorded `%s`, live `%s`). Re-run `go_doc_next_slice` to refresh this page.\n", rec.ASTHash, slice.ASTHash))
			sb.WriteString("====\n\n")
		}

		sb.WriteString("== Overview\n\n")
		sb.WriteString(escapeAdocAttrRefs(strings.TrimSpace(rec.Answer.Summary)) + "\n\n")

		// Render answers in question order first, then any extra keys deterministically.
		renderedKeys := make(map[string]bool)
		for _, q := range slice.Questions {
			if q.ID == "purpose" {
				renderedKeys[q.ID] = true
				continue
			}
			if ans, ok := rec.Answer.Answers[q.ID]; ok && strings.TrimSpace(ans) != "" {
				renderedKeys[q.ID] = true
				sb.WriteString(fmt.Sprintf("== %s\n\n", q.Topic))
				sb.WriteString(escapeAdocAttrRefs(strings.TrimSpace(ans)) + "\n\n")
			}
		}
		var extraKeys []string
		for k := range rec.Answer.Answers {
			if !renderedKeys[k] && strings.TrimSpace(rec.Answer.Answers[k]) != "" {
				extraKeys = append(extraKeys, k)
			}
		}
		sort.Strings(extraKeys)
		for _, k := range extraKeys {
			sb.WriteString(fmt.Sprintf("== %s\n\n", k))
			sb.WriteString(escapeAdocAttrRefs(strings.TrimSpace(rec.Answer.Answers[k])) + "\n\n")
		}

		if strings.TrimSpace(rec.Answer.UsageExample) != "" {
			sb.WriteString("== Usage Example\n\n")
			sb.WriteString("[source,go]\n----\n")
			sb.WriteString(strings.TrimSpace(rec.Answer.UsageExample) + "\n")
			sb.WriteString("----\n\n")
		}
	}

	sb.WriteString(fmt.Sprintf("include::partial$%s-facts.adoc[]\n", slug))
	return sb.String()
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func sanitizeAntoraName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "gojig-docs"
	}
	return s
}

func sliceSlug(slice DocSlice) string {
	raw := slice.RelDir
	if raw == "" || raw == "." {
		raw = slice.PackageName
	}
	return sanitizeAntoraName(raw)
}

func formatCodeList(items []string) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, "`"+it+"`")
	}
	return strings.Join(parts, ", ")
}

type gitSourceContext struct {
	BlobBaseURL string // e.g. https://github.com/equilibristofgo/gojig/blob/main
	RepoRoot    string
	WorkspaceRel string // workspace path relative to RepoRoot (slash-separated)
}

func resolveGitSourceContext(absWorkspace string) gitSourceContext {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	topCmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	topCmd.Dir = absWorkspace
	topOut, err := topCmd.Output()
	if err != nil {
		return gitSourceContext{}
	}
	repoRoot := strings.TrimSpace(string(topOut))

	remCmd := exec.CommandContext(ctx, "git", "remote", "get-url", "origin")
	remCmd.Dir = absWorkspace
	remOut, err := remCmd.Output()
	if err != nil {
		return gitSourceContext{}
	}
	repoURL := normalizeGitRemoteWebURL(strings.TrimSpace(string(remOut)))
	if repoURL == "" {
		return gitSourceContext{}
	}

	branch := "main"
	brCmd := exec.CommandContext(ctx, "git", "rev-parse", "--abbrev-ref", "HEAD")
	brCmd.Dir = absWorkspace
	if brOut, err := brCmd.Output(); err == nil {
		b := strings.TrimSpace(string(brOut))
		if b != "" && b != "HEAD" {
			branch = b
		}
	}

	wsRel, err := filepath.Rel(repoRoot, absWorkspace)
	if err != nil {
		wsRel = "."
	}
	wsRel = filepath.ToSlash(wsRel)

	blobSegment := "/blob/"
	if strings.Contains(repoURL, "gitlab.com") {
		blobSegment = "/-/blob/"
	}
	return gitSourceContext{
		BlobBaseURL:  repoURL + blobSegment + branch,
		RepoRoot:     repoRoot,
		WorkspaceRel: wsRel,
	}
}

func normalizeGitRemoteWebURL(raw string) string {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), ".git")
	if strings.HasPrefix(raw, "git@") {
		// git@github.com:org/repo -> https://github.com/org/repo
		trimmed := strings.TrimPrefix(raw, "git@")
		if idx := strings.Index(trimmed, ":"); idx > 0 {
			return "https://" + trimmed[:idx] + "/" + trimmed[idx+1:]
		}
	}
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	return ""
}

func formatSourceLocationLink(sliceRelDir, file string, line int, gitSrc gitSourceContext) string {
	label := fmt.Sprintf("%s:%d", file, line)
	if gitSrc.BlobBaseURL == "" {
		return "`" + label + "`"
	}
	parts := []string{}
	if gitSrc.WorkspaceRel != "" && gitSrc.WorkspaceRel != "." {
		parts = append(parts, gitSrc.WorkspaceRel)
	}
	if sliceRelDir != "" && sliceRelDir != "." {
		parts = append(parts, sliceRelDir)
	}
	parts = append(parts, file)
	relPath := strings.Join(parts, "/")
	return fmt.Sprintf("%s/%s#L%d[`%s`,window=_blank]", gitSrc.BlobBaseURL, relPath, line, label)
}

func formatCoverageLocationLink(absWorkspace, loc string, gitSrc gitSourceContext) string {
	// loc looks like: github.com/.../sandboxes/04_clean_arch/service/order_service.go:22:
	trimmed := strings.TrimSuffix(strings.TrimSpace(loc), ":")
	lastColon := strings.LastIndex(trimmed, ":")
	if lastColon <= 0 {
		return "`" + loc + "`"
	}
	filePathPart := trimmed[:lastColon]
	lineStr := trimmed[lastColon+1:]
	baseLabel := filepath.Base(filePathPart) + ":" + lineStr
	if gitSrc.BlobBaseURL == "" {
		return "`" + baseLabel + "`"
	}
	// Extract repo-relative path if workspaceRel appears in the module path, else fall back to workspaceRel + basename.
	repoRel := ""
	if gitSrc.WorkspaceRel != "" && gitSrc.WorkspaceRel != "." {
		if idx := strings.Index(filePathPart, gitSrc.WorkspaceRel+"/"); idx >= 0 {
			repoRel = filePathPart[idx:]
		} else {
			repoRel = gitSrc.WorkspaceRel + "/" + filepath.Base(filePathPart)
		}
	} else {
		repoRel = filepath.Base(filePathPart)
	}
	return fmt.Sprintf("%s/%s#L%s[`%s`,window=_blank]", gitSrc.BlobBaseURL, repoRel, lineStr, baseLabel)
}

type glossaryEntry struct {
	Term       string
	Kind       string
	PackageRef string
	SourceLink string
	Definition string
}

func renderAntoraGlossaryPage(title string, slices []DocSlice, state *DocState, gitSrc gitSourceContext) string {
	var entries []glossaryEntry
	seen := make(map[string]bool)

	// 1. Custom ubiquitous-language terms contributed by LLM/human interviews
	for _, s := range slices {
		rec, ok := state.Slices[s.SliceID]
		if !ok {
			continue
		}
		slug := sliceSlug(s)
		for term, def := range rec.Answer.Glossary {
			t := strings.TrimSpace(term)
			d := strings.TrimSpace(def)
			if t == "" || d == "" {
				continue
			}
			key := strings.ToLower(t)
			seen[key] = true
			entries = append(entries, glossaryEntry{
				Term:       t,
				Kind:       "domain-term",
				PackageRef: fmt.Sprintf("xref:%s.adoc[`%s`]", slug, s.PackageName),
				Definition: escapeAdocAttrRefs(d),
			})
		}
	}

	// 2. Deterministic 0-token AST domain dictionary (structs, interfaces, sentinel errors)
	for _, s := range slices {
		slug := sliceSlug(s)
		pkgRef := fmt.Sprintf("xref:%s.adoc[`%s`]", slug, s.PackageName)
		for _, sym := range s.ExportedSymbols {
			if sym.Kind != "struct" && sym.Kind != "interface" && !(sym.Kind == "var" && strings.HasPrefix(sym.Name, "Err")) {
				continue
			}
			key := strings.ToLower(sym.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			def := strings.TrimSpace(sym.DocComment)
			if def == "" {
				def = fmt.Sprintf("`%s`", sym.Signature)
			} else {
				def = escapeAdocAttrRefs(def)
			}
			entries = append(entries, glossaryEntry{
				Term:       sym.Name,
				Kind:       sym.Kind,
				PackageRef: pkgRef,
				SourceLink: formatSourceLocationLink(s.RelDir, sym.File, sym.Line, gitSrc),
				Definition: def,
			})
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Term) < strings.ToLower(entries[j].Term)
	})

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("= %s — Domain Glossary\n", title))
	sb.WriteString(":gojig-generated: true\n")
	sb.WriteString(":toc:\n\n")
	sb.WriteString("Ubiquitous domain dictionary auto-built from Go AST types/sentinel errors (0 tokens) and verified interview terms. Indexed automatically by Antora Lunr search and `go_search_relative_code`.\n\n")
	sb.WriteString("[glossary]\n")
	sb.WriteString("== Glossary\n\n")
	if len(entries) == 0 {
		sb.WriteString("_(No exported domain types or sentinel errors found yet.)_\n")
		return sb.String()
	}
	for _, e := range entries {
		anchor := "term-" + sanitizeAntoraName(e.Term)
		sb.WriteString(fmt.Sprintf("[[%s]]\n", anchor))
		sb.WriteString(fmt.Sprintf("%s::\n", e.Term))
		meta := fmt.Sprintf("_[%s]_ in %s", e.Kind, e.PackageRef)
		if e.SourceLink != "" {
			meta += " (" + e.SourceLink + ")"
		}
		sb.WriteString(fmt.Sprintf("%s — %s\n\n", meta, e.Definition))
	}
	return sb.String()
}

func renderAntoraRulesPage(title string, rules []ClefRuleADR, gitSrc gitSourceContext) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("= %s — Architecture Rules (Executable ADRs)\n", title))
	sb.WriteString(":gojig-generated: true\n")
	sb.WriteString(":toc:\n\n")
	sb.WriteString("Every `ruleguard` rule under `.clef/*.go` is an **executable Architecture Decision Record (ADR)**: enforced at **0 LLM tokens** in Phase 3 until violated.\n\n")
	sb.WriteString("[cols=\"2,2,4,4\", options=\"header\"]\n")
	sb.WriteString("|===\n")
	sb.WriteString("| Rule | Source | Rationale (Doc Comment) | Prescriptive Diagnostic (`Report`)\n\n")
	for _, r := range rules {
		locLink := formatSourceLocationLink(".", r.File, r.Line, gitSrc)
		rationale := sanitizeAdocTableCell(r.DocComment)
		if rationale == "" {
			rationale = "_(none)_"
		}
		report := sanitizeAdocTableCell(r.ReportMessage)
		if report == "" {
			report = "_(dynamic)_"
		}
		sb.WriteString(fmt.Sprintf("| `%s` | %s | %s | %s\n", r.Name, locLink, rationale, report))
	}
	sb.WriteString("|===\n")
	return sb.String()
}

func renderLLMRepoMap(title string, slices []DocSlice, state *DocState, rules []ClefRuleADR) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s — LLM Repo Map (auto-generated by gojig, 0 tokens)\n\n", title))
	sb.WriteString("## Packages (leaf -> root)\n")
	for _, s := range slices {
		summary := ""
		if rec, ok := state.Slices[s.SliceID]; ok && strings.TrimSpace(rec.Answer.Summary) != "" {
			summary = " — " + strings.TrimSpace(rec.Answer.Summary)
		}
		deps := ""
		if len(s.InternalDeps) > 0 {
			deps = fmt.Sprintf(" [deps: %s]", strings.Join(s.InternalDeps, ", "))
		}
		sb.WriteString(fmt.Sprintf("- `%s` (`%s`, hash `%s`, %s)%s%s\n", s.PackageName, s.RelDir, s.ASTHash, s.Status, deps, summary))
		var syms []string
		for _, sym := range s.ExportedSymbols {
			if sym.Receiver != "" {
				syms = append(syms, sym.Receiver+"."+sym.Name)
			} else {
				syms = append(syms, sym.Name)
			}
		}
		if len(syms) > 0 {
			sb.WriteString("  - Exports: `" + strings.Join(syms, "`, `") + "`\n")
		}
	}
	if len(rules) > 0 {
		sb.WriteString("\n## Active Executable Rules (.clef/*.go)\n")
		for _, r := range rules {
			msg := r.ReportMessage
			if msg == "" {
				msg = r.DocComment
			}
			sb.WriteString(fmt.Sprintf("- `%s` (`%s:%d`): %s\n", r.Name, r.File, r.Line, msg))
		}
	}
	return sb.String()
}

func hasGoModInAncestors(dir string) bool {
	curr := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(curr, "go.mod")); err == nil {
			return true
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return false
		}
		curr = parent
	}
}

var adocAttrRefRe = regexp.MustCompile(`\{([a-zA-Z0-9_-]+)\}`)

func escapeAdocAttrRefs(s string) string {
	return adocAttrRefRe.ReplaceAllString(s, `\{$1}`)
}

func sanitizeAdocTableCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return escapeAdocAttrRefs(strings.TrimSpace(s))
}
