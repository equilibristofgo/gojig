package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckMissingInterfaceMethods(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "iface_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	goMod := `module testiface

go 1.22
`
	if err := os.WriteFile(filepath.Join(tempDir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}

	code := `package testiface

type TaskRepository interface {
	Save(id string, title string) error
	FindByID(id string) (string, error)
	Delete(id string) error
}

type MemoryTaskRepo struct {
	tasks map[string]string
}

func (r *MemoryTaskRepo) Save(id string, title string) error {
	return nil
}

func (r *MemoryTaskRepo) FindByID(id string) (string, error) {
	return "", nil
}
`
	if err := os.WriteFile(filepath.Join(tempDir, "repo.go"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}

	missing, err := CheckMissingInterfaceMethods(context.Background(), tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(missing) != 1 {
		t.Fatalf("expected 1 missing method, got %d", len(missing))
	}

	m := missing[0]
	if m.MethodName != "Delete" {
		t.Errorf("expected missing method Delete, got %s", m.MethodName)
	}
	if m.ConcreteTypeName != "MemoryTaskRepo" {
		t.Errorf("expected concrete type MemoryTaskRepo, got %s", m.ConcreteTypeName)
	}
	if !strings.Contains(m.StubCode, "func (m *MemoryTaskRepo) Delete(id string) error") {
		t.Errorf("unexpected stub code:\n%s", m.StubCode)
	}
	t.Logf("✓ Verified missing interface method stub:\n%s", m.StubCode)
}

