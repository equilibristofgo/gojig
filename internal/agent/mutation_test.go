package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunMutationTesting_KilledPasses(t *testing.T) {
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "gremlins")
	script := `#!/bin/sh
cat <<'EOF'
Starting...
Gathering coverage... done in 100ms

Mutation testing completed in 50ms
Killed: 3, Lived: 0, Not covered: 1
Timed out: 0, Not viable: 0, Skipped: 0
Test efficacy: 100.00%
Mutator coverage: 75.00%
EOF
exit 0
`
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ok, summary := RunMutationTesting(context.Background(), t.TempDir())
	if !ok {
		t.Fatalf("expected ok=true when Lived=0, got false with:\n%s", summary)
	}
	if !strings.Contains(summary, "Test efficacy: 100.00%") {
		t.Fatalf("expected efficacy summary, got %q", summary)
	}
}

func TestRunMutationTesting_LivedFailsWithPrescriptivePrompt(t *testing.T) {
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "gremlins")
	script := `#!/bin/sh
cat <<'EOF'
Starting...
Gathering coverage... done in 100ms
       LIVED CONDITIONALS_NEGATION at notifier.go:38:15
--- a/notifier.go
+++ b/notifier.go
-	if recipient == "" {
+	if recipient != "" {

Mutation testing completed in 50ms
Killed: 1, Lived: 1, Not covered: 0
Timed out: 0, Not viable: 0, Skipped: 0
Test efficacy: 50.00%
Mutator coverage: 100.00%
EOF
exit 0
`
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ok, report := RunMutationTesting(context.Background(), t.TempDir())
	if ok {
		t.Fatalf("expected ok=false when Lived=1, got true")
	}
	if !strings.Contains(report, "LIVED CONDITIONALS_NEGATION") || !strings.Contains(report, "*_test.go") {
		t.Fatalf("expected surviving mutant details and test guidance, got:\n%s", report)
	}
}

