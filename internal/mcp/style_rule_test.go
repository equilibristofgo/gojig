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
		AddStyleRuleFn: func(ctx context.Context, linter, rgName, rgPattern, rgWhere, rgMsg, rgFile string) (string, error) {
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

