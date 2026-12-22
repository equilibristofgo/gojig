package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecuteDeterministicRename(t *testing.T) {
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls not installed in PATH")
	}
	tempDir, err := os.MkdirTemp("", "rename_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	goMod := `module renametest

go 1.22
`
	if err := os.WriteFile(filepath.Join(tempDir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}

	modelCode := `package renametest

type OldUser struct {
	Name string
}
`
	modelPath := filepath.Join(tempDir, "model.go")
	if err := os.WriteFile(modelPath, []byte(modelCode), 0644); err != nil {
		t.Fatal(err)
	}

	serviceCode := `package renametest

func PrintUser(u *OldUser) string {
	return u.Name
}
`
	servicePath := filepath.Join(tempDir, "service.go")
	if err := os.WriteFile(servicePath, []byte(serviceCode), 0644); err != nil {
		t.Fatal(err)
	}

	modified, err := ExecuteDeterministicRename(context.Background(), tempDir, modelPath, "OldUser", "NewUser")
	if err != nil {
		t.Fatalf("rename failed: %v", err)
	}

	if len(modified) == 0 {
		t.Errorf("expected modified files from gopls rename, got 0")
	}

	// Verify both files updated
	mBytes, _ := os.ReadFile(modelPath)
	if !strings.Contains(string(mBytes), "type NewUser struct") {
		t.Errorf("model.go not renamed properly:\n%s", string(mBytes))
	}

	sBytes, _ := os.ReadFile(servicePath)
	if !strings.Contains(string(sBytes), "func PrintUser(u *NewUser)") {
		t.Errorf("service.go not renamed across package:\n%s", string(sBytes))
	}

	t.Logf("✓ gopls rename succeeded across %d files in 0 tokens!", len(modified))
}

