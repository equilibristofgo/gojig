package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildSiblingPackageContracts(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module demo\n\ngo 1.24.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "repo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "service"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "repo", "repo.go"), []byte("package repo\n\ntype Store interface {\n\tListVisitsByPet(petID string) []string\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svcFile := filepath.Join(tmp, "service", "svc.go")
	if err := os.WriteFile(svcFile, []byte("package service\n\nimport \"demo/repo\"\n\ntype Svc struct { r repo.Store }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := BuildSiblingPackageContracts(svcFile)
	if !strings.Contains(got, "ListVisitsByPet") {
		t.Fatalf("expected exported method ListVisitsByPet in sibling contracts, got:\n%s", got)
	}
}

func TestStagnationTracker(t *testing.T) {
	st := newStagnationTracker(2)
	if st.Record("compile", "err A") {
		t.Fatalf("first occurrence should not trip breaker")
	}
	if st.Record("compile", "err B") {
		t.Fatalf("different error should reset counter and not trip breaker")
	}
	if !st.Record("compile", "err B") {
		t.Fatalf("second identical consecutive error must trip breaker")
	}
}

func TestBuildSamePackageTestContext(t *testing.T) {
	tmp := t.TempDir()
	svcFile := filepath.Join(tmp, "clinic.go")
	testFile := filepath.Join(tmp, "clinic_test.go")
	if err := os.WriteFile(svcFile, []byte("package service\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testFile, []byte("package service\n\nfunc TestFoo() { _ = PetHistory(\"p1\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := BuildSamePackageTestContext(svcFile, 4096)
	if !strings.Contains(got, "PetHistory") {
		t.Fatalf("expected PetHistory in test context, got:\n%s", got)
	}
}

