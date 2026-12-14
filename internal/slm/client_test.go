package slm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewQwenCoderClientDefaults(t *testing.T) {
	c := NewQwenCoderClient("", "")
	if c.endpoint != "http://localhost:8081/v1/chat/completions" {
		t.Fatalf("unexpected default endpoint: %q", c.endpoint)
	}
	if c.model != "qwen3.5:9b" {
		t.Fatalf("unexpected default model: %q", c.model)
	}
}

func TestGenerateCodeSuccessAndThinkingFlag(t *testing.T) {
	t.Setenv("SLM_MAX_TOKENS", "2048")
	t.Setenv("SLM_ENABLE_THINKING", "0")

	var gotReq ChatCompletionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("failed decoding request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"```go\\npackage foo\\n```\"}}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"total_tokens\":120}}"))
	}))
	defer srv.Close()

	c := NewQwenCoderClient(srv.URL, "qwen3.5:9b")
	code, err := c.GenerateCode("sys", "user")
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}
	if gotReq.MaxTokens != 2048 {
		t.Fatalf("expected max_tokens=2048, got %d", gotReq.MaxTokens)
	}
	if gotReq.ChatTemplateKwargs == nil || gotReq.ChatTemplateKwargs["enable_thinking"] != false {
		t.Fatalf("expected enable_thinking=false, got %+v", gotReq.ChatTemplateKwargs)
	}
	if code == "" {
		t.Fatal("expected non-empty generated code")
	}
}

func TestGenerateCodeEmptyChoicesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices": []}`))
	}))
	defer srv.Close()

	c := NewQwenCoderClient(srv.URL, "qwen3.5:9b")
	if _, err := c.GenerateCode("sys", "user"); err == nil {
		t.Fatal("expected error for empty choices")
	}
}
