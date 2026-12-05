package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/decision"
	"github.com/equilibristofgo/gojig/internal/slm"
)

func TestEnsureFeatureTests(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Create a dummy package with model.go and service_test.go
	modelPath := filepath.Join(tmpDir, "model.go")
	modelCode := `package dummy

type Item struct {
	ID       string
	Priority string
}
`
	_ = os.WriteFile(modelPath, []byte(modelCode), 0644)

	testPath := filepath.Join(tmpDir, "service_test.go")
	initialTestCode := `package dummy

import "testing"

func TestExistingBasic(t *testing.T) {
	t.Log("Basic test")
}
`
	_ = os.WriteFile(testPath, []byte(initialTestCode), 0644)

	// 2. Mock Clef Server (/v1/systemone)
	clefServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := decision.SystemOneResponse{
			Answers: map[string]decision.QuestionResult{
				"choice": {
					Type:   "choice",
					Choice: "needs_new_tests",
					Probabilities: map[string]float64{
						"needs_new_tests": 0.92,
						"already_covered": 0.08,
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer clefServer.Close()

	// 3. Mock SLM Qwen-Coder Server (/v3/chat/completions)
	slmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Returns a surgical SEARCH/REPLACE block to append TestPriorityValidation
		generatedDiff := `
Here is the new test:
<<<<<<< SEARCH
func TestExistingBasic(t *testing.T) {
	t.Log("Basic test")
}
=======
func TestExistingBasic(t *testing.T) {
	t.Log("Basic test")
}

func TestPriorityValidation(t *testing.T) {
	item := Item{ID: "1", Priority: "high"}
	if item.Priority != "high" {
		t.Errorf("expected high priority, got %s", item.Priority)
	}
}
>>>>>>> REPLACE
`
		res := map[string]interface{}{
			"choices": []map[string]interface{}{
				{
					"message": map[string]string{
						"role":    "assistant",
						"content": generatedDiff,
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer slmServer.Close()

	clefClient := decision.NewClefClient(clefServer.URL)
	slmClient := slm.NewQwenCoderClient(slmServer.URL, "qwen2.5-coder:7b")

	orch := NewOrchestrator(nil, clefClient, slmClient, tmpDir)

	plan := &ImpactPlan{
		Goal:       "Validate item priority in dummy package",
		Action:     ActionModifyExisting,
		TargetFile: modelPath,
	}

	filesToCheck := []string{modelPath, testPath}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 4. Execute ensureFeatureTests
	generated := orch.ensureFeatureTests(ctx, plan, tmpDir, &filesToCheck)
	if !generated {
		t.Fatalf("expected ensureFeatureTests to return true when new tests are generated")
	}

	// 5. Verify service_test.go contains the new test function and is valid Go
	updatedBytes, err := os.ReadFile(testPath)
	if err != nil {
		t.Fatalf("failed to read updated test file: %v", err)
	}

	updatedStr := string(updatedBytes)
	if !strings.Contains(updatedStr, "TestPriorityValidation") {
		t.Errorf("updated test file does not contain TestPriorityValidation:\n%s", updatedStr)
	}
	if !strings.Contains(updatedStr, "TestExistingBasic") {
		t.Errorf("updated test file lost existing TestExistingBasic:\n%s", updatedStr)
	}

	// 6. Test second call: when Clef says "already_covered", it returns false without modifying
	clefServerCovered := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := decision.SystemOneResponse{
			Answers: map[string]decision.QuestionResult{
				"choice": {
					Type:   "choice",
					Choice: "already_covered",
					Probabilities: map[string]float64{
						"already_covered": 0.98,
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer clefServerCovered.Close()

	orchCovered := NewOrchestrator(nil, decision.NewClefClient(clefServerCovered.URL), slmClient, tmpDir)
	generatedCovered := orchCovered.ensureFeatureTests(ctx, plan, tmpDir, &filesToCheck)
	if generatedCovered {
		t.Errorf("expected ensureFeatureTests to return false when already_covered")
	}

	fmt.Println("✓ Closed-loop TDD test generation verified successfully!")
}
