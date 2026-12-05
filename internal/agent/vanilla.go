package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/equilibristofgo/gojig/internal/metrics"
	"github.com/equilibristofgo/gojig/internal/slm"
)

// RunVanillaBaseline executes the goal by reading all .go files in target directory,
// sending a massive monolithic prompt directly to Qwen-Coder without LSP, without Clef, and without Delve.
func RunVanillaBaseline(ctx context.Context, slmClient *slm.QwenCoderClient, workspaceDir, goal string) error {
	start := time.Now()
	fmt.Printf("\n🧪 [VANILLA BASELINE] Running raw direct LLM generation without Neuro-Symbolic assistance...\n")
	fmt.Printf("🎯 Goal: %s\n", goal)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Goal: %s\n\nExisting files in the project:\n\n", goal))

	fileNames := make([]string, 0)
	_ = filepath.Walk(workspaceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if base == ".git" || base == "vendor" || base == "bin" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(info.Name(), ".go") {
			content, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			rel, relErr := filepath.Rel(workspaceDir, path)
			if relErr != nil {
				rel = info.Name()
			}
			fileNames = append(fileNames, rel)
			sb.WriteString(fmt.Sprintf("--- File: %s ---\n%s\n\n", rel, string(content)))
		}
		return nil
	})

	sb.WriteString("Modify the code to implement the goal completely, including updating any tests.\n")
	sb.WriteString("Provide the complete new content for each modified file formatted as:\n")
	sb.WriteString("=== FILE: filename.go ===\n<code here>\n")

	systemPrompt := "You are a software engineer assistant. Update all necessary Go files to fulfill the user request."
	prompt := sb.String()

	fmt.Printf("📦 [PROMPT STATS] Sending %d characters (~%d words) of raw monolithic code to Qwen-Coder...\n",
		len(prompt), len(strings.Fields(prompt)))

	resp, err := slmClient.GenerateCode(systemPrompt, prompt)
	if err != nil {
		return fmt.Errorf("vanilla LLM call failed: %w", err)
	}

	fmt.Printf("✅ [VANILLA BASELINE] Received %d characters of output in %v\n", len(resp), time.Since(start).Round(10*time.Millisecond))
	_ = metrics.DefaultTracker
	return nil
}

