package slm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/equilibristofgo/gojig/internal/metrics"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatCompletionRequest struct {
	Model              string         `json:"model"`
	Messages           []ChatMessage  `json:"messages"`
	Temperature        float64        `json:"temperature"`
	MaxTokens          int            `json:"max_tokens"`
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

type ChatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

// QwenCoderClient talks to OVMS or OpenAI-compatible endpoint
type QwenCoderClient struct {
	endpoint   string
	model      string
	httpClient *http.Client
}

func NewQwenCoderClient(endpoint, model string) *QwenCoderClient {
	if endpoint == "" {
		endpoint = "http://localhost:8081/v1/chat/completions"
	}
	if model == "" {
		model = "qwen3.5:9b"
	}
	return &QwenCoderClient{
		endpoint: endpoint,
		model:    model,
		httpClient: &http.Client{
			Timeout: 240 * time.Second,
		},
	}
}

// GenerateCode sends a prompt to Qwen Coder and returns the generated code
func (q *QwenCoderClient) GenerateCode(systemPrompt, userPrompt string) (string, error) {
	start := time.Now()
	maxTokens := 4096
	if rawMax := strings.TrimSpace(os.Getenv("SLM_MAX_TOKENS")); rawMax != "" {
		var parsed int
		if _, err := fmt.Sscanf(rawMax, "%d", &parsed); err == nil && parsed > 0 {
			maxTokens = parsed
		}
	}
	reqBody := ChatCompletionRequest{
		Model: q.model,
		Messages: []ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0.1,
		MaxTokens:   maxTokens,
	}
	// Disable thinking by default for fast deterministic code patching unless SLM_ENABLE_THINKING=1.
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("SLM_ENABLE_THINKING"))); v != "1" && v != "true" && v != "yes" {
		reqBody.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	var resp *http.Response
	maxAttempts := 4
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		resp, err = q.httpClient.Post(q.endpoint, "application/json", bytes.NewReader(payload))
		if err == nil && resp.StatusCode == http.StatusOK {
			break
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
		if attempt < maxAttempts {
			time.Sleep(time.Duration(attempt*2) * time.Second)
		}
	}

	if err != nil {
		return "", fmt.Errorf("SLM request failed after %d attempts: %w", maxAttempts, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("SLM error (%d): %s", resp.StatusCode, string(body))
	}

	var res ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", fmt.Errorf("failed to decode SLM response: %w", err)
	}

	if res.Usage.TotalTokens > 0 {
		metrics.DefaultTracker.Record("qwen", "generate", res.Usage.PromptTokens, res.Usage.CompletionTokens, time.Since(start))
	}

	if len(res.Choices) == 0 {
		return "", fmt.Errorf("no completion returned by SLM")
	}

	content := res.Choices[0].Message.Content
	// Clean markdown code blocks if the model wrapped it in ```go ... ```
	content = stripCodeFences(content)

	return content, nil
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```go") {
		s = strings.TrimPrefix(s, "```go")
	} else if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
	}
	if strings.HasSuffix(s, "```") {
		s = strings.TrimSuffix(s, "```")
	}
	return strings.TrimSpace(s)
}
