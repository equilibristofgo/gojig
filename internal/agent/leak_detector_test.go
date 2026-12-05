package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasConcurrentConstructs(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "concur_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	syncFile := `package dummy

func SyncAdd(a, b int) int {
	return a + b
}
`
	if err := os.WriteFile(filepath.Join(tempDir, "sync.go"), []byte(syncFile), 0644); err != nil {
		t.Fatal(err)
	}

	if HasConcurrentConstructs(tempDir) {
		t.Errorf("expected no concurrent constructs in sync.go")
	}

	asyncFile := `package dummy

func AsyncRun() {
	ch := make(chan int)
	go func() {
		ch <- 42
	}()
}
`
	if err := os.WriteFile(filepath.Join(tempDir, "async.go"), []byte(asyncFile), 0644); err != nil {
		t.Fatal(err)
	}

	if !HasConcurrentConstructs(tempDir) {
		t.Errorf("expected concurrent constructs detected in async.go")
	}
	t.Logf("✓ Concurrency detector accurately differentiated sync vs async packages.")
}

