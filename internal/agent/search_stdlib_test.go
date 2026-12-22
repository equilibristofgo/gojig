package agent

import (
	"strings"
	"testing"
)

func TestSearchStdlibChannels(t *testing.T) {
	out, err := SearchStdlib("channels", 5)
	if err != nil {
		t.Fatalf("SearchStdlib failed: %v", err)
	}
	if !strings.Contains(out, "runtime") || !strings.Contains(out, "chan") {
		t.Fatalf("expected runtime channel hits, got:\n%s", out)
	}
	if !strings.Contains(out, "vscode://file") {
		t.Fatalf("expected vscode://file links, got:\n%s", out)
	}
	t.Logf("\n%s", out)
}
