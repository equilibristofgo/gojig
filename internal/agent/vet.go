package agent

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// RunGoVet executes 'go vet ./...' in the target directory to catch semantic and concurrency bugs
// that compile cleanly (such as copylocks, lostcancel, atomic mistakes, unreachable code, printf).
func RunGoVet(ctx context.Context, targetDir string) (bool, string) {
	cmdCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "go", "vet", "./...")
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))

	if err == nil && output == "" {
		return true, ""
	}

	// Filter out package header comments (# pkg/path) if there are actual file:line diagnostics
	var diagLines []string
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		diagLines = append(diagLines, line)
	}

	return false, strings.Join(diagLines, "\n")
}

