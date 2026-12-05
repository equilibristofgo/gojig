package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSSAAndAlignmentAnalyzers(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ssa_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	goMod := `module testssa

go 1.22
`
	if err := os.WriteFile(filepath.Join(tempDir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}

	code := `package testssa

// BadAlignment has 16 bytes wasted in padding on 64-bit systems
type BadAlignment struct {
	A bool    // 1 byte + 7 padding
	B float64 // 8 bytes
	C bool    // 1 byte + 7 padding
}

func TriggerNilDereference(p *BadAlignment) float64 {
	if p == nil {
		return p.B // guaranteed nil dereference!
	}
	return p.B
}
`
	if err := os.WriteFile(filepath.Join(tempDir, "code.go"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := RunSSAAndAlignmentAnalyzers(context.Background(), tempDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 1. Verify Nilness caught nil dereference
	if len(res.NilnessIssues) == 0 {
		t.Errorf("expected nilness analyzer to detect nil pointer dereference, but found none")
	} else {
		t.Logf("✓ Nilness caught: %v", res.NilnessIssues)
		found := false
		for _, issue := range res.NilnessIssues {
			if strings.Contains(issue, "nil dereference in field selection") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected issue mentioning 'nil dereference', got: %v", res.NilnessIssues)
		}
	}

	// 2. Verify Fieldalignment caught suboptimal struct layout
	if len(res.FieldAligns) == 0 {
		t.Errorf("expected fieldalignment analyzer to detect padding, but found none")
	} else {
		t.Logf("✓ Fieldalignment caught: %v", res.FieldAligns)
		found := false
		for _, fa := range res.FieldAligns {
			if strings.Contains(fa, "optimal size is 16") || strings.Contains(fa, "waste of") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected issue mentioning struct reduction, got: %v", res.FieldAligns)
		}
	}
}
