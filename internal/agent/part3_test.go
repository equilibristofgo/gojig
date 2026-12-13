package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPart3GuardrailsDetectors(t *testing.T) {
	dir := t.TempDir()

	// 1. OpenAPI spec missing a route registered in Go
	spec := "openapi: 3.1.0\ninfo:\n  title: Demo\npaths:\n  /health:\n    get:\n      responses:\n        '200': {}\n"
	if err := os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Go file with SQLi risk, SELECT *, missing rows.Close(), and hardcoded secret
	badGo := `package demo

import (
	"database/sql"
	"fmt"
	"net/http"
)

const api_key = "super_secret_live_token_1234567890"

func badQuery(db *sql.DB, id string) error {
	_, err := db.Query(fmt.Sprintf("SELECT * FROM users WHERE id = %s", id))
	return err
}

func routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /orders", func(w http.ResponseWriter, r *http.Request) {})
}
`
	if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte(badGo), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := RunPart3Audit(context.Background(), dir)
	if err != nil {
		t.Fatalf("RunPart3Audit failed: %v", err)
	}
	if report.Passed {
		t.Fatalf("expected audit to fail on SQLi/rows.Close/secret, got passed=true")
	}
	if report.OpenAPISpec != "openapi.yaml" {
		t.Errorf("expected openapi.yaml, got %q", report.OpenAPISpec)
	}
	if report.SecretFindings == 0 {
		t.Errorf("expected secret finding, got 0")
	}

	rulesSeen := map[string]bool{}
	for _, f := range report.Findings {
		rulesSeen[f.Rule] = true
	}
	for _, want := range []string{"openapi_route_drift", "sql_injection_risk", "sql_no_select_star", "sql_rows_close"} {
		if !rulesSeen[want] {
			t.Errorf("expected rule %q in findings: %+v", want, report.Findings)
		}
	}

	// 3. Benchmark regression comparison
	base := ParseBenchOutput("BenchmarkFoo-8   100000   100.0 ns/op   64 B/op   2 allocs/op\n")
	curr := ParseBenchOutput("BenchmarkFoo-8   100000   150.0 ns/op   96 B/op   4 allocs/op\n")
	perfFindings := CompareBenchSamples(base, curr, 20.0)
	if len(perfFindings) != 2 {
		t.Fatalf("expected 2 perf regression findings (latency + allocs), got %+v", perfFindings)
	}
}

func TestPrepareVerifiedPRLivingDocsGate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "package demo\n\n// Add sums two ints.\nfunc Add(a, b int) int { return a + b }\n"
	if err := os.WriteFile(filepath.Join(dir, "add.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	// Commit living docs, then modify add.go to trigger stale gate.
	next, err := NextDocSlice(dir)
	if err != nil || next.Slice == nil {
		t.Fatalf("NextDocSlice: %v", err)
	}
	if _, err := CommitDocSlice(dir, DocAnswer{
		SliceID: next.Slice.SliceID,
		ASTHash: next.Slice.ASTHash,
		Summary: "Adds numbers with `Add`.",
	}, false); err != nil {
		t.Fatalf("CommitDocSlice: %v", err)
	}

	// Fresh -> ready for sign-off
	pr1, err := PrepareVerifiedPR(context.Background(), dir, "feat(demo): add Add helper")
	if err != nil {
		t.Fatalf("PrepareVerifiedPR: %v", err)
	}
	if !pr1.ReadyForSignOff || !pr1.LivingDocsFresh {
		t.Fatalf("expected ReadyForSignOff=true when docs fresh, got: %+v", pr1)
	}

	// Edit source -> stale docs block PR!
	if err := os.WriteFile(filepath.Join(dir, "add.go"), []byte(src+"\n// Sub subtracts.\nfunc Sub(a, b int) int { return a - b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pr2, err := PrepareVerifiedPR(context.Background(), dir, "feat(demo): add Sub")
	if err != nil {
		t.Fatalf("PrepareVerifiedPR after edit: %v", err)
	}
	if pr2.ReadyForSignOff || pr2.LivingDocsFresh {
		t.Fatalf("expected stale living docs to block PR, got: %+v", pr2)
	}
	if !strings.Contains(pr2.MarkdownBody, "Blocking Items Before PR") {
		t.Errorf("expected blocking items section in PR markdown:\n%s", pr2.MarkdownBody)
	}
}

func TestContractFirstRulesAndInitWorkspace(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte("openapi: 3.1.0\npaths: {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sqlc.yaml"), []byte("version: '2'\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n\n// Ping returns ok.\nfunc Ping() string { return \"ok\" }\n"), 0o644)

	rep, err := GenerateContracts(context.Background(), dir, true)
	if err != nil {
		t.Fatalf("GenerateContracts failed: %v", err)
	}
	if rep.RuleFile != ".clef/contract_first.go" {
		t.Fatalf("expected .clef/contract_first.go, got %q", rep.RuleFile)
	}
	ruleBytes, err := os.ReadFile(filepath.Join(dir, rep.RuleFile))
	if err != nil {
		t.Fatalf("read contract_first.go: %v", err)
	}
	if !strings.Contains(string(ruleBytes), "openapiFirstRoutes") || !strings.Contains(string(ruleBytes), "sqlcFirstQueries") {
		t.Errorf("expected both OpenAPI and sqlc rules in contract_first.go:\n%s", string(ruleBytes))
	}

	initRep, err := InitWorkspace(context.Background(), dir)
	if err != nil {
		t.Fatalf("InitWorkspace failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".roo", "mcp.json")); err != nil {
		t.Errorf("expected .roo/mcp.json to be created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".clef", "repo-map.md")); err != nil {
		t.Errorf("expected .clef/repo-map.md to be created: %v", err)
	}
	if len(initRep.NextSteps) < 3 {
		t.Errorf("expected onboarding next steps, got %+v", initRep.NextSteps)
	}
}

func TestAntoraNonDestructiveModule(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "svc.go"), []byte("package svc\n\n// Item is a domain model.\ntype Item struct { ID string }\n"), 0o644)

	// Pre-existing Antora docs/ (e.g. a real product repo like vericool)
	rootPages := filepath.Join(dir, "docs", "modules", "ROOT", "pages")
	_ = os.MkdirAll(rootPages, 0o755)
	origAntora := "name: my-product\ntitle: My Product\nversion: '1.0'\nnav:\n  - modules/ROOT/nav.adoc\n"
	origIndex := "= Handcrafted Product Docs\n\nDo not overwrite me!\n"
	_ = os.WriteFile(filepath.Join(dir, "docs", "antora.yml"), []byte(origAntora), 0o644)
	_ = os.WriteFile(filepath.Join(rootPages, "index.adoc"), []byte(origIndex), 0o644)

	_, err := RenderAntoraDocsWithOptions(dir, AntoraRenderOptions{
		OutDir:     "docs",
		ModuleName: "tech",
	})
	if err != nil {
		t.Fatalf("RenderAntoraDocsWithOptions failed: %v", err)
	}

	// Verify existing ROOT/pages/index.adoc is untouched
	gotIndex, _ := os.ReadFile(filepath.Join(rootPages, "index.adoc"))
	if string(gotIndex) != origIndex {
		t.Fatalf("existing ROOT/pages/index.adoc was modified!\nwant:\n%s\ngot:\n%s", origIndex, string(gotIndex))
	}
	// Verify antora.yml preserved original header and appended modules/tech/nav.adoc
	gotAntora, _ := os.ReadFile(filepath.Join(dir, "docs", "antora.yml"))
	if !strings.Contains(string(gotAntora), "name: my-product") || !strings.Contains(string(gotAntora), "modules/tech/nav.adoc") {
		t.Fatalf("unexpected antora.yml after non-destructive render:\n%s", string(gotAntora))
	}
	// Verify new tech module glossary and index exist
	if _, err := os.Stat(filepath.Join(dir, "docs", "modules", "tech", "pages", "glossary.adoc")); err != nil {
		t.Errorf("expected modules/tech/pages/glossary.adoc: %v", err)
	}
}
