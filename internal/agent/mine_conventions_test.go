package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMineConventions_TemporalAdoptionAndApply(t *testing.T) {
	tmpDir := t.TempDir()

	// Initialize a real Git repo with older legacy files and newer modern files
	runGit := func(env []string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = tmpDir
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit(nil, "init")
	runGit(nil, "config", "user.name", "Test")
	runGit(nil, "config", "user.email", "test@example.com")

	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/legacy\n\ngo 1.24\n"), 0o644)

	// Older commit (2022): uses interface{}, http.NewRequest, fmt.Errorf("%v", err), log.Printf
	legacyCode := `package legacy

import (
	"fmt"
	"log"
	"net/http"
)

func OldFetch(url string, meta interface{}) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		log.Printf("failed: %v", err)
		return fmt.Errorf("request failed: %v", err)
	}
	_ = req
	_ = meta
	return nil
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "old.go"), []byte(legacyCode), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit([]string{"GIT_AUTHOR_DATE=2022-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2022-01-01T00:00:00Z"}, "add", ".")
	runGit([]string{"GIT_AUTHOR_DATE=2022-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2022-01-01T00:00:00Z"}, "commit", "-m", "initial legacy code")

	// Newer commit (2025): uses any, http.NewRequestWithContext, fmt.Errorf("%w", err), log/slog
	modernCode := `package legacy

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
)

func NewFetch(ctx context.Context, url string, meta any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		slog.Error("request failed", "err", err)
		return fmt.Errorf("request failed: %w", err)
	}
	_ = req
	_ = meta
	return nil
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "modern.go"), []byte(modernCode), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit([]string{"GIT_AUTHOR_DATE=2025-06-01T00:00:00Z", "GIT_COMMITTER_DATE=2025-06-01T00:00:00Z"}, "add", ".")
	runGit([]string{"GIT_AUTHOR_DATE=2025-06-01T00:00:00Z", "GIT_COMMITTER_DATE=2025-06-01T00:00:00Z"}, "commit", "-m", "modernize fetch")

	report, err := MineConventions(context.Background(), tmpDir)
	if err != nil {
		t.Fatalf("MineConventions failed: %v", err)
	}
	if !report.GitHistoryUsed {
		t.Fatalf("expected GitHistoryUsed=true")
	}
	if report.FilesScanned != 2 {
		t.Fatalf("expected 2 files scanned, got %d", report.FilesScanned)
	}

	found := map[string]ConventionProposal{}
	for _, p := range report.Proposals {
		found[p.ID] = p
	}

	for _, id := range []string{"any_vs_interface", "error_wrapping", "http_request_context", "structured_logging"} {
		p, ok := found[id]
		if !ok {
			t.Fatalf("expected proposal %q, got %+v", id, report.Proposals)
		}
		if p.Trend != "adopting_modern" {
			t.Errorf("proposal %q trend = %q, want adopting_modern (older=%.2f, recent=%.2f)", id, p.Trend, p.OlderModernRatio, p.RecentModernRatio)
		}
		if p.CanonicalExample != "modern.go" {
			t.Errorf("proposal %q canonical example = %q, want modern.go", id, p.CanonicalExample)
		}
	}

	// Apply only one approved proposal (human decides!)
	summary, err := ApplyConventionProposals(context.Background(), tmpDir, report, []string{"any_vs_interface"}, false)
	if err != nil {
		t.Fatalf("ApplyConventionProposals failed: %v", err)
	}
	if !strings.Contains(summary, "any_vs_interface") {
		t.Fatalf("unexpected apply summary: %s", summary)
	}
	minedRules, err := os.ReadFile(filepath.Join(tmpDir, ".clef", "mined_conventions.go"))
	if err != nil {
		t.Fatalf("expected .clef/mined_conventions.go: %v", err)
	}
	if !strings.Contains(string(minedRules), "preferAnyOverEmptyInterface") || !strings.Contains(string(minedRules), "Canonical example: modern.go") {
		t.Fatalf("unexpected mined rules:\n%s", string(minedRules))
	}
}
