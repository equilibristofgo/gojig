package embeddings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Client talks to an OpenAI-compatible /v1/embeddings or /v3/embeddings endpoint
// (e.g. OpenVINO Model Server, LiteLLM or llama.cpp).
type Client struct {
	endpoint   string
	modelName  string
	httpClient *http.Client
}

func NewClient(endpoint, modelName string) *Client {
	if endpoint == "" {
		endpoint = "http://localhost:8005/v3/embeddings"
	}
	if modelName == "" {
		modelName = "embeddings"
	}
	return &Client{
		endpoint:  endpoint,
		modelName: modelName,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

type embeddingRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embeddingResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// EmbedStrings requests vector embeddings for a batch of strings.
func (c *Client) EmbedStrings(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	reqBody := embeddingRequest{
		Model: c.modelName,
		Input: texts,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings server request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embeddings server returned HTTP %d", resp.StatusCode)
	}

	var res embeddingResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("failed to decode embeddings response: %w", err)
	}

	if res.Error != nil && res.Error.Message != "" {
		return nil, fmt.Errorf("embeddings error: %s", res.Error.Message)
	}

	if len(res.Data) != len(texts) {
		return nil, fmt.Errorf("expected %d embeddings, received %d", len(texts), len(res.Data))
	}

	results := make([][]float32, len(texts))
	for _, d := range res.Data {
		if d.Index < len(results) {
			results[d.Index] = d.Embedding
		}
	}

	return results, nil
}

// IsAvailable checks if the embeddings endpoint responds healthily.
func (c *Client) IsAvailable(ctx context.Context) bool {
	ctxWithTimeout, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()

	_, err := c.EmbedStrings(ctxWithTimeout, []string{"healthcheck"})
	return err == nil
}

