package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestDynamicMCPPhasesReduceSchemaFootprint(t *testing.T) {
	srv := NewServerWithHandlers("/tmp", WorkflowHandlers{})
	var notifBuf bytes.Buffer
	srv.out = &notifBuf

	// 1. Default "all" phase exposes full toolset (21 tools)
	respAll := srv.handleRequest(context.Background(), RPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/list",
	})
	allBytes, _ := json.Marshal(respAll.Result)
	allMap := respAll.Result.(map[string]interface{})
	allTools := allMap["tools"].([]map[string]interface{})
	if len(allTools) < 20 {
		t.Fatalf("expected >= 20 tools in 'all' phase, got %d", len(allTools))
	}

	// 2. Switching to "build" via go_set_phase emits notifications/tools/list_changed and cuts schema bytes by >65%
	setResp := srv.handleRequest(context.Background(), RPCRequest{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name":      "go_set_phase",
			"arguments": map[string]interface{}{"phase": "build"},
		},
	})
	if setResp == nil || setResp.Error != nil {
		t.Fatalf("go_set_phase failed: %+v", setResp)
	}
	if !strings.Contains(notifBuf.String(), `"notifications/tools/list_changed"`) {
		t.Fatalf("expected notifications/tools/list_changed, got: %s", notifBuf.String())
	}

	respBuild := srv.handleRequest(context.Background(), RPCRequest{
		JSONRPC: "2.0",
		ID:      3,
		Method:  "tools/list",
	})
	buildBytes, _ := json.Marshal(respBuild.Result)
	buildTools := respBuild.Result.(map[string]interface{})["tools"].([]map[string]interface{})
	if len(buildTools) != 7 {
		t.Fatalf("expected 7 compact tools in 'build' phase, got %d", len(buildTools))
	}
	reductionPct := 100.0 * (1.0 - float64(len(buildBytes))/float64(len(allBytes)))
	if reductionPct < 60.0 {
		t.Fatalf("expected >60%% schema byte reduction in build phase, got %.1f%% (%d -> %d bytes)", reductionPct, len(allBytes), len(buildBytes))
	}
	t.Logf("Schema reduction (all -> build): %d tools (%d bytes) -> %d tools (%d bytes) = %.1f%% saved",
		len(allTools), len(allBytes), len(buildTools), len(buildBytes), reductionPct)

	// 3. Natural-language go_guide automatically infers and activates "design" and "delivery"
	guideResp := srv.handleRequest(context.Background(), RPCRequest{
		JSONRPC: "2.0",
		ID:      4,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name":      "go_guide",
			"arguments": map[string]interface{}{"intent": "quiero diseñar una saga con openapi y mqtt"},
		},
	})
	if srv.ActivePhase() != "design" {
		t.Fatalf("expected go_guide to activate 'design', got %q", srv.ActivePhase())
	}
	guideText := guideResp.Result.(map[string]interface{})["content"].([]map[string]string)[0]["text"]
	if !strings.Contains(guideText, "NEXT_STEP:") {
		t.Fatalf("expected HATEOAS NEXT_STEP directive in go_guide output: %s", guideText)
	}

	// Regression: "proyecto" must NOT match "pr" and route to delivery
	srv.handleRequest(context.Background(), RPCRequest{
		JSONRPC: "2.0",
		ID:      40,
		Method:  "tools/call",
		Params: map[string]interface{}{
			"name":      "go_guide",
			"arguments": map[string]interface{}{"intent": "verificar stubs, errores silenciados y tests en este proyecto"},
		},
	})
	if srv.ActivePhase() != "build" {
		t.Fatalf("expected 'proyecto' intent to activate 'build', got %q", srv.ActivePhase())
	}

	// 4. prompts/list and prompts/get return phase slash prompts
	plist := srv.handleRequest(context.Background(), RPCRequest{JSONRPC: "2.0", ID: 5, Method: "prompts/list"})
	prompts := plist.Result.(map[string]interface{})["prompts"].([]map[string]interface{})
	if len(prompts) != 4 {
		t.Fatalf("expected 4 MCP prompts, got %d", len(prompts))
	}
	pget := srv.handleRequest(context.Background(), RPCRequest{
		JSONRPC: "2.0", ID: 6, Method: "prompts/get",
		Params: map[string]interface{}{"name": "gojig_harden"},
	})
	if pget.Error != nil {
		t.Fatalf("prompts/get failed: %+v", pget.Error)
	}
}
