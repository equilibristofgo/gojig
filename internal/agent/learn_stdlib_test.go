package agent

import (
	"strings"
	"testing"
)

func TestLearnStdlibGracefulShutdown(t *testing.T) {
	out, err := LearnStdlib("net/http", "Server.Shutdown", 2)
	if err != nil {
		t.Fatalf("LearnStdlib failed: %v", err)
	}
	if !strings.Contains(out, "```mermaid") {
		t.Fatalf("expected mermaid diagram in output, got:\n%s", out)
	}
	if !strings.Contains(out, "vscode://file") {
		t.Fatalf("expected clickable vscode://file links in output, got:\n%s", out)
	}
	if !strings.Contains(out, "Server.Shutdown") {
		t.Fatalf("expected Server.Shutdown in output, got:\n%s", out)
	}
	t.Logf("\n%s", out)
}

func TestLearnStdlibUpwardCallers(t *testing.T) {
	out, err := LearnStdlib("net/http", "Server.closeIdleConns", 2, "up")
	if err != nil {
		t.Fatalf("LearnStdlib up failed: %v", err)
	}
	if !strings.Contains(out, "direction: `up`") {
		t.Fatalf("expected direction: `up` in output, got:\n%s", out)
	}
	if !strings.Contains(out, "Server.Shutdown") {
		t.Fatalf("expected Server.Shutdown caller in output, got:\n%s", out)
	}
	t.Logf("\n%s", out)
}
