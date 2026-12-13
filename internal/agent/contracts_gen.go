package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ContractGenStep reports the outcome of a single contract-first generation step (OpenAPI or sqlc).
type ContractGenStep struct {
	Kind    string `json:"kind"`   // openapi, sqlc, ruleguard
	Status  string `json:"status"` // generated, skipped, missing_tool, error
	Spec    string `json:"spec,omitempty"`
	Command string `json:"command,omitempty"`
	Detail  string `json:"detail"`
}

// ContractGenReport summarizes deterministic 0-token contract generation for APIs and SQL.
type ContractGenReport struct {
	WorkspaceDir string            `json:"workspace_dir"`
	Steps        []ContractGenStep `json:"steps"`
	RuleFile     string            `json:"rule_file,omitempty"`
}

// GenerateContracts runs deterministic 0-token code generation from OpenAPI (oapi-codegen/ogen/go generate)
// and SQL (sqlc vet + sqlc generate), and optionally writes .clef/contract_first.go ruleguard walls
// that force edits through openapi.yaml and queries.sql instead of handwritten boilerplate.
func GenerateContracts(ctx context.Context, workspaceDir string, enforceRules bool) (ContractGenReport, error) {
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return ContractGenReport{}, err
	}

	report := ContractGenReport{WorkspaceDir: absRoot}

	// 1. OpenAPI Contract-First (openapi.yaml / openapi.yml / openapi.json)
	specRel, _ := CheckOpenAPIContracts(absRoot)
	hasOpenAPI := specRel != ""
	if hasOpenAPI {
		if hasGoGenerateDirective(absRoot) {
			gCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(gCtx, "go", "generate", "./...")
			cmd.Dir = absRoot
			if out, err := cmd.CombinedOutput(); err != nil {
				report.Steps = append(report.Steps, ContractGenStep{
					Kind:    "openapi",
					Status:  "error",
					Spec:    specRel,
					Command: "go generate ./...",
					Detail:  firstNonEmptyLine(string(out)),
				})
			} else {
				report.Steps = append(report.Steps, ContractGenStep{
					Kind:    "openapi",
					Status:  "generated",
					Spec:    specRel,
					Command: "go generate ./...",
					Detail:  "Executed go generate directives for OpenAPI contract at 0 LLM tokens",
				})
			}
		} else if _, err := exec.LookPath("oapi-codegen"); err == nil {
			report.Steps = append(report.Steps, ContractGenStep{
				Kind:    "openapi",
				Status:  "skipped",
				Spec:    specRel,
				Command: "oapi-codegen -generate types,std-http-server,client -package api " + specRel,
				Detail:  "oapi-codegen is installed; add a //go:generate directive to automate regeneration on every change",
			})
		} else {
			report.Steps = append(report.Steps, ContractGenStep{
				Kind:    "openapi",
				Status:  "missing_tool",
				Spec:    specRel,
				Command: "go install github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@latest",
				Detail:  "OpenAPI spec detected; install oapi-codegen (or ogen) and add //go:generate to enable 0-token stub generation",
			})
		}
	} else {
		report.Steps = append(report.Steps, ContractGenStep{
			Kind:   "openapi",
			Status: "skipped",
			Detail: "No openapi.yaml/openapi.json found in workspace",
		})
	}

	// 2. SQL Contract-First (sqlc.yaml / sqlc.yml)
	sqlcRel := ""
	for _, cand := range []string{"sqlc.yaml", "sqlc.yml"} {
		if _, err := os.Stat(filepath.Join(absRoot, cand)); err == nil {
			sqlcRel = cand
			break
		}
	}
	hasSQLC := sqlcRel != ""
	if hasSQLC {
		if _, err := exec.LookPath("sqlc"); err == nil {
			sCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(sCtx, "sqlc", "generate")
			cmd.Dir = absRoot
			if out, err := cmd.CombinedOutput(); err != nil {
				report.Steps = append(report.Steps, ContractGenStep{
					Kind:    "sqlc",
					Status:  "error",
					Spec:    sqlcRel,
					Command: "sqlc generate",
					Detail:  firstNonEmptyLine(string(out)),
				})
			} else {
				report.Steps = append(report.Steps, ContractGenStep{
					Kind:    "sqlc",
					Status:  "generated",
					Spec:    sqlcRel,
					Command: "sqlc generate",
					Detail:  "Generated type-safe Go Querier interfaces and models from SQL at 0 LLM tokens",
				})
			}
		} else {
			report.Steps = append(report.Steps, ContractGenStep{
				Kind:    "sqlc",
				Status:  "missing_tool",
				Spec:    sqlcRel,
				Command: "go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest",
				Detail:  "sqlc config detected; install sqlc to enable 0-token type-safe SQL codegen",
			})
		}
	} else {
		report.Steps = append(report.Steps, ContractGenStep{
			Kind:   "sqlc",
			Status: "skipped",
			Detail: "No sqlc.yaml/sqlc.yml found in workspace",
		})
	}

	// 3. Optional ruleguard walls forcing YAML/SQL-first edits (.clef/contract_first.go)
	//    and blocking hollow 9B LLM shortcuts (.clef/anti_stubs.go)
	if enforceRules && (hasOpenAPI || hasSQLC) {
		rulePath, err := writeContractFirstRules(absRoot, hasOpenAPI, hasSQLC)
		if err != nil {
			return report, err
		}
		report.RuleFile = rulePath
		report.Steps = append(report.Steps, ContractGenStep{
			Kind:   "ruleguard",
			Status: "generated",
			Spec:   rulePath,
			Detail: "Wrote contract-first ruleguard walls forcing API/SQL changes through openapi.yaml and queries.sql",
		})
		if antiStubPath, aerr := WriteAntiStubRules(absRoot); aerr == nil {
			report.Steps = append(report.Steps, ContractGenStep{
				Kind:   "ruleguard",
				Status: "generated",
				Spec:   antiStubPath,
				Detail: "Wrote anti-stub ruleguard walls blocking empty methods and swallowed '_, _ =' error assignments",
			})
		}
	}

	return report, nil
}

func hasGoGenerateDirective(absRoot string) bool {
	found := false
	_ = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if raw, rerr := os.ReadFile(path); rerr == nil && strings.Contains(string(raw), "//go:generate") {
			found = true
		}
		return nil
	})
	return found
}

func writeContractFirstRules(absRoot string, hasOpenAPI, hasSQLC bool) (string, error) {
	clefDir := filepath.Join(absRoot, ".clef")
	if err := os.MkdirAll(clefDir, 0o755); err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("//go:build ruleguard\n\n")
	sb.WriteString("package gorules\n\n")
	sb.WriteString("import \"github.com/quasilyte/go-ruleguard/dsl\"\n\n")

	if hasOpenAPI {
		sb.WriteString("// openapiFirstRoutes forces HTTP endpoints to be declared in openapi.yaml and generated via oapi-codegen/ogen.\n")
		sb.WriteString("func openapiFirstRoutes(m dsl.Matcher) {\n")
		sb.WriteString("\tm.Match(`$mux.HandleFunc($pattern, $handler)`).\n")
		sb.WriteString("\t\tWhere(!m.File().Name.Matches(`_gen\\.go$|_test\\.go$`)).\n")
		sb.WriteString("\t\tReport(`contract-first API: declare route $pattern in openapi.yaml and run go_generate_contracts instead of wiring HandleFunc manually`)\n")
		sb.WriteString("}\n\n")
	}

	if hasSQLC {
		sb.WriteString("// sqlcFirstQueries forces SQL queries to be defined in queries.sql and generated via sqlc.\n")
		sb.WriteString("func sqlcFirstQueries(m dsl.Matcher) {\n")
		sb.WriteString("\tm.Match(`$db.Query($*_)`, `$db.QueryContext($*_)`, `$db.QueryRow($*_)`, `$db.QueryRowContext($*_)`, `$db.Exec($*_)`, `$db.ExecContext($*_)`).\n")
		sb.WriteString("\t\tWhere(!m.File().Name.Matches(`\\.sql\\.go$|_test\\.go$`)).\n")
		sb.WriteString("\t\tReport(`contract-first SQL: add a named query in queries.sql and run sqlc generate (go_generate_contracts) instead of raw database/sql calls`)\n")
		sb.WriteString("}\n")
	}

	rel := ".clef/contract_first.go"
	if err := os.WriteFile(filepath.Join(absRoot, rel), []byte(sb.String()), 0o644); err != nil {
		return "", err
	}
	return rel, nil
}

// WriteAntiStubRules writes .clef/anti_stubs.go ruleguard walls that block common local-SLM shortcuts
// (empty hollow production methods and swallowing multi-return errors with '_, _ =').
func WriteAntiStubRules(absRoot string) (string, error) {
	clefDir := filepath.Join(absRoot, ".clef")
	if err := os.MkdirAll(clefDir, 0o755); err != nil {
		return "", err
	}
	content := `//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// noSwallowedMultiAssign blocks silencing both value and error via "_, _ = fn(...)".
func noSwallowedMultiAssign(m dsl.Matcher) {
	m.Match(` + "`_, _ = $fn($*_)`" + `).
		Where(!m.File().Name.Matches(` + "`_test\\.go$`" + `)).
		Report(` + "`anti-stub: do not silence return values/errors with '_, _ = $fn(...)'; handle or return the error explicitly`" + `)
}

// noEmptyProdMethod blocks hollow/stub methods with empty bodies in production packages.
func noEmptyProdMethod(m dsl.Matcher) {
	m.Match(` + "`func ($r $t) $name($*_) {}`" + `).
		Where(!m.File().Name.Matches(` + "`_test\\.go$`" + `)).
		Report(` + "`anti-stub: method $name has an empty body; inject the real port/dependency instead of leaving a hollow stub`" + `)
}
`
	rel := ".clef/anti_stubs.go"
	if err := os.WriteFile(filepath.Join(absRoot, rel), []byte(content), 0o644); err != nil {
		return "", err
	}
	return rel, nil
}
