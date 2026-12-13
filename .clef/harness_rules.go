//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// requireGuardrailExplanation enforces that every GuardrailSpec literal declares
// Category, FlowLabel, and free-text Explanation so visual docs (Mermaid + HTML) stay complete.
func requireGuardrailExplanation(m dsl.Matcher) {
	m.Match(`GuardrailSpec{$*fields}`).
		Where(!m["fields"].Text.Matches(`Explanation:`) || !m["fields"].Text.Matches(`FlowLabel:`) || !m["fields"].Text.Matches(`Category:`)).
		Report(`harness docs: every GuardrailSpec must define Category, FlowLabel, and Explanation so visual docs stay complete. Canonical example: internal/agent/explain.go`)
}

// requirePlaybookExamples enforces that every WorkflowPlaybook includes concrete CLI and MCP examples.
func requirePlaybookExamples(m dsl.Matcher) {
	m.Match(`WorkflowPlaybook{$*fields}`).
		Where(!m["fields"].Text.Matches(`CLIExample:`) || !m["fields"].Text.Matches(`MCPExample:`)).
		Report(`harness docs: every WorkflowPlaybook must include CLIExample and MCPExample. Canonical example: internal/agent/explain.go`)
}

// requireFlagUsageText forbids registering CLI flags with an empty help description.
func requireFlagUsageText(m dsl.Matcher) {
	m.Match(`flag.StringVar($_, $_, $_, "")`, `flag.BoolVar($_, $_, $_, "")`, `flag.IntVar($_, $_, $_, "")`).
		Report(`cli docs: CLI flags must include a descriptive help string for --help. Canonical example: cmd/gojig/main.go`)
}
