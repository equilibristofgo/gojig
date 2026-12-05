package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Transaction manages file snapshots and Git integration to provide safe transactions and rollback.
type Transaction struct {
	workspaceDir string
	snapshots    map[string][]byte
	touchedFiles []string
	createdFiles []string
	isCommitted  bool
	isGitRepo    bool
	autoCommit   bool
}

// NewTransaction creates a new transaction tracker for the given workspace
func NewTransaction(workspaceDir string) *Transaction {
	t := &Transaction{
		workspaceDir: filepath.Clean(workspaceDir),
		snapshots:    make(map[string][]byte),
		autoCommit:   true,
	}

	// Detect if workspace is inside a git work tree
	cmd := exec.Command("git", "-C", t.workspaceDir, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	if err == nil && strings.TrimSpace(string(out)) == "true" {
		t.isGitRepo = true
	}

	return t
}

// SetAutoCommit enables or disables automatic conventional Git commits upon transaction completion
func (t *Transaction) SetAutoCommit(enabled bool) {
	t.autoCommit = enabled
}

// IsGitRepo returns whether the workspace is backed by Git
func (t *Transaction) IsGitRepo() bool {
	return t.isGitRepo
}

// Snapshot saves the current content of the specified files
func (t *Transaction) Snapshot(filePaths ...string) error {
	for _, fp := range filePaths {
		cleanPath := filepath.Clean(fp)
		if _, exists := t.snapshots[cleanPath]; exists {
			continue // Already snapshotted
		}

		content, err := os.ReadFile(cleanPath)
		if err != nil {
			if os.IsNotExist(err) {
				// Mark as non-existent originally (nil content)
				t.snapshots[cleanPath] = nil
				t.createdFiles = append(t.createdFiles, cleanPath)
				continue
			}
			return fmt.Errorf("failed to snapshot %s: %w", cleanPath, err)
		}
		t.snapshots[cleanPath] = content
		t.touchedFiles = append(t.touchedFiles, cleanPath)
	}
	return nil
}

// Rollback restores all snapshotted files to their original state and cleans up created files
func (t *Transaction) Rollback() error {
	if t.isCommitted {
		return nil
	}

	var rollbackErrors []string

	// 1. If Git is available, unstage any staged files touched by the agent
	if t.isGitRepo {
		var allPaths []string
		for fp := range t.snapshots {
			allPaths = append(allPaths, fp)
		}
		if len(allPaths) > 0 {
			cmd := exec.Command("git", append([]string{"-C", t.workspaceDir, "restore", "--staged", "--"}, allPaths...)...)
			_ = cmd.Run()
		}
	}

	// 2. In-memory restore of original file content & removal of created files
	for fp, content := range t.snapshots {
		if content == nil {
			// File didn't exist originally; remove it if created
			if err := os.Remove(fp); err != nil && !os.IsNotExist(err) {
				rollbackErrors = append(rollbackErrors, fmt.Sprintf("failed to remove %s: %v", fp, err))
			}
		} else {
			if err := os.WriteFile(fp, content, 0644); err != nil {
				rollbackErrors = append(rollbackErrors, fmt.Sprintf("failed to restore %s: %v", fp, err))
			}
		}
	}

	if len(rollbackErrors) > 0 {
		return fmt.Errorf("rollback errors: %v", rollbackErrors)
	}
	return nil
}

// Commit finalizes the transaction, preventing subsequent rollbacks
func (t *Transaction) Commit() {
	_ = t.CommitWithGoal("")
}

// CommitWithGoal finalizes the transaction and optionally creates an atomic conventional Git commit
func (t *Transaction) CommitWithGoal(goal string) error {
	if t.isCommitted {
		return nil
	}
	t.isCommitted = true

	if t.isGitRepo && t.autoCommit && goal != "" {
		var filesToStage []string
		for fp := range t.snapshots {
			if _, err := os.Stat(fp); err == nil {
				filesToStage = append(filesToStage, fp)
			}
		}

		if len(filesToStage) > 0 {
			// Stage only the files modified or created in this transaction
			addCmd := exec.Command("git", append([]string{"-C", t.workspaceDir, "add", "--"}, filesToStage...)...)
			if err := addCmd.Run(); err != nil {
				return fmt.Errorf("git add failed: %w", err)
			}

			// Check if any changes are staged
			diffCmd := exec.Command("git", "-C", t.workspaceDir, "diff", "--cached", "--quiet")
			if diffCmd.Run() != nil {
				// Exit code != 0 means there are staged differences
				summary := strings.TrimSpace(goal)
				if len(summary) > 72 {
					summary = summary[:69] + "..."
				}
				commitMsg := fmt.Sprintf("feat(agent): %s\n\nAutomated by go-clef-agent (Clef-Flash + gopls MCP + Qwen-Coder)", summary)
				commitCmd := exec.Command("git", "-C", t.workspaceDir, "commit", "-m", commitMsg)
				if out, err := commitCmd.CombinedOutput(); err != nil {
					return fmt.Errorf("git commit failed: %w (%s)", err, strings.TrimSpace(string(out)))
				}
				fmt.Printf("📦 [GIT COMMIT] Created atomic commit for goal: \"%s\"\n", summary)
			}
		}
	}

	t.snapshots = make(map[string][]byte)
	return nil
}
