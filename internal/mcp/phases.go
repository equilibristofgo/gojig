package mcp

import (
	"fmt"
	"sort"
	"strings"
)

func inferPhaseFromIntent(intent string) string {
	low := " " + strings.ToLower(strings.TrimSpace(intent)) + " "
	switch {
	case strings.Contains(low, " pr ") ||
		strings.Contains(low, " pr,") ||
		strings.Contains(low, " pr.") ||
		strings.Contains(low, "pull request") ||
		strings.Contains(low, "antora") ||
		strings.Contains(low, "document") ||
		strings.Contains(low, "docs") ||
		strings.Contains(low, "release") ||
		strings.Contains(low, "merge"):
		return "delivery"
	case strings.Contains(low, "openapi") ||
		strings.Contains(low, "asyncapi") ||
		strings.Contains(low, "mqtt") ||
		strings.Contains(low, "sqlc") ||
		strings.Contains(low, "contrat") ||
		strings.Contains(low, "contract") ||
		strings.Contains(low, "diseñ") ||
		strings.Contains(low, "design") ||
		strings.Contains(low, "librer") ||
		strings.Contains(low, "discover") ||
		strings.Contains(low, "package"):
		return "design"
	case strings.Contains(low, "stdlib") ||
		strings.Contains(low, "learn") ||
		strings.Contains(low, "aprend") ||
		strings.Contains(low, "explor") ||
		strings.Contains(low, "goroot") ||
		strings.Contains(low, "shutdown") ||
		strings.Contains(low, "entender") ||
		strings.Contains(low, "estudi") ||
		strings.Contains(low, "core de go") ||
		strings.Contains(low, "graceful"):
		return "learning"
	case strings.Contains(low, "all") || strings.Contains(low, "todas"):
		return "all"
	default:
		return "build"
	}
}

func formatPhaseActivation(phase string) string {
	allow := phaseToolAllowlist(phase)
	if allow == nil {
		return "STATUS: PHASE_ACTIVE (all — 21 tools exposed)\n" +
			"NOTE: Use go_set_phase('design'|'build'|'delivery') to cut MCP schema tokens by ~70% on 12 GB VRAM models.\n" +
			"NEXT_STEP: Call go_guide with your goal in natural language, or invoke any tool directly."
	}
	names := make([]string, 0, len(allow))
	for n := range allow {
		names = append(names, n)
	}
	sort.Strings(names)
	nextStep := "Work on 1 Go file per turn and validate with the active phase tools."
	switch phase {
	case "learning":
		nextStep = "Call go_learn_stdlib / go_search_stdlib / go_search_repo directly as MCP tools (do NOT run gojig via bash)."
	case "design":
		nextStep = "Call go_audit_contracts or go_discover_package directly as MCP tools (do NOT run gojig via bash)."
	case "delivery":
		nextStep = "Call go_doc_auto (or go_doc_next_slice) directly as an MCP tool to update living docs, then go_prepare_pr. Do NOT run gojig via bash."
	}
	return fmt.Sprintf(
		"STATUS: PHASE_ACTIVE (%s — %d tools exposed instead of 21, ~70%% schema token savings)\n"+
			"ACTIVE_TOOLS: %s\n"+
			"NOTIFICATION: Sent notifications/tools/list_changed to IDE.\n"+
			"NEXT_STEP: %s",
		phase, len(names), strings.Join(names, ", "), nextStep,
	)
}

func formatNaturalGuide(intent, phase string) string {
	var playbook, nextStep string
	switch phase {
	case "learning":
		playbook = "1) Call go_learn_stdlib(pkg, symbol, depth) to inspect the real call hierarchy in GOROOT/src.\n" +
			"2) Review the returned Mermaid flowchart and click file:// links to read the idiomatic Go source.\n" +
			"3) Drill deeper into any interesting node before switching back to 'design' or 'build'."
		nextStep = "Call go_learn_stdlib (e.g. pkg='net/http', symbol='Server.Shutdown', depth=2) to map the Go stdlib path."
	case "design":
		playbook = "1) Read openapi.yaml / asyncapi.yaml / sql/schema.sql first.\n" +
			"2) Run go_generate_contracts(enforce_rules=true) and go_audit_contracts (0 tokens).\n" +
			"3) Implement pure domain/ types & port interfaces without net/http or database/sql."
		nextStep = "Call go_audit_contracts now, then create/update domain/ types before touching handler/ or service/."
	case "delivery":
		playbook = "1) Audit contracts with go_audit_contracts.\n" +
			"2) Refresh living docs via go_doc_next_slice -> go_doc_commit_slice.\n" +
			"3) Prepare PR draft (human sign-off required) via go_prepare_pr."
		nextStep = "Call go_doc_next_slice (or go_prepare_pr if living docs are already fresh)."
	default:
		playbook = "1) Edit 1 Go file per turn (use single_find_and_replace for existing files, create_new_file for new files).\n" +
			"2) After every edit, call go_verify_and_autofix (runs go build, go vet, ruleguard, go test -race -timeout 20s at 0 tokens).\n" +
			"3) Never silence errors with '_, _ =' or leave empty stub methods."
		nextStep = "Call go_verify_and_autofix to inspect current compiler/vet/ruleguard/race status with surgical ±5-line snippets."
	}
	return fmt.Sprintf(
		"INTENT: %s\n%s\nPLAYBOOK (%s):\n%s\nNEXT_STEP: %s",
		strings.TrimSpace(intent),
		formatPhaseActivation(phase),
		phase,
		playbook,
		nextStep,
	)
}

func buildPromptTemplate(name string) string {
	switch name {
	case "gojig_learn":
		return "Activa la fase de aprendizaje llamando a go_set_phase con phase='learning'.\n1) Para conceptos del lenguaje o cuando no sepas el paquete (channels, goroutines, graceful shutdown...), llama primero a go_search_stdlib(query='...').\n2) Para buscar DENTRO de un repo concreto de GitHub (ej. 'quii/learn-go-with-tests'), usa go_search_repo(repo='...', query='...').\n3) Si buscas librerías externas en el catálogo, usa go_discover_package o go_inspect_package.\n4) Con el pkg y symbol encontrados (o con una ruta local de proyecto como './internal/agent'), llama a go_learn_stdlib(pkg='...', symbol='...', depth=2, direction='down'|'up'|'both') para obtener el diagrama Mermaid y los enlaces.\n5) En tu respuesta final, incluye SIEMPRE tal cual el bloque Mermaid y la lista completa de enlaces vscode:// que devuelve la tool (no los omitas ni los resumas)."
	case "gojig_design":
		return "Activa la fase de diseño llamando a go_set_phase con phase='design'. Lee primero openapi.yaml, asyncapi.yaml, sql/schema.sql y .clef/*.go, ejecuta go_audit_contracts y diseña la capa domain/ pura (tipos del contrato e interfaces de puertos, sin net/http ni database/sql)."
	case "gojig_build":
		return "Activa la fase de construcción llamando a go_set_phase con phase='build'. Trabaja 1 archivo Go por turno (usa single_find_and_replace en archivos existentes y create_new_file en archivos nuevos) y después de cada cambio llama a go_verify_and_autofix hasta obtener STATUS: PASS (go build, go vet, ruleguard y go test -race)."
	case "gojig_harden":
		return "Activa la fase de construcción (go_set_phase phase='build'). Revisa que no haya métodos vacíos, stubs fijos ni errores tragados ('_, _ ='), añade tests unitarios con -race cubriendo happy path y errores/compensación, y valida con go_verify_and_autofix y go_audit_contracts."
	case "gojig_deliver":
		return "Activa la fase de entrega llamando a go_set_phase con phase='delivery'. Ejecuta go_audit_contracts, actualiza la documentación viva con go_doc_next_slice / go_doc_commit_slice y genera el borrador de PR con go_prepare_pr para revisión y firma humana."
	default:
		return "Llama primero a go_guide con el objetivo del usuario en lenguaje natural para activar la fase óptima de gojig y recibir el playbook exacto."
	}
}
