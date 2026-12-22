package debug

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCaptureTestSnapshotLive(t *testing.T) {
	if _, err := exec.LookPath("dlv"); err != nil {
		t.Skip("dlv not installed in PATH")
	}
	targetDir, err := filepath.Abs("../../sandboxes/01_task_service")
	if err != nil {
		t.Fatalf("failed to get abs path: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	session := OneShotSession{
		TargetDir: targetDir,
		TestName:  "TestCreateTaskEmptyTitle",
		File:      "service.go",
		Line:      42, // if title == ""
	}

	snapshot, err := CaptureTestSnapshot(ctx, session)
	if err != nil {
		t.Fatalf("CaptureTestSnapshot failed: %v", err)
	}

	if snapshot.Error != "" {
		t.Fatalf("snapshot returned error: %s", snapshot.Error)
	}

	t.Logf("✓ Captured Snapshot at %s:%d (%s)", snapshot.File, snapshot.Line, snapshot.Function)
	formatted := snapshot.FormatSnapshotPrompt()
	t.Logf("Formatted prompt:\n%s", formatted)

	// Verify we got arguments
	foundTitle := false
	for _, arg := range snapshot.Arguments {
		if arg.Name == "title" {
			foundTitle = true
			if arg.Value != `""` {
				t.Errorf("expected title to be empty string, got %s", arg.Value)
			}
		}
	}

	if !foundTitle {
		t.Errorf("expected argument 'title' to be captured in snapshot")
	}
}

