package agent_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/equilibristofgo/gojig/internal/agent"
)

func setupTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\nOutput: %s", args, err, string(out))
		}
	}

	run("init")
	run("config", "user.name", "Test Agent")
	run("config", "user.email", "agent@test.local")

	initFile := filepath.Join(dir, "service.go")
	if err := os.WriteFile(initFile, []byte("package main\n\nfunc Run() {}\n"), 0644); err != nil {
		t.Fatalf("failed to write initFile: %v", err)
	}

	run("add", ".")
	run("commit", "-m", "chore: initial commit")

	return dir
}

func TestGitTransactionCommit(t *testing.T) {
	dir := setupTempGitRepo(t)
	tx := agent.NewTransaction(dir)

	if !tx.IsGitRepo() {
		t.Fatalf("expected transaction to recognize temp git repo")
	}

	serviceFile := filepath.Join(dir, "service.go")
	if err := tx.Snapshot(serviceFile); err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	// Modify file
	updatedContent := "package main\n\nfunc Run() { println(\"updated\") }\n"
	if err := os.WriteFile(serviceFile, []byte(updatedContent), 0644); err != nil {
		t.Fatalf("failed to update service.go: %v", err)
	}

	goal := "Add logging to service Run function"
	if err := tx.CommitWithGoal(goal); err != nil {
		t.Fatalf("CommitWithGoal failed: %v", err)
	}

	// Verify git commit was created with conventional message
	cmd := exec.Command("git", "-C", dir, "log", "-n", "1", "--pretty=format:%B")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log failed: %v", err)
	}

	logMsg := string(out)
	if !strings.Contains(logMsg, "feat(agent): "+goal) {
		t.Errorf("expected commit message to start with 'feat(agent): %s', got:\n%s", goal, logMsg)
	}
}

func TestGitTransactionRollback(t *testing.T) {
	dir := setupTempGitRepo(t)
	tx := agent.NewTransaction(dir)

	serviceFile := filepath.Join(dir, "service.go")
	originalContent, _ := os.ReadFile(serviceFile)

	if err := tx.Snapshot(serviceFile); err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	// Also simulate creating a new file
	newFile := filepath.Join(dir, "extra.go")
	if err := tx.Snapshot(newFile); err != nil {
		t.Fatalf("Snapshot newFile failed: %v", err)
	}

	// Corrupt existing file & write new file
	_ = os.WriteFile(serviceFile, []byte("broken code"), 0644)
	_ = os.WriteFile(newFile, []byte("unwanted file"), 0644)

	// Trigger Rollback
	if err := tx.Rollback(); err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}

	// Verify original file is restored
	restored, err := os.ReadFile(serviceFile)
	if err != nil {
		t.Fatalf("failed to read restored file: %v", err)
	}
	if string(restored) != string(originalContent) {
		t.Errorf("expected restored content '%s', got '%s'", string(originalContent), string(restored))
	}

	// Verify new file was removed
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Errorf("expected extra.go to be deleted on rollback, but it still exists")
	}

	// Verify git status is clean
	cmd := exec.Command("git", "-C", dir, "status", "--porcelain")
	statusOut, _ := cmd.Output()
	if strings.TrimSpace(string(statusOut)) != "" {
		t.Errorf("expected git status to be clean after rollback, got:\n%s", string(statusOut))
	}
}
