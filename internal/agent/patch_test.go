package agent_test

import (
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/equilibristofgo/gojig/internal/agent"
)

func TestParseSearchReplaceBlocks(t *testing.T) {
	sampleDiff := `Here is the patch:
<<<<<<< SEARCH
type Task struct {
	ID string
}
=======
type Task struct {
	ID       string
	Priority string
}
>>>>>>> REPLACE
Done.`

	blocks := agent.ParseSearchReplaceBlocks(sampleDiff)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}

	orig := `package test

type Task struct {
	ID string
}
`
	res, isSurgical, err := agent.ApplyPatchOrFullCode([]byte(orig), sampleDiff)
	if err != nil {
		t.Fatalf("ApplyPatchOrFullCode failed: %v", err)
	}
	if !isSurgical {
		t.Errorf("expected isSurgical=true")
	}

	resStr := string(res)
	if !agent.EqualCode([]byte(resStr), []byte(`package test

type Task struct {
	ID       string
	Priority string
}
`)) {
		t.Errorf("unexpected patched content:\n%s", resStr)
	}
}

func TestParseSearchReplaceBlocksFuzzyWhitespace(t *testing.T) {
	// Original code has TAB characters (Go standard)
	orig := "package test\n\ntype Task struct {\n\tID\tstring\n\tTitle\tstring\n}\n"

	// LLM diff has 4 SPACES instead of tabs and slight indentation variations
	sampleDiff := `
Here is the fix:
<<<<<<< SEARCH
    type Task struct {
        ID   string
        Title string
    }
=======
    type Task struct {
        ID       string
        Title    string
        Priority string
    }
>>>>>>> REPLACE
`

	res, isSurgical, err := agent.ApplyPatchOrFullCode([]byte(orig), sampleDiff)
	if err != nil {
		t.Fatalf("ApplyPatchOrFullCode failed on fuzzy whitespace: %v", err)
	}
	if !isSurgical {
		t.Fatalf("expected isSurgical=true with fuzzy whitespace matching")
	}

	rawExpected := "package test\n\ntype Task struct {\n\tID\tstring\n\tTitle\tstring\n\tPriority\tstring\n}\n"
	expected, _ := format.Source([]byte(rawExpected))
	if !agent.EqualCode(res, expected) {
		t.Errorf("unexpected fuzzy patched content:\n%s\nexpected:\n%s", string(res), string(expected))
	}
}

func TestApplyPatchProtectionOnMismatch(t *testing.T) {
	orig := "package test\n\nfunc Hello() string {\n\treturn \"hi\"\n}\n"
	mismatchedDiff := `
<<<<<<< SEARCH
func NonExistent() int {
    return 42
}
=======
func NonExistent() int {
    return 100
}
>>>>>>> REPLACE
`

	_, isSurgical, err := agent.ApplyPatchOrFullCode([]byte(orig), mismatchedDiff)
	if err == nil {
		t.Fatalf("expected error when search block cannot be found, got nil")
	}
	if isSurgical {
		t.Fatalf("expected isSurgical=false on mismatch")
	}
}

func TestTransactionRollback(t *testing.T) {
	tmpDir := t.TempDir()
	f1 := filepath.Join(tmpDir, "file1.go")
	_ = os.WriteFile(f1, []byte("initial content"), 0644)

	tx := agent.NewTransaction(tmpDir)
	if err := tx.Snapshot(f1); err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}

	// Modify file
	_ = os.WriteFile(f1, []byte("corrupted content"), 0644)

	// Rollback
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}

	restored, _ := os.ReadFile(f1)
	if string(restored) != "initial content" {
		t.Errorf("expected 'initial content', got '%s'", string(restored))
	}
}

func TestApplyPatchAutoImports(t *testing.T) {
	orig := `package test

func Hello() string {
	return "hello"
}
`

	// Diff references 'fmt.Sprintf' and 'time.Now()' without import block
	diffWithMissingImports := `
<<<<<<< SEARCH
func Hello() string {
	return "hello"
}
=======
func Hello() string {
	now := time.Now().Format(time.RFC3339)
	return fmt.Sprintf("hello at %s", now)
}
>>>>>>> REPLACE
`

	res, isSurgical, err := agent.ApplyPatchOrFullCode([]byte(orig), diffWithMissingImports)
	if err != nil {
		t.Fatalf("ApplyPatchOrFullCode failed: %v", err)
	}
	if !isSurgical {
		t.Fatalf("expected isSurgical=true")
	}

	resStr := string(res)
	if !strings.Contains(resStr, `"fmt"`) || !strings.Contains(resStr, `"time"`) {
		t.Errorf("expected goimports to add 'fmt' and 'time' imports automatically. Result:\n%s", resStr)
	}
}

func TestParseUnifiedDiffBlocks(t *testing.T) {
	orig := `package test

func Add(a, b int) int {
	return a + b
}
`
	gitDiff := `diff --git a/math.go b/math.go
index 1234567..89abcdef 100644
--- a/math.go
+++ b/math.go
@@ -3,3 +3,4 @@
 func Add(a, b int) int {
+	println("adding numbers")
 	return a + b
 }
`

	res, isSurgical, err := agent.ApplyPatchOrFullCode([]byte(orig), gitDiff)
	if err != nil {
		t.Fatalf("ApplyPatchOrFullCode with unified diff failed: %v", err)
	}
	if !isSurgical {
		t.Fatalf("expected isSurgical=true for unified diff")
	}

	if !strings.Contains(string(res), `println("adding numbers")`) {
		t.Errorf("expected patched output to contain added line, got:\n%s", string(res))
	}
}

