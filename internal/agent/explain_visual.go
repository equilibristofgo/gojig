package agent

import (
	"bytes"
	"fmt"
	"html/template"
	"path/filepath"
	"sort"
	"strings"
)

// formatHarnessMermaid renders a live Mermaid flowchart colored by real guardrail status
// and includes the workspace's actual package DAG when multi-package.
func formatHarnessMermaid(r HarnessReport) string {
	var sb strings.Builder
	sb.WriteString("flowchart TD\n")
	sb.WriteString("    classDef active fill:#14532d,stroke:#22c55e,color:#f0fdf4,stroke-width:1.5px\n")
	sb.WriteString("    classDef ondemand fill:#78350f,stroke:#f59e0b,color:#fffbeb,stroke-width:1.5px\n")
	sb.WriteString("    classDef degraded fill:#7c2d12,stroke:#fb923c,color:#fff7ed,stroke-width:1.5px\n")
	sb.WriteString("    classDef inactive fill:#1e293b,stroke:#64748b,color:#cbd5e1,stroke-dasharray:4 4\n")
	sb.WriteString("    classDef outcome fill:#1e3a8a,stroke:#60a5fa,color:#eff6ff,stroke-width:2px\n\n")

	sb.WriteString("    GOAL([\"Goal / Prompt\"])\n")

	// Group guardrails by HarnessPhase preserving sorted order
	type phaseGroup struct {
		phase HarnessPhase
		items []GuardrailSpec
	}
	var groups []phaseGroup
	groupIdx := map[HarnessPhase]int{}
	for _, g := range r.Guardrails {
		idx, ok := groupIdx[g.Phase]
		if !ok {
			idx = len(groups)
			groupIdx[g.Phase] = idx
			groups = append(groups, phaseGroup{phase: g.Phase})
		}
		groups[idx].items = append(groups[idx].items, g)
	}

	var prevLastID string
	prevLastID = "GOAL"
	var crossItems []GuardrailSpec

	for gi, grp := range groups {
		if grp.phase == PhaseCrossCutting {
			crossItems = grp.items
			continue
		}
		subID := fmt.Sprintf("P%d", gi+1)
		sb.WriteString(fmt.Sprintf("    subgraph %s[\"%s\"]\n", subID, escapeMermaidLabel(string(grp.phase))))
		sb.WriteString("        direction LR\n")
		var localPrev string
		for _, g := range grp.items {
			nodeID := sanitizeMermaidID(g.ID)
			label := g.FlowLabel
			if label == "" {
				label = g.Name
			}
			sb.WriteString(fmt.Sprintf("        %s[\"%s\"]:::%s\n", nodeID, escapeMermaidLabel(label), mermaidClass(g.Status)))
			if localPrev != "" {
				sb.WriteString(fmt.Sprintf("        %s --> %s\n", localPrev, nodeID))
			}
			localPrev = nodeID
		}
		sb.WriteString("    end\n")
		if len(grp.items) > 0 {
			firstID := sanitizeMermaidID(grp.items[0].ID)
			sb.WriteString(fmt.Sprintf("    %s --> %s\n", prevLastID, firstID))
			prevLastID = sanitizeMermaidID(grp.items[len(grp.items)-1].ID)
		}
	}

	sb.WriteString("    RECEIPT([\"Commit + Guardrail Receipt / Rollback\"]):::outcome\n")
	if prevLastID != "" {
		sb.WriteString(fmt.Sprintf("    %s --> RECEIPT\n", prevLastID))
	}

	if len(crossItems) > 0 {
		sb.WriteString("    subgraph XC[\"Cross-Cutting Safety & Telemetry\"]\n")
		sb.WriteString("        direction LR\n")
		for _, g := range crossItems {
			nodeID := sanitizeMermaidID(g.ID)
			label := g.FlowLabel
			if label == "" {
				label = g.Name
			}
			sb.WriteString(fmt.Sprintf("        %s[\"%s\"]:::%s\n", nodeID, escapeMermaidLabel(label), mermaidClass(g.Status)))
		}
		sb.WriteString("    end\n")
	}

	if len(r.Environment.PackageDAGOrder) > 1 {
		sb.WriteString("    subgraph DAG[\"Workspace Package DAG (leaf -> root)\"]\n")
		sb.WriteString("        direction LR\n")
		for i, pkg := range r.Environment.PackageDAGOrder {
			id := fmt.Sprintf("PKG_%d", i)
			sb.WriteString(fmt.Sprintf("        %s[\"%s\"]\n", id, escapeMermaidLabel(pkg)))
			if i > 0 {
				sb.WriteString(fmt.Sprintf("        PKG_%d --> %s\n", i-1, id))
			}
		}
		sb.WriteString("    end\n")
	}

	return sb.String()
}

func sanitizeMermaidID(id string) string {
	var sb strings.Builder
	sb.WriteString("G_")
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('_')
		}
	}
	return sb.String()
}

func escapeMermaidLabel(s string) string {
	s = strings.ReplaceAll(s, `"`, `'`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func mermaidClass(status GuardrailStatus) string {
	switch status {
	case GuardrailActive:
		return "active"
	case GuardrailOnDemand:
		return "ondemand"
	case GuardrailDegraded:
		return "degraded"
	default:
		return "inactive"
	}
}

type htmlPhaseGroup struct {
	Phase      string
	ShortTitle string
	Items      []GuardrailSpec
}

type htmlBinaryRow struct {
	Name      string
	Status    string
	Installed bool
}

type htmlDashboardData struct {
	WorkspaceName     string
	Report            HarnessReport
	Phases            []htmlPhaseGroup
	Categories        []string
	Binaries          []htmlBinaryRow
	InstalledBinCount int
	TotalBinCount     int
	ActiveGuardCount  int
	TotalGuardCount   int
	MermaidSource     string
	CompactReceipt    string
}

// formatHarnessHTML renders a self-contained, zero-dependency interactive HTML explainer dashboard.
func formatHarnessHTML(r HarnessReport) (string, error) {
	// Ensure guardrails and workflows are populated even if caller passed a narrower scope.
	if len(r.Guardrails) == 0 {
		r.Guardrails = DefaultGuardrailRegistry()
	}
	if len(r.Workflows) == 0 {
		r.Workflows = DefaultWorkflowPlaybooks()
	}
	if len(r.Tools) == 0 {
		r.Tools = DefaultToolCatalog()
	}

	var phases []htmlPhaseGroup
	phaseIdx := map[HarnessPhase]int{}
	catSet := map[string]bool{}
	activeCount := 0

	for _, g := range r.Guardrails {
		if g.Status == GuardrailActive {
			activeCount++
		}
		if g.Category != "" {
			catSet[g.Category] = true
		}
		idx, ok := phaseIdx[g.Phase]
		if !ok {
			idx = len(phases)
			phaseIdx[g.Phase] = idx
			phases = append(phases, htmlPhaseGroup{
				Phase:      string(g.Phase),
				ShortTitle: string(g.Phase),
			})
		}
		phases[idx].Items = append(phases[idx].Items, g)
	}

	categories := make([]string, 0, len(catSet))
	for c := range catSet {
		categories = append(categories, c)
	}
	sort.Strings(categories)

	binOrder := []string{"go", "gopls", "golangci-lint", "dlv", "gremlins", "git"}
	bins := make([]htmlBinaryRow, 0, len(binOrder))
	installedBins := 0
	for _, b := range binOrder {
		st := r.Environment.Binaries[b]
		ok := st != "" && !strings.HasPrefix(st, "not found")
		if ok {
			installedBins++
		}
		bins = append(bins, htmlBinaryRow{Name: b, Status: st, Installed: ok})
	}

	var compactReceipt string
	if r.LastReceipt != nil {
		compactReceipt = r.LastReceipt.FormatCompact()
	}

	data := htmlDashboardData{
		WorkspaceName:     filepath.Base(r.Environment.WorkspaceDir),
		Report:            r,
		Phases:            phases,
		Categories:        categories,
		Binaries:          bins,
		InstalledBinCount: installedBins,
		TotalBinCount:     len(binOrder),
		ActiveGuardCount:  activeCount,
		TotalGuardCount:   len(r.Guardrails),
		MermaidSource:     formatHarnessMermaid(r),
		CompactReceipt:    compactReceipt,
	}

	tmpl, err := template.New("harness").Parse(harnessHTMLTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse harness HTML template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("failed to render harness HTML: %w", err)
	}
	return buf.String(), nil
}

const harnessHTMLTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>gojig Harness Explorer — {{.WorkspaceName}}</title>
<style>
  :root {
    --bg: #0b1020;
    --panel: #121a2f;
    --panel-2: #18233d;
    --border: #263556;
    --text: #e2e8f0;
    --muted: #94a3b8;
    --green: #22c55e;
    --green-bg: rgba(34, 197, 94, 0.14);
    --amber: #f59e0b;
    --amber-bg: rgba(245, 158, 11, 0.14);
    --orange: #fb923c;
    --orange-bg: rgba(251, 146, 60, 0.14);
    --slate: #64748b;
    --slate-bg: rgba(100, 116, 139, 0.18);
    --blue: #60a5fa;
    --blue-bg: rgba(96, 165, 250, 0.14);
    --cyan: #22d3ee;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Inter, sans-serif;
    background: var(--bg);
    color: var(--text);
    line-height: 1.55;
  }
  .container { max-width: 1240px; margin: 0 auto; padding: 28px 20px 64px; }
  header {
    display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-end;
    gap: 16px; border-bottom: 1px solid var(--border); padding-bottom: 20px; margin-bottom: 24px;
  }
  h1 { margin: 0; font-size: 1.75rem; letter-spacing: -0.02em; }
  .subtitle { color: var(--muted); margin-top: 6px; font-size: 0.95rem; }
  .workspace-pill {
    background: var(--panel-2); border: 1px solid var(--border); border-radius: 999px;
    padding: 6px 14px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.82rem; color: var(--cyan);
  }
  .kpis {
    display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 12px; margin-bottom: 28px;
  }
  .kpi {
    background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 14px 16px;
  }
  .kpi-label { font-size: 0.78rem; color: var(--muted); text-transform: uppercase; letter-spacing: 0.05em; }
  .kpi-val { font-size: 1.45rem; font-weight: 700; margin-top: 4px; }
  .kpi-sub { font-size: 0.8rem; color: var(--muted); margin-top: 2px; }
  section { margin-bottom: 34px; }
  h2 { font-size: 1.2rem; margin: 0 0 12px; display: flex; align-items: center; gap: 8px; }
  .section-hint { color: var(--muted); font-size: 0.9rem; margin: -6px 0 14px; }
  .legend { display: flex; flex-wrap: wrap; gap: 10px; margin-bottom: 14px; font-size: 0.82rem; }
  .badge {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 9px; border-radius: 999px; font-size: 0.74rem; font-weight: 600;
    border: 1px solid transparent; white-space: nowrap;
  }
  .st-active { color: var(--green); background: var(--green-bg); border-color: rgba(34,197,94,0.35); }
  .st-on-demand { color: var(--amber); background: var(--amber-bg); border-color: rgba(245,158,11,0.35); }
  .st-degraded { color: var(--orange); background: var(--orange-bg); border-color: rgba(251,146,60,0.35); }
  .st-inactive { color: var(--slate); background: var(--slate-bg); border-color: rgba(100,116,139,0.35); }
  .st-zero { color: var(--blue); background: var(--blue-bg); border-color: rgba(96,165,250,0.35); }
  .st-cat { color: var(--muted); background: var(--panel-2); border-color: var(--border); }

  /* Visual Journey Lanes */
  .journey { display: flex; flex-direction: column; gap: 12px; }
  .lane {
    background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 14px 16px;
  }
  .lane-title {
    font-size: 0.82rem; font-weight: 700; text-transform: uppercase; letter-spacing: 0.06em;
    color: var(--cyan); margin-bottom: 10px;
  }
  .flow-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .flow-node {
    display: inline-flex; flex-direction: column; gap: 2px;
    padding: 8px 12px; border-radius: 10px; text-decoration: none; color: var(--text);
    background: var(--panel-2); border: 1px solid var(--border);
    transition: transform 0.12s ease, border-color 0.12s ease;
    font-size: 0.84rem; font-weight: 600;
  }
  .flow-node:hover { transform: translateY(-2px); border-color: var(--blue); }
  .flow-node.st-active { border-color: rgba(34,197,94,0.55); background: rgba(20,83,45,0.28); }
  .flow-node.st-on-demand { border-color: rgba(245,158,11,0.55); background: rgba(120,53,15,0.28); }
  .flow-node.st-degraded { border-color: rgba(251,146,60,0.55); background: rgba(124,45,18,0.28); }
  .flow-node.st-inactive { border-style: dashed; opacity: 0.72; }
  .flow-arrow { color: var(--muted); font-weight: 700; user-select: none; }

  /* Filter bar */
  .filters { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 16px; }
  .filter-btn {
    background: var(--panel); color: var(--text); border: 1px solid var(--border);
    border-radius: 999px; padding: 5px 12px; font-size: 0.8rem; cursor: pointer;
  }
  .filter-btn.active { background: var(--blue-bg); border-color: var(--blue); color: var(--blue); font-weight: 600; }

  /* Guardrail Cards */
  .cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 14px; }
  .card {
    background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 16px;
    display: flex; flex-direction: column; gap: 8px;
  }
  .card-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 8px; }
  .card-title { font-weight: 700; font-size: 0.96rem; }
  .card-badges { display: flex; flex-wrap: wrap; gap: 6px; }
  .card-protects { font-size: 0.88rem; color: var(--text); font-weight: 500; }
  .card-explain { font-size: 0.84rem; color: var(--muted); }
  .card-detail {
    margin-top: auto; padding-top: 8px; border-top: 1px dashed var(--border);
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.77rem; color: var(--cyan);
  }

  /* Repo X-Ray */
  .xray-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 14px; }
  .panel { background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 16px; }
  .dag-chain { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 10px; }
  .dag-pkg {
    background: var(--panel-2); border: 1px solid var(--blue); color: var(--blue);
    border-radius: 8px; padding: 4px 10px; font-family: ui-monospace, monospace; font-size: 0.82rem; font-weight: 600;
  }
  .rule-search {
    width: 100%; padding: 8px 12px; border-radius: 8px; border: 1px solid var(--border);
    background: var(--bg); color: var(--text); font-size: 0.86rem; margin-bottom: 10px;
  }
  .rule-list { list-style: none; padding: 0; margin: 0; max-height: 280px; overflow-y: auto; display: flex; flex-direction: column; gap: 6px; }
  .rule-item {
    background: var(--panel-2); border: 1px solid var(--border); border-radius: 8px;
    padding: 8px 10px; font-size: 0.82rem;
  }
  .bin-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px; margin-top: 8px; }
  .bin-item {
    background: var(--panel-2); border: 1px solid var(--border); border-radius: 8px; padding: 8px 10px; font-size: 0.8rem;
  }

  /* Playbooks */
  .playbooks { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 12px; }
  .playbook {
    background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 14px 16px;
  }
  .playbook-title { font-weight: 700; font-size: 0.92rem; margin-bottom: 8px; }
  .tool-chain { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-bottom: 8px; }
  .tool-chip {
    background: var(--blue-bg); border: 1px solid rgba(96,165,250,0.4); color: var(--blue);
    border-radius: 6px; padding: 2px 8px; font-family: ui-monospace, monospace; font-size: 0.77rem;
  }
  .playbook-why { font-size: 0.83rem; color: var(--muted); }
  .playbook-examples { margin-top: 10px; display: flex; flex-direction: column; gap: 6px; }
  .ex-block {
    background: var(--bg); border: 1px solid var(--border); border-radius: 8px;
    padding: 6px 9px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.74rem;
    color: var(--cyan); overflow-x: auto; white-space: pre-wrap; word-break: break-word;
  }
  .ex-label {
    font-size: 0.68rem; font-weight: 700; text-transform: uppercase; letter-spacing: 0.05em;
    color: var(--muted); display: block; margin-bottom: 2px; font-family: -apple-system, sans-serif;
  }

  /* Receipt & Mermaid */
  .receipt-box {
    background: var(--panel); border: 1px solid var(--green); border-radius: 12px; padding: 14px 16px;
    font-family: ui-monospace, monospace; font-size: 0.84rem;
  }
  details { background: var(--panel); border: 1px solid var(--border); border-radius: 12px; padding: 12px 16px; }
  summary { cursor: pointer; font-weight: 600; font-size: 0.9rem; }
  pre {
    background: var(--bg); border: 1px solid var(--border); border-radius: 8px; padding: 12px;
    overflow-x: auto; font-size: 0.78rem; color: var(--cyan);
  }
  .copy-btn {
    margin-top: 8px; background: var(--panel-2); color: var(--text); border: 1px solid var(--border);
    border-radius: 6px; padding: 5px 10px; font-size: 0.78rem; cursor: pointer;
  }
</style>
</head>
<body>
<div class="container">
  <header>
    <div>
      <h1>gojig — Visual Harness &amp; Guardrails Guide</h1>
      <div class="subtitle">Live deterministic explanation of what runs under the hood when gojig edits and verifies Go code.</div>
    </div>
    <div class="workspace-pill">{{.Report.Environment.WorkspaceDir}}</div>
  </header>

  <div class="kpis">
    <div class="kpi">
      <div class="kpi-label">Guardrails Active</div>
      <div class="kpi-val">{{.ActiveGuardCount}} / {{.TotalGuardCount}}</div>
      <div class="kpi-sub">Deterministic Go safety net</div>
    </div>
    <div class="kpi">
      <div class="kpi-label">Toolchain Binaries</div>
      <div class="kpi-val">{{.InstalledBinCount}} / {{.TotalBinCount}}</div>
      <div class="kpi-sub">go, gopls, lint, dlv, gremlins, git</div>
    </div>
    <div class="kpi">
      <div class="kpi-label">.clef/*.go Rules</div>
      <div class="kpi-val">{{len .Report.Environment.RuleguardRules}}</div>
      <div class="kpi-sub">{{len .Report.Environment.RuleguardFiles}} file(s) · 0 tokens until violated</div>
    </div>
    <div class="kpi">
      <div class="kpi-label">Shrinking Baseline</div>
      <div class="kpi-val">{{.Report.Environment.BaselineCount}}</div>
      <div class="kpi-sub">{{if .Report.Environment.BaselinePresent}}Legacy violations frozen{{else}}No baseline file{{end}}</div>
    </div>
    <div class="kpi">
      <div class="kpi-label">Package DAG</div>
      <div class="kpi-val">{{.Report.Environment.PackageDAGCount}}</div>
      <div class="kpi-sub">Fuzz: {{.Report.Environment.FuzzTargetCount}} · Bench: {{.Report.Environment.BenchmarkCount}}</div>
    </div>
  </div>

  {{if .CompactReceipt}}
  <section>
    <h2>Last Verification Receipt</h2>
    <div class="receipt-box">{{.CompactReceipt}}</div>
  </section>
  {{end}}

  <section>
    <h2>1. The Journey of a Change (Live Flow)</h2>
    <div class="section-hint">Click any step in the pipeline to jump to its explanation card below.</div>
    <div class="legend">
      <span class="badge st-active">active</span>
      <span class="badge st-on-demand">on-demand</span>
      <span class="badge st-degraded">degraded</span>
      <span class="badge st-inactive">inactive</span>
    </div>
    <div class="journey">
      {{range .Phases}}
      <div class="lane">
        <div class="lane-title">{{.Phase}}</div>
        <div class="flow-row">
          {{range $i, $g := .Items}}
            {{if $i}}<span class="flow-arrow">→</span>{{end}}
            <a class="flow-node st-{{$g.Status}}" href="#card-{{$g.ID}}">
              <span>{{if $g.FlowLabel}}{{$g.FlowLabel}}{{else}}{{$g.Name}}{{end}}</span>
            </a>
          {{end}}
        </div>
      </div>
      {{end}}
    </div>
  </section>

  <section>
    <h2>2. Why Each Guardrail Exists</h2>
    <div class="section-hint">Filter by category to inspect what Go bugs each guardrail prevents and how it is configured in this repository.</div>
    <div class="filters">
      <button class="filter-btn active" onclick="filterCards('all', this)">All ({{.TotalGuardCount}})</button>
      {{range .Categories}}
      <button class="filter-btn" onclick="filterCards('{{.}}', this)">{{.}}</button>
      {{end}}
    </div>
    <div class="cards" id="guardrail-cards">
      {{range .Report.Guardrails}}
      <article class="card" id="card-{{.ID}}" data-cat="{{.Category}}">
        <div class="card-head">
          <div class="card-title">{{.Name}}</div>
        </div>
        <div class="card-badges">
          <span class="badge st-{{.Status}}">{{.Status}}</span>
          <span class="badge st-cat">{{.Phase}}</span>
          {{if .Category}}<span class="badge st-cat">{{.Category}}</span>{{end}}
          {{if .ZeroToken}}<span class="badge st-zero">0 tokens</span>{{end}}
        </div>
        <div class="card-protects">{{.WhatItProtects}}</div>
        {{if .Explanation}}<div class="card-explain">{{.Explanation}}</div>{{end}}
        <div class="card-detail">{{.Detail}}</div>
      </article>
      {{end}}
    </div>
  </section>

  <section>
    <h2>3. This Repository X-Ray</h2>
    <div class="xray-grid">
      <div class="panel">
        <strong>Package DAG (leaf → root)</strong>
        {{if .Report.Environment.PackageDAGOrder}}
        <div class="dag-chain">
          {{range $i, $pkg := .Report.Environment.PackageDAGOrder}}
            {{if $i}}<span class="flow-arrow">→</span>{{end}}
            <span class="dag-pkg">{{$pkg}}</span>
          {{end}}
        </div>
        {{else}}
        <div class="card-explain" style="margin-top:8px;">Single package or no Go packages detected.</div>
        {{end}}
        <div style="margin-top:16px;"><strong>Detected Binaries</strong></div>
        <div class="bin-grid">
          {{range .Binaries}}
          <div class="bin-item">
            <div><strong>{{.Name}}</strong></div>
            <div style="color:{{if .Installed}}var(--green){{else}}var(--amber){{end}}">{{.Status}}</div>
          </div>
          {{end}}
        </div>
      </div>

      <div class="panel">
        <strong>Active .clef/*.go Rules ({{len .Report.Environment.RuleguardRules}})</strong>
        <div class="card-explain" style="margin:4px 0 8px;">Linter source: <code>{{.Report.Environment.LintConfigSource}}</code> (preset: <code>{{.Report.Environment.LintPreset}}</code>)</div>
        {{if .Report.Environment.RuleguardRules}}
        <input class="rule-search" type="text" placeholder="Search active rules..." oninput="filterRules(this.value)">
        <ul class="rule-list" id="rule-list">
          {{range .Report.Environment.RuleguardRules}}
          <li class="rule-item">{{.}}</li>
          {{end}}
        </ul>
        {{else}}
        <div class="card-explain">No custom .clef/*.go rules yet. Use <code>go_mine_conventions</code> or <code>go_add_style_rule</code>.</div>
        {{end}}
      </div>
    </div>
  </section>

  <section>
    <h2>4. Which MCP Tool Should I Use? (Playbooks)</h2>
    <div class="playbooks">
      {{range .Report.Workflows}}
      <div class="playbook">
        <div class="playbook-title">{{.Scenario}}</div>
        <div class="tool-chain">
          {{range $i, $t := .ToolChain}}
            {{if $i}}<span class="flow-arrow">→</span>{{end}}
            <span class="tool-chip">{{$t}}</span>
          {{end}}
        </div>
        <div class="playbook-why">{{.Why}}</div>
        {{if or .CLIExample .MCPExample}}
        <div class="playbook-examples">
          {{if .CLIExample}}<div class="ex-block"><span class="ex-label">CLI</span>{{.CLIExample}}</div>{{end}}
          {{if .MCPExample}}<div class="ex-block"><span class="ex-label">MCP / Chat</span>{{.MCPExample}}</div>{{end}}
        </div>
        {{end}}
      </div>
      {{end}}
    </div>
  </section>

  <section>
    <details>
      <summary>Mermaid Source (paste into GitHub, VS Code, Obsidian, or Slidev)</summary>
      <pre id="mermaid-src">{{.MermaidSource}}</pre>
      <button class="copy-btn" onclick="copyMermaid()">Copy Mermaid</button>
    </details>
  </section>
</div>
<script>
function filterCards(cat, btn) {
  document.querySelectorAll('.filter-btn').forEach(b => b.classList.remove('active'));
  btn.classList.add('active');
  document.querySelectorAll('#guardrail-cards .card').forEach(c => {
    c.style.display = (cat === 'all' || c.dataset.cat === cat) ? '' : 'none';
  });
}
function filterRules(q) {
  const needle = q.toLowerCase();
  document.querySelectorAll('#rule-list .rule-item').forEach(li => {
    li.style.display = li.textContent.toLowerCase().includes(needle) ? '' : 'none';
  });
}
function copyMermaid() {
  const txt = document.getElementById('mermaid-src').textContent;
  if (navigator.clipboard) { navigator.clipboard.writeText(txt); }
}
</script>
</body>
</html>
`
