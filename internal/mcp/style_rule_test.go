package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestServeStdio_AddStyleRule_SimulatedResponse(t *testing.T) {
	reqJSON := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"go_add_style_rule","arguments":{"linter":"bodyclose"}}}` + "\n"

	var gotLinter string
	srv := NewServerWithHandlers("/tmp/workspace", WorkflowHandlers{
		AddStyleRuleFn: func(ctx context.Context, linter, rgName, rgPattern, rgWhere, rgMsg, rgFile, canonicalExample string) (string, error) {
			gotLinter = linter
			return `enabled linter "bodyclose" in .golangci.yml`, nil
		},
	})

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), strings.NewReader(reqJSON), &out); err != nil {
		t.Fatalf("ServeStdio() error = %v", err)
	}

	if gotLinter != "bodyclose" {
		t.Fatalf("expected linter %q, got %q", "bodyclose", gotLinter)
	}

	var resp struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int    `json:"id"`
		Result  struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("unmarshal response: %v (raw: %s)", err, out.String())
	}
	if resp.Result.IsError {
		t.Fatalf("expected isError=false, got true")
	}
	if len(resp.Result.Content) != 1 || resp.Result.Content[0].Text != `enabled linter "bodyclose" in .golangci.yml` {
		t.Fatalf("unexpected content: %+v", resp.Result.Content)
	}
}

func TestServeStdio_Phase2Tools(t *testing.T) {
	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"go_lint_preset","arguments":{"preset":"strict","write_config":true}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"go_baseline_snapshot","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"go_mine_conventions","arguments":{"apply_approved":["any_vs_interface"],"create_baseline":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"go_add_style_rule","arguments":{"ruleguard_name":"r1","ruleguard_pattern":"time.Now()","ruleguard_message":"use Clock","canonical_example":"clock/clock.go"}}}`,
	}, "\n") + "\n"

	var gotPreset string
	var gotWrite bool
	var gotBaseline bool
	var gotApproved []string
	var gotCreateBase bool
	var gotCanonical string

	srv := NewServerWithHandlers("/tmp/workspace", WorkflowHandlers{
		LintPresetFn: func(ctx context.Context, preset string, writeConfig bool) (string, error) {
			gotPreset = preset
			gotWrite = writeConfig
			return "preset ok", nil
		},
		BaselineSnapshotFn: func(ctx context.Context) (string, error) {
			gotBaseline = true
			return "baseline ok", nil
		},
		MineConventionsFn: func(ctx context.Context, applyApproved []string, createBaseline bool) (string, error) {
			gotApproved = applyApproved
			gotCreateBase = createBaseline
			return "mined ok", nil
		},
		AddStyleRuleFn: func(ctx context.Context, linter, rgName, rgPattern, rgWhere, rgMsg, rgFile, canonicalExample string) (string, error) {
			gotCanonical = canonicalExample
			return "rule ok", nil
		},
	})

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), strings.NewReader(reqs), &out); err != nil {
		t.Fatalf("ServeStdio() error = %v", err)
	}
	if gotPreset != "strict" || !gotWrite {
		t.Fatalf("go_lint_preset args mismatch: preset=%q write=%v", gotPreset, gotWrite)
	}
	if !gotBaseline {
		t.Fatalf("go_baseline_snapshot not called")
	}
	if len(gotApproved) != 1 || gotApproved[0] != "any_vs_interface" || !gotCreateBase {
		t.Fatalf("go_mine_conventions args mismatch: approved=%v createBase=%v", gotApproved, gotCreateBase)
	}
	if gotCanonical != "clock/clock.go" {
		t.Fatalf("go_add_style_rule canonical_example = %q, want clock/clock.go", gotCanonical)
	}
}

