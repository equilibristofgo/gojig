package agent_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/equilibristofgo/gojig/internal/agent"
)

func TestDiscoverTopologicalPackages(t *testing.T) {
	rootDir, err := filepath.Abs("../../sandboxes/04_clean_arch")
	if err != nil {
		t.Fatalf("failed to resolve path: %v", err)
	}

	pkgs, err := agent.DiscoverTopologicalPackages(rootDir)
	if err != nil {
		t.Fatalf("DiscoverTopologicalPackages failed: %v", err)
	}

	if len(pkgs) != 3 {
		t.Fatalf("expected 3 packages in 04_clean_arch, got %d", len(pkgs))
	}

	// Verify exact topological order: domain -> repo -> service
	expectedOrder := []string{"domain", "repo", "service"}
	for i, exp := range expectedOrder {
		if pkgs[i].Name != exp {
			t.Errorf("position %d: expected package '%s', got '%s'", i, exp, pkgs[i].Name)
		}
	}

	// Verify exported skeleton extraction
	repoSkeleton := agent.ExtractExportedPackageSkeleton(pkgs[1])
	t.Logf("✓ Topological Order: %s -> %s -> %s\nExported Skeleton of 'repo':\n%s",
		pkgs[0].Name, pkgs[1].Name, pkgs[2].Name, repoSkeleton)

	if !strings.Contains(repoSkeleton, "type ProductRepository interface") {
		t.Errorf("expected ProductRepository interface in exported skeleton")
	}
	if !strings.Contains(repoSkeleton, "func NewMemoryProductRepo() *MemoryProductRepo") {
		t.Errorf("expected NewMemoryProductRepo signature in exported skeleton")
	}
	if strings.Contains(repoSkeleton, "r.mu.Lock()") {
		t.Errorf("expected method body to be omitted from exported skeleton")
	}
}

func TestRunGoVetCatchesCopyLocks(t *testing.T) {
	tmpDir := t.TempDir()
	code := `package vettest

import "sync"

type SafeBox struct {
	mu sync.Mutex
	v  int
}

func BadByValue(b SafeBox) int {
	return b.v
}
`
	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module vettest\n\ngo 1.22\n"), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "box.go"), []byte(code), 0644)

	ok, report := agent.RunGoVet(context.Background(), tmpDir)
	if ok {
		t.Fatalf("expected go vet to fail on copylocks, but it passed")
	}
	if !strings.Contains(report, "lock") {
		t.Errorf("expected copylocks warning in report, got: %s", report)
	}
	t.Logf("✓ go vet caught copylocks design flaw:\n%s", report)
}
