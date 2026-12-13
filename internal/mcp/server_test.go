package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/agent"
	"github.com/equilibristofgo/gojig/internal/mcp"
)

func TestMCPServerProgressNotifications(t *testing.T) {
	var capturedProgress []string
	handlers := mcp.WorkflowHandlers{
		ImplementFn: func(ctx context.Context, goal string) (string, error) {
			progress := mcp.GetProgressReporter(ctx)
			progress(0.25, 1.0, "Step 1: Planning...")
			progress(0.75, 1.0, "Step 2: Coding...")
			return "Success: " + goal, nil
		},
	}

	server := mcp.NewServerWithHandlers("/tmp", handlers)

	inputRequest := `{"jsonrpc":"2.0","id":42,"method":"tools/call","params":{"name":"implement_go_feature","arguments":{"goal":"test feature"},"_meta":{"progressToken":"token-xyz"}}}` + "\n"

	in := strings.NewReader(inputRequest)
	out := &bytes.Buffer{}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := server.ServeStdio(ctx, in, out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	outputLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	hasProgressNotif := false
	hasDollarProgress := false
	hasFinalResponse := false

	for _, line := range outputLines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var msg map[string]interface{}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("invalid json output line: %s", line)
		}

		if method, ok := msg["method"].(string); ok {
			if method == "notifications/progress" {
				hasProgressNotif = true
				params, _ := msg["params"].(map[string]interface{})
				if params["progressToken"] != "token-xyz" {
					t.Errorf("expected progressToken 'token-xyz', got %v", params["progressToken"])
				}
				capturedProgress = append(capturedProgress, params["message"].(string))
			} else if method == "$/progress" {
				hasDollarProgress = true
			}
		}

		if id, ok := msg["id"].(float64); ok && int64(id) == 42 {
			hasFinalResponse = true
		}
	}

	if !hasProgressNotif {
		t.Errorf("expected standard MCP 'notifications/progress' notifications, none found")
	}
	if !hasDollarProgress {
		t.Errorf("expected '$/progress' notification for LSP/Continue clients, none found")
	}
	if !hasFinalResponse {
		t.Errorf("expected final RPC response with id 42, none found")
	}

	t.Logf("✓ Captured %d progress messages: %v", len(capturedProgress), capturedProgress)
}

func TestMCPServerDiscoverPackageTool(t *testing.T) {
	handlers := mcp.WorkflowHandlers{
		DiscoverFn: func(ctx context.Context, query string, limit int) (string, error) {
			return `{"query":"` + query + `","packages":[{"name":"uber-go/ratelimit","import_path":"go.uber.org/ratelimit"}]}`, nil
		},
	}

	server := mcp.NewServerWithHandlers("/tmp", handlers)

	inputRequest := `{"jsonrpc":"2.0","id":100,"method":"tools/call","params":{"name":"go_discover_package","arguments":{"query":"rate limiter","limit":3}}}` + "\n"
	in := strings.NewReader(inputRequest)
	out := &bytes.Buffer{}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := server.ServeStdio(ctx, in, out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	var resp struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}

	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("expected result object in response: %v", err)
	}

	if len(result.Content) == 0 {
		t.Fatalf("expected content array in result")
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "go.uber.org/ratelimit") {
		t.Errorf("expected text to contain 'go.uber.org/ratelimit', got: %s", text)
	}
}

func TestMCPServerExplainHarnessTool(t *testing.T) {
	var gotScope, gotFormat string
	handlers := mcp.WorkflowHandlers{
		ExplainHarnessFn: func(ctx context.Context, scope, format string) (string, error) {
			gotScope = scope
			gotFormat = format
			return "# gojig — Live Harness & Guardrails Report", nil
		},
	}

	server := mcp.NewServerWithHandlers("/tmp", handlers)
	inputRequests := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"go_explain_harness","arguments":{"scope":"workflows","format":"compact"}}}` + "\n"

	in := strings.NewReader(inputRequests)
	out := &bytes.Buffer{}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := server.ServeStdio(ctx, in, out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSON-RPC responses, got %d: %s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"go_explain_harness"`) {
		t.Errorf("tools/list did not advertise go_explain_harness: %s", lines[0])
	}
	if gotScope != "workflows" || gotFormat != "compact" {
		t.Errorf("expected scope=workflows format=compact, got scope=%q format=%q", gotScope, gotFormat)
	}
	if !strings.Contains(lines[1], "Live Harness") {
		t.Errorf("unexpected tools/call response: %s", lines[1])
	}
}

// TestMCPServerToolCatalogParity enforces 1-to-1 parity between the live MCP tools/list
// and agent.DefaultToolCatalog() so newly added MCP tools can never drift from go_explain_harness.
func TestMCPServerToolCatalogParity(t *testing.T) {
	server := mcp.NewServerWithHandlers("/tmp", mcp.WorkflowHandlers{})
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}` + "\n")
	out := &bytes.Buffer{}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := server.ServeStdio(ctx, in, out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	var resp struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse tools/list response: %v", err)
	}

	liveTools := make(map[string]bool, len(resp.Result.Tools))
	for _, tool := range resp.Result.Tools {
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("MCP tool %q has empty description", tool.Name)
		}
		liveTools[tool.Name] = true
	}

	catalogTools := make(map[string]bool)
	for _, entry := range agent.DefaultToolCatalog() {
		catalogTools[entry.Name] = true
		if !liveTools[entry.Name] {
			t.Errorf("DefaultToolCatalog() lists %q, but it is NOT exposed in MCP tools/list", entry.Name)
		}
	}
	for name := range liveTools {
		if !catalogTools[name] {
			t.Errorf("MCP tools/list exposes %q, but it is MISSING from agent.DefaultToolCatalog() — add it so go_explain_harness stays in sync", name)
		}
	}
}

