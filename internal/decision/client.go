package decision

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/equilibristofgo/gojig/internal/metrics"
)

type Question struct {
	Type         string                 `json:"type"` // "choice", "noul", "score"
	Instructions string                 `json:"instructions"`
	Criteria     map[string]interface{} `json:"criteria,omitempty"`
}

type SystemOneRequest struct {
	State     string              `json:"state"`
	Questions map[string]Question `json:"questions"`
}

type QuestionResult struct {
	Type          string             `json:"type"`
	Answer        string             `json:"answer,omitempty"`
	Choice        string             `json:"choice,omitempty"`
	Confidence    float64            `json:"confidence,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Score         float64            `json:"score,omitempty"`
}

type SystemOneResponse struct {
	Answers map[string]QuestionResult `json:"answers"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// ClefClient talks either to the /v1/systemone endpoint (Clef-Flash) or to an
// OpenAI-compatible /chat/completions endpoint (e.g. Qwen-Coder 14B) when Clef
// is disabled to save VRAM.
type ClefClient struct {
	endpoint   string
	model      string
	httpClient *http.Client
}

func NewClefClient(endpoint string) *ClefClient {
	if endpoint == "" {
		endpoint = "http://localhost:8080/v1/systemone"
	}
	return &ClefClient{
		endpoint: endpoint,
		model:    "qwen2.5-coder:7b",
		httpClient: &http.Client{
			Timeout: 45 * time.Second,
		},
	}
}

// NewOpenAIDecisionClient routes multiple-choice decisions to an OpenAI-compatible
// /chat/completions endpoint (e.g. Qwen 2.5 Coder 14B on OVMS) instead of Clef-Flash.
func NewOpenAIDecisionClient(endpoint, model string) *ClefClient {
	if endpoint == "" {
		endpoint = "http://localhost:8000/v3/chat/completions"
	}
	if model == "" {
		model = "qwen2.5-coder:7b"
	}
	return &ClefClient{
		endpoint: endpoint,
		model:    model,
		httpClient: &http.Client{
			Timeout: 45 * time.Second,
		},
	}
}

// DecideChoice picks the best option from a list of criteria using Clef or Qwen.
func (c *ClefClient) DecideChoice(state, instructions string, options []string) (string, map[string]float64, error) {
	if len(options) == 0 {
		return "", nil, fmt.Errorf("no options provided for decision")
	}
	if strings.Contains(c.endpoint, "/chat/completions") {
		return c.decideViaOpenAI(state, instructions, options)
	}
	start := time.Now()
	criteria := make(map[string]interface{})
	for _, opt := range options {
		criteria[opt] = nil
	}

	// Guard against llama.cpp physical batch size (512 tokens) overflow on verbose diagnostics.
	const maxStateChars = 900
	if len(state) > maxStateChars {
		state = state[:maxStateChars] + "\n... [truncated]"
	}

	reqBody := SystemOneRequest{
		State: state,
		Questions: map[string]Question{
			"choice": {
				Type:         "choice",
				Instructions: instructions,
				Criteria:     criteria,
			},
		},
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", nil, err
	}

	resp, err := c.httpClient.Post(c.endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		return "", nil, fmt.Errorf("decision server request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", nil, fmt.Errorf("decision server error (%d): %s", resp.StatusCode, string(body))
	}

	var res SystemOneResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", nil, fmt.Errorf("failed to decode decision response: %w", err)
	}

	metrics.DefaultTracker.Record("clef", "decision", res.Usage.InputTokens, res.Usage.OutputTokens, time.Since(start))

	qRes, exists := res.Answers["choice"]
	if !exists {
		return "", nil, fmt.Errorf("no 'choice' answer returned in response")
	}

	if qRes.Choice != "" {
		return qRes.Choice, qRes.Probabilities, nil
	}
	if qRes.Answer != "" {
		return qRes.Answer, qRes.Probabilities, nil
	}

	// Otherwise, find option with highest probability
	bestOpt := ""
	bestProb := -1.0
	for opt, prob := range qRes.Probabilities {
		if prob > bestProb {
			bestProb = prob
			bestOpt = opt
		}
	}

	return bestOpt, qRes.Probabilities, nil
}

func (c *ClefClient) decideViaOpenAI(state, instructions string, options []string) (string, map[string]float64, error) {
	start := time.Now()

	const maxStateChars = 2400
	if len(state) > maxStateChars {
		state = state[:maxStateChars] + "\n... [truncated]"
	}

	userPrompt := fmt.Sprintf(
		"Context:\n%s\n\nQuestion: %s\n\nAllowed options (reply with EXACTLY ONE option string and nothing else):\n- %s",
		state,
		instructions,
		strings.Join(options, "\n- "),
	)

	reqBody := map[string]interface{}{
		"model":       c.model,
		"temperature": 0.0,
		"max_tokens":  32,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "You are a strict multiple-choice classifier. Output ONLY the exact text of the single best option from the allowed list. No punctuation, no markdown, no explanation.",
			},
			{
				"role":    "user",
				"content": userPrompt,
			},
		},
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", nil, err
	}

	resp, err := c.httpClient.Post(c.endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		return "", nil, fmt.Errorf("openai decision request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", nil, fmt.Errorf("openai decision error (%d): %s", resp.StatusCode, string(body))
	}

	var chatRes struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&chatRes); err != nil {
		return "", nil, fmt.Errorf("failed to decode openai decision response: %w", err)
	}

	metrics.DefaultTracker.Record("qwen-decision", "decision", chatRes.Usage.PromptTokens, chatRes.Usage.CompletionTokens, time.Since(start))

	rawAnswer := ""
	if len(chatRes.Choices) > 0 {
		rawAnswer = strings.TrimSpace(chatRes.Choices[0].Message.Content)
	}
	chosen := matchOption(rawAnswer, options)
	return chosen, map[string]float64{chosen: 1.0}, nil
}

func matchOption(raw string, options []string) string {
	cleaned := strings.Trim(strings.TrimSpace(raw), "`\"' \n\r\t-•*")
	// 1. Exact match
	for _, opt := range options {
		if cleaned == opt {
			return opt
		}
	}
	// 2. Case-insensitive exact match
	lower := strings.ToLower(cleaned)
	for _, opt := range options {
		if lower == strings.ToLower(opt) {
			return opt
		}
	}
	// 3. Substring match (prefer longest matching option to avoid partial prefix hits)
	best := ""
	for _, opt := range options {
		if strings.Contains(lower, strings.ToLower(opt)) && len(opt) > len(best) {
			best = opt
		}
	}
	if best != "" {
		return best
	}
	return options[0]
}
