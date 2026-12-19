package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContractsAuditDetectors(t *testing.T) {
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

	report, err := RunContractsAudit(context.Background(), dir)
	if err != nil {
		t.Fatalf("RunContractsAudit failed: %v", err)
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

	initRep, err := InitWorkspace(context.Background(), dir, false)
	if err != nil {
		t.Fatalf("InitWorkspace failed: %v", err)
	}
	continueConfigPath := filepath.Join(dir, ".continue", "mcpServers", "gojig.yaml")
	continueConfig, err := os.ReadFile(continueConfigPath)
	if err != nil {
		t.Fatalf("expected Continue MCP config to be created: %v", err)
	}
	if !strings.Contains(string(continueConfig), "schema: v1") || !strings.Contains(string(continueConfig), dir) {
		t.Errorf("expected Continue MCP config to include schema and workspace path:\n%s", continueConfig)
	}
	if _, err := os.Stat(filepath.Join(dir, ".roo", "mcp.json")); !os.IsNotExist(err) {
		t.Errorf("did not expect Roo MCP config by default, stat error: %v", err)
	}
	rooRep, err := InitWorkspace(context.Background(), dir, true)
	if err != nil {
		t.Fatalf("InitWorkspace with Roo enabled failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".roo", "mcp.json")); err != nil {
		t.Errorf("expected .roo/mcp.json when Roo is enabled: %v", err)
	}
	if !strings.Contains(strings.Join(rooRep.PreservedFiles, ","), ".continue/mcpServers/gojig.yaml") {
		t.Errorf("expected Continue config to be preserved on second init, got %+v", rooRep.PreservedFiles)
	}
	rooConfigPath := filepath.Join(dir, ".roo", "mcp.json")
	rooConfigBefore, err := os.ReadFile(rooConfigPath)
	if err != nil {
		t.Fatalf("read generated Roo MCP config: %v", err)
	}
	repeatedInit, err := InitWorkspace(context.Background(), dir, true)
	if err != nil {
		t.Fatalf("repeated InitWorkspace with Roo enabled failed: %v", err)
	}
	if !strings.Contains(strings.Join(repeatedInit.PreservedFiles, ","), ".roo/mcp.json") {
		t.Errorf("expected existing Roo config to be preserved, got %+v", repeatedInit.PreservedFiles)
	}
	rooConfigAfter, err := os.ReadFile(rooConfigPath)
	if err != nil {
		t.Fatalf("reread Roo MCP config: %v", err)
	}
	if string(rooConfigAfter) != string(rooConfigBefore) {
		t.Errorf("expected existing Roo MCP config to remain unchanged")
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

func TestContractsAuditSQLRowsCloseIgnoresURLQuery(t *testing.T) {
	dir := t.TempDir()
	goCode := `package demo

import (
	"database/sql"
	"net/http"
)

func httpHandler(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("version")
}

func loopClose(db *sql.DB) error {
	rows, err := db.Query("SELECT id FROM users")
	if err != nil {
		return err
	}
	rows.Close()
	return nil
}
`
	if err := os.WriteFile(filepath.Join(dir, "ok.go"), []byte(goCode), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := RunContractsAudit(context.Background(), dir)
	if err != nil {
		t.Fatalf("RunContractsAudit failed: %v", err)
	}
	for _, f := range report.Findings {
		if f.Rule == "sql_rows_close" {
			t.Fatalf("unexpected sql_rows_close false positive: %+v", f)
		}
	}
}

func TestCompactStepFailureOutputPreservesGoTestFailuresAfterMigrations(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 60; i++ {
		sb.WriteString("2026/12/13 22:38:28 OK   00001_very_long_goose_migration_file_name_for_testing.sql (12.34ms)\n")
	}
	sb.WriteString("--- FAIL: TestAdminUsersList (0.12s)\n")
	sb.WriteString("    admin_users_test.go:42: expected 200, got 500\n")
	sb.WriteString("FAIL\tvericool/registry-server\t3.45s\n")

	got := compactStepFailureOutput("go test -race", sb.String(), 600)
	if !strings.Contains(got, "--- FAIL: TestAdminUsersList") {
		t.Fatalf("expected failure header to be preserved, got:\n%s", got)
	}
	if !strings.Contains(got, "admin_users_test.go:42") {
		t.Fatalf("expected failing file:line to be preserved, got:\n%s", got)
	}
	if !strings.Contains(got, "FAIL\tvericool/registry-server") {
		t.Fatalf("expected package FAIL summary to be preserved, got:\n%s", got)
	}
}

func TestRunCmdWithIdleTimeout(t *testing.T) {
	// 1. Command that keeps emitting output beyond idleTimeout should NOT time out
	out, idleTimedOut, err := runCmdWithIdleTimeout(
		context.Background(),
		t.TempDir(),
		150*time.Millisecond,
		"sh", "-c", "for i in 1 2 3 4; do echo tick-$i; sleep 0.06; done",
	)
	if err != nil || idleTimedOut {
		t.Fatalf("expected active streaming command to succeed, got idleTimedOut=%v err=%v out=%q", idleTimedOut, err, string(out))
	}
	if !strings.Contains(string(out), "tick-4") {
		t.Fatalf("expected full output, got %q", string(out))
	}

	// 2. Command that hangs silently should trigger idle timeout quickly
	_, idleTimedOut, err = runCmdWithIdleTimeout(
		context.Background(),
		t.TempDir(),
		120*time.Millisecond,
		"sh", "-c", "sleep 5",
	)
	if !idleTimedOut || err == nil {
		t.Fatalf("expected silent hang to trigger idle timeout, got idleTimedOut=%v err=%v", idleTimedOut, err)
	}
}

func TestCompactStepFailureOutputPreservesSIGQUITDeadlockStack(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 50; i++ {
		sb.WriteString("2026/12/13 23:50:00 OK   00001_goose_migration_setup_log_line_padding.sql (10ms)\n")
	}
	sb.WriteString("SIGQUIT: quit\n")
	sb.WriteString("goroutine 42 [sync.RWMutex.Lock]:\n")
	sb.WriteString("sync.(*RWMutex).Lock(0x12345)\n")
	sb.WriteString("\t/usr/local/go/src/sync/rwmutex.go:152 +0x70\n")
	sb.WriteString("registry-server.validateJWT({0x1, 0x2})\n")
	sb.WriteString("\t/home/jose/workspace/vericool/registry-server/crypto.go:220 +0x123\n")
	sb.WriteString("idle timeout: test produced no output for 25s (possible deadlock)\n")

	got := compactStepFailureOutput("go test -race", sb.String(), 800)
	for _, want := range []string{"SIGQUIT: quit", "sync.(*RWMutex).Lock", "crypto.go:220", "idle timeout:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in compacted SIGQUIT output, got:\n%s", want, got)
		}
	}
}

func TestCompactStepFailureOutputDropsPassingTestLogs(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 40; i++ {
		sb.WriteString("=== RUN   TestPassingVerbose\n")
		sb.WriteString("    lifecycle_ownership_test.go:74: ✔ QA-09: Ownership cerrado correctamente\n")
		sb.WriteString("--- PASS: TestPassingVerbose (0.01s)\n")
	}
	sb.WriteString("=== RUN   TestBrokenHandler\n")
	sb.WriteString("    broken_handler_test.go:99: expected 200, got 500\n")
	sb.WriteString("--- FAIL: TestBrokenHandler (0.10s)\n")
	sb.WriteString("FAIL\tregistry-server\t1.23s\n")

	got := compactStepFailureOutput("go test -race", sb.String(), 800)
	if strings.Contains(got, "lifecycle_ownership_test.go:74") {
		t.Fatalf("passing test t.Logf should be dropped, got:\n%s", got)
	}
	if !strings.Contains(got, "broken_handler_test.go:99") || !strings.Contains(got, "--- FAIL: TestBrokenHandler") {
		t.Fatalf("expected failing test assertion to be preserved, got:\n%s", got)
	}
}

func TestContractsAuditInlineIgnoreDirective(t *testing.T) {
	dir := t.TempDir()
	goCode := `package demo

import (
	"database/sql"
	"fmt"
)

func dumpAllowlisted(db *sql.DB, tbl string) error {
	// gojig:ignore sql_injection_risk,sql_no_select_star -- tbl is allowlisted
	rows, err := db.Query(fmt.Sprintf("SELECT * FROM %s", tbl))
	if err != nil {
		return err
	}
	defer rows.Close()
	return nil
}
`
	if err := os.WriteFile(filepath.Join(dir, "dump.go"), []byte(goCode), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := RunContractsAudit(context.Background(), dir)
	if err != nil {
		t.Fatalf("RunContractsAudit failed: %v", err)
	}
	if !report.Passed || len(report.Findings) != 0 {
		t.Fatalf("expected inline gojig:ignore to suppress allowlisted findings, got passed=%v findings=%+v", report.Passed, report.Findings)
	}
}
