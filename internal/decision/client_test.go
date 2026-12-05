package decision

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDecideChoiceViaOpenAI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body["model"] != "qwen2.5-coder:7b" {
			t.Fatalf("unexpected model: %v", body["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"content": "`modify_existing`"}},
			},
			"usage": map[string]int{
				"prompt_tokens":     42,
				"completion_tokens": 3,
			},
		})
	}))
	defer srv.Close()

	client := NewOpenAIDecisionClient(srv.URL+"/v3/chat/completions", "qwen2.5-coder:7b")
	choice, probs, err := client.DecideChoice(
		"Goal: Add NewJetDuck to duck.go",
		"Does this goal ask to create a new file, modify existing code, or rename a symbol?",
		[]string{"create_new", "modify_existing", "refactor_rename"},
	)
	if err != nil {
		t.Fatalf("DecideChoice failed: %v", err)
	}
	if choice != "modify_existing" {
		t.Fatalf("expected modify_existing, got %q", choice)
	}
	if probs["modify_existing"] != 1.0 {
		t.Fatalf("expected prob 1.0, got %+v", probs)
	}
}
