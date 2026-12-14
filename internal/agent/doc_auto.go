package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// AutoDocOptions controls batch living-docs generation via a local SLM endpoint.
type AutoDocOptions struct {
	Endpoint   string // OpenAI-compatible chat/completions URL (defaults to SLM_ENDPOINT or http://localhost:8081/v1/chat/completions)
	Model      string // Model name (defaults to SLM_MODEL or qwen3.5:9b)
	OutDir     string // Antora docs output dir relative to workspace (default: "docs")
	ModuleName string // Antora module name (default: "ROOT")
	MaxSlices  int    // Safety cap (0 = no cap, defaults to 200)
}

// AutoDocSummary summarizes an automated living-docs run.
type AutoDocSummary struct {
	TotalSlices     int
	DocumentedCount int
	RenderedFiles   []string
	Elapsed         time.Duration
}

var backtickSymbolRe = regexp.MustCompile("`([^`]+)`")

// AutoDocumentWorkspace iterates through all missing/stale package slices in workspaceDir,
// queries the configured local SLM with grammar-constrained JSON output, validates/commits
// each slice (auto-stripping unknown backticked symbols if the dead-symbol check flags them),
// and renders the Antora AsciiDoc module once complete.
func AutoDocumentWorkspace(workspaceDir string, opts AutoDocOptions) (*AutoDocSummary, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = strings.TrimSpace(os.Getenv("SLM_ENDPOINT"))
	}
	if endpoint == "" {
		endpoint = "http://localhost:8081/v1/chat/completions"
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = strings.TrimSpace(os.Getenv("SLM_MODEL"))
	}
	if model == "" {
		model = "qwen3.5:9b"
	}
	if opts.OutDir == "" {
		opts.OutDir = "docs"
	}
	if opts.ModuleName == "" {
		opts.ModuleName = "ROOT"
	}
	maxSlices := opts.MaxSlices
	if maxSlices <= 0 {
		maxSlices = 200
	}

	client := &http.Client{Timeout: 120 * time.Second}
	start := time.Now()
	summary := &AutoDocSummary{}

	for i := 0; i < maxSlices; i++ {
		next, err := NextDocSlice(workspaceDir)
		if err != nil {
			return summary, fmt.Errorf("doc-next failed: %w", err)
		}
		summary.TotalSlices = next.TotalSlices
		if next.Status != "interview_ready" || next.Slice == nil {
			break
		}

		sl := next.Slice
		allowed := make(map[string]bool, len(sl.ExportedSymbols))
		allowedList := make([]string, 0, len(sl.ExportedSymbols))
		for _, sym := range sl.ExportedSymbols {
			allowed[sym.Name] = true
			if len(allowedList) < 40 {
				allowedList = append(allowedList, sym.Name)
			}
		}

		ans, err := querySLMForDocSlice(client, endpoint, model, sl, allowedList)
		if err != nil {
			return summary, fmt.Errorf("SLM doc generation failed for %s: %w", sl.SliceID, err)
		}

		if _, commitErr := CommitDocSlice(workspaceDir, ans, false); commitErr != nil {
			// Auto-heal dead-symbol errors by stripping backticks around non-exported terms
			ans = stripUnknownBackticks(ans, allowed)
			if _, retryErr := CommitDocSlice(workspaceDir, ans, false); retryErr != nil {
				return summary, fmt.Errorf("doc-commit failed for %s: %w", sl.SliceID, retryErr)
			}
		}

		summary.DocumentedCount++
		fmt.Printf("📚 [DOC-AUTO %d/%d] %s documented (%.1fs)\n", summary.DocumentedCount, next.TotalSlices, sl.SliceID, time.Since(start).Seconds())
	}

	written, err := RenderAntoraDocsWithOptions(workspaceDir, AntoraRenderOptions{
		OutDir:     opts.OutDir,
		ModuleName: opts.ModuleName,
	})
	if err != nil {
		return summary, fmt.Errorf("Antora render failed: %w", err)
	}
	summary.RenderedFiles = written
	summary.Elapsed = time.Since(start)
	return summary, nil
}

func querySLMForDocSlice(client *http.Client, endpoint, model string, sl *DocSlice, allowedList []string) (DocAnswer, error) {
	qJSON, _ := json.MarshalIndent(sl.Questions, "", "  ")
	var answerKeys []string
	for _, q := range sl.Questions {
		answerKeys = append(answerKeys, fmt.Sprintf("%q: \"concise technical answer\"", q.ID))
	}
	skeleton := sl.CodeSkeleton
	if len(skeleton) > 3000 {
		skeleton = skeleton[:3000]
	}

	userPrompt := fmt.Sprintf(`Document Go package %q (slice_id: %s).
Files: %s
Allowed exported symbols for backticks: %s
Code skeleton:
`+"```go\n%s\n```"+`
Questions to answer (ONLY put backticks around exact names from Allowed exported symbols; write all other terms in plain text without backticks):
%s

Return ONLY valid JSON with:
{
  "summary": "1-2 concise sentences summarizing what this package does.",
  "answers": {%s},
  "usage_example": ""
}`, sl.RelDir, sl.SliceID, strings.Join(sl.Files, ", "), strings.Join(allowedList, ", "), skeleton, string(qJSON), strings.Join(answerKeys, ", "))

	reqPayload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "You are a concise Go technical documentation generator. Output ONLY valid JSON matching the requested schema. Never backtick symbols not in the allowed exported symbols list."},
			{"role": "user", "content": userPrompt},
		},
		"max_tokens":      700,
		"temperature":     0.1,
		"response_format": map[string]string{"type": "json_object"},
		"chat_template_kwargs": map[string]any{
			"enable_thinking": false,
		},
	}

	bodyBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return DocAnswer{}, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return DocAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return DocAnswer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return DocAnswer{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return DocAnswer{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var chatResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &chatResp); err != nil || len(chatResp.Choices) == 0 {
		return DocAnswer{}, fmt.Errorf("invalid SLM response: %w", err)
	}

	var parsed struct {
		Summary      string            `json:"summary"`
		Answers      map[string]string `json:"answers"`
		UsageExample string            `json:"usage_example"`
	}
	_ = json.Unmarshal([]byte(strings.TrimSpace(chatResp.Choices[0].Message.Content)), &parsed)

	if parsed.Answers == nil {
		parsed.Answers = make(map[string]string)
	}
	for _, q := range sl.Questions {
		if strings.TrimSpace(parsed.Answers[q.ID]) == "" {
			parsed.Answers[q.ID] = fmt.Sprintf("Package %s (%s) implements %s.", sl.PackageName, sl.RelDir, strings.Join(sl.Files, ", "))
		}
	}
	if strings.TrimSpace(parsed.Summary) == "" {
		parsed.Summary = fmt.Sprintf("Package %s (%s).", sl.PackageName, sl.RelDir)
	}

	return DocAnswer{
		SliceID:      sl.SliceID,
		ASTHash:      sl.ASTHash,
		Summary:      parsed.Summary,
		Answers:      parsed.Answers,
		UsageExample: "",
	}, nil
}

func stripUnknownBackticks(ans DocAnswer, allowed map[string]bool) DocAnswer {
	clean := func(s string) string {
		return backtickSymbolRe.ReplaceAllStringFunc(s, func(match string) string {
			inner := strings.Trim(match, "`")
			if allowed[inner] {
				return match
			}
			return inner
		})
	}
	ans.Summary = clean(ans.Summary)
	for k, v := range ans.Answers {
		ans.Answers[k] = clean(v)
	}
	return ans
}

// filterLintReportForFiles keeps only lint lines referencing files in filesToCheck.
// If filesToCheck is empty, returns report unchanged.
func filterLintReportForFiles(report string, filesToCheck []string) string {
	if len(filesToCheck) == 0 || strings.TrimSpace(report) == "" {
		return report
	}
	allowedBase := make(map[string]bool, len(filesToCheck))
	allowedClean := make(map[string]bool, len(filesToCheck))
	for _, f := range filesToCheck {
		allowedBase[filepath.Base(f)] = true
		allowedClean[filepath.Clean(f)] = true
	}

	var kept []string
	for _, line := range strings.Split(report, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		matched := false
		for clean := range allowedClean {
			if strings.Contains(trimmed, clean) {
				matched = true
				break
			}
		}
		if !matched {
			for base := range allowedBase {
				if strings.Contains(trimmed, base+":") {
					matched = true
					break
				}
			}
		}
		if matched {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}
