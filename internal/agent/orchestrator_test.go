package agent_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/agent"
	"github.com/equilibristofgo/gojig/internal/decision"
	"github.com/equilibristofgo/gojig/internal/lsp"
	"github.com/equilibristofgo/gojig/internal/slm"
)

// resetBaseProject restores model.go, service.go, and service_test.go to initial state
func resetBaseProject(t *testing.T, workspaceDir string) {
	t.Helper()

	modelContent := `package baseproject

import "time"

// Task represents an item in the task management service.
type Task struct {
	ID        string    ` + "`json:\"id\"`" + `
	Title     string    ` + "`json:\"title\"`" + `
	Completed bool      ` + "`json:\"completed\"`" + `
	CreatedAt time.Time ` + "`json:\"created_at\"`" + `
}
`

	serviceContent := `package baseproject

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrTaskNotFound = errors.New("task not found")
	ErrEmptyTitle   = errors.New("title cannot be empty")
)

type TaskService interface {
	CreateTask(title string) (*Task, error)
	GetTask(id string) (*Task, error)
	ListTasks() []*Task
	CompleteTask(id string) error
}

type MemoryTaskService struct {
	mu     sync.RWMutex
	tasks  map[string]*Task
	nextID int
}

func NewMemoryTaskService() *MemoryTaskService {
	return &MemoryTaskService{
		tasks:  make(map[string]*Task),
		nextID: 1,
	}
}

func (s *MemoryTaskService) CreateTask(title string) (*Task, error) {
	if title == "" {
		return nil, ErrEmptyTitle
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id := fmt.Sprintf("task-%d", s.nextID)
	s.nextID++

	task := &Task{
		ID:        id,
		Title:     title,
		Completed: false,
		CreatedAt: time.Now(),
	}
	s.tasks[id] = task
	return task, nil
}

func (s *MemoryTaskService) GetTask(id string) (*Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	task, exists := s.tasks[id]
	if !exists {
		return nil, ErrTaskNotFound
	}
	return task, nil
}

func (s *MemoryTaskService) ListTasks() []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := make([]*Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		list = append(list, task)
	}
	return list
}

func (s *MemoryTaskService) CompleteTask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, exists := s.tasks[id]
	if !exists {
		return ErrTaskNotFound
	}
	task.Completed = true
	return nil
}
`

	testContent := `package baseproject

import (
	"testing"
)

func TestCreateAndGetTask(t *testing.T) {
	svc := NewMemoryTaskService()

	task, err := svc.CreateTask("Buy groceries")
	if err != nil {
		t.Fatalf("unexpected error creating task: %v", err)
	}

	if task.Title != "Buy groceries" {
		t.Errorf("expected title 'Buy groceries', got %s", task.Title)
	}

	retrieved, err := svc.GetTask(task.ID)
	if err != nil {
		t.Fatalf("unexpected error retrieving task: %v", err)
	}

	if retrieved.ID != task.ID {
		t.Errorf("expected id %s, got %s", task.ID, retrieved.ID)
	}
}

func TestCreateTaskEmptyTitle(t *testing.T) {
	svc := NewMemoryTaskService()

	_, err := svc.CreateTask("")
	if err != ErrEmptyTitle {
		t.Errorf("expected ErrEmptyTitle, got %v", err)
	}
}
`

	baseDir := filepath.Join(workspaceDir, "base_project")
	_ = os.WriteFile(filepath.Join(baseDir, "model.go"), []byte(modelContent), 0644)
	_ = os.WriteFile(filepath.Join(baseDir, "service.go"), []byte(serviceContent), 0644)
	_ = os.WriteFile(filepath.Join(baseDir, "service_test.go"), []byte(testContent), 0644)
}

func setupOrchestrator(t *testing.T) (*agent.Orchestrator, context.Context, func()) {
	t.Helper()

	// Check if local AI services (Clef & OVMS) are reachable before running live workflow
	client := &http.Client{Timeout: 1 * time.Second}
	if resp, err := client.Get("http://localhost:8080/health"); err != nil || resp.StatusCode != http.StatusOK {
		t.Skip("skipping live integration test: Clef-Server (port 8080) is offline")
	}
	if resp, err := client.Get("http://localhost:8000/v3/models"); err != nil || resp.StatusCode != http.StatusOK {
		t.Skip("skipping live integration test: OVMS Qwen-Coder (port 8000) is offline")
	}

	workspaceDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("failed to resolve workspace root: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)

	mcpClient, err := lsp.StartGoplsMCP(ctx)
	if err != nil {
		t.Fatalf("failed to start gopls MCP: %v", err)
	}

	clefClient := decision.NewClefClient("http://localhost:8080/v1/systemone")
	slmClient := slm.NewQwenCoderClient("http://localhost:8000/v3/chat/completions", "qwen2.5-coder:7b")

	orchestrator := agent.NewOrchestrator(mcpClient, clefClient, slmClient, workspaceDir)

	cleanup := func() {
		mcpClient.Close()
		cancel()
	}

	return orchestrator, ctx, cleanup
}

func TestStepByStepWorkflow(t *testing.T) {
	workspaceDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("failed to resolve workspace root: %v", err)
	}
	resetBaseProject(t, workspaceDir)

	orch, ctx, cleanup := setupOrchestrator(t)
	defer cleanup()

	goal := "Add a Priority field (low, medium, high) to Task, validate it, and filter by priority in ListTasks."

	// -----------------------------------------------------------------------
	// STEP 1: Phase 1 - Plan Impact (Read-Only)
	// -----------------------------------------------------------------------
	t.Run("Phase 1: Plan Impact Analysis", func(t *testing.T) {
		t.Log("===> Running Phase 1 (Clef Decision + gopls AST references)...")
		plan, err := orch.PlanImpact(ctx, goal)
		if err != nil {
			t.Fatalf("PlanImpact failed: %v", err)
		}

		t.Logf("✓ Target Symbol: %s", plan.TargetSymbol)
		t.Logf("✓ Clef Probabilities: %+v", plan.SymbolProbabilities)
		t.Logf("✓ Initial File to Edit: %s", plan.FirstFileToEdit)
		t.Logf("✓ Plan Summary: %s", plan.Summary)

		if plan.TargetSymbol != "Task" {
			t.Errorf("expected TargetSymbol 'Task', got '%s'", plan.TargetSymbol)
		}
		if plan.FirstFileToEdit != "model.go" {
			t.Errorf("expected FirstFileToEdit 'model.go', got '%s'", plan.FirstFileToEdit)
		}
	})

	// -----------------------------------------------------------------------
	// STEP 2: Phase 2 - Apply Feature (Code Generation)
	// -----------------------------------------------------------------------
	var plan *agent.ImpactPlan
	t.Run("Phase 2: Apply Feature with Qwen-Coder", func(t *testing.T) {
		var err error
		plan, err = orch.PlanImpact(ctx, goal)
		if err != nil {
			t.Fatalf("PlanImpact failed: %v", err)
		}

		t.Log("===> Running Phase 2 (Qwen Coder generating Go code)...")
		if err := orch.ApplyFeature(ctx, plan); err != nil {
			t.Fatalf("ApplyFeature failed: %v", err)
		}

		// Verify model.go has Priority field
		modelBytes, _ := os.ReadFile(plan.ModelFile)
		if !strings.Contains(string(modelBytes), "Priority") {
			t.Errorf("model.go does not contain 'Priority' field")
		} else {
			t.Log("✓ model.go successfully updated with 'Priority'")
		}

		// Verify service.go has validation and Priority handling
		serviceBytes, _ := os.ReadFile(plan.ServiceFile)
		if !strings.Contains(string(serviceBytes), "Priority") && !strings.Contains(string(serviceBytes), "priority") {
			t.Errorf("service.go does not contain Priority handling")
		} else {
			t.Log("✓ service.go successfully updated with Priority handling")
		}
	})

	// -----------------------------------------------------------------------
	// STEP 3: Phase 3 - Verify & Auto-fix (Compiler Diagnostics Loop)
	// -----------------------------------------------------------------------
	t.Run("Phase 3: Verify and Auto-fix via gopls Diagnostics", func(t *testing.T) {
		t.Log("===> Running Phase 3 (gopls diagnostics + Clef decision + auto-fix)...")
		clean, report, err := orch.VerifyAndAutofix(ctx, plan)
		if err != nil {
			t.Fatalf("VerifyAndAutofix error: %v", err)
		}

		t.Logf("✓ Diagnostics Clean Status: %v", clean)
		t.Logf("✓ Verification Report: %s", report)

		if !clean {
			t.Fatalf("expected workspace to be clean after autofix, got: %s", report)
		}

		// Run go test on the base_project to confirm 100% test pass
		cmd := exec.Command("go", "test", "-v", "./sandboxes/01_task_service")
		cmd.Dir = workspaceDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go test failed: %v\nOutput:\n%s", err, string(out))
		}
		t.Logf("✓ Go Tests Execution:\n%s", strings.TrimSpace(string(out)))
	})
}
