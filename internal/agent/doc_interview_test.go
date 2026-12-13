package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocInterviewAndAntoraFlow(t *testing.T) {
	dir := t.TempDir()

	modelGo := `package baseproject

import "time"

// Task represents an item.
type Task struct {
	ID        string
	Title     string
	Completed bool
	CreatedAt time.Time
}
`
	serviceGo := `package baseproject

import (
	"errors"
	"sync"
)

var (
	ErrTaskNotFound = errors.New("task not found")
	ErrEmptyTitle   = errors.New("title cannot be empty")
)

type TaskService interface {
	CreateTask(title string) (*Task, error)
	ListTasks() []*Task
}

type MemoryTaskService struct {
	mu    sync.RWMutex
	tasks map[string]*Task
}

func NewMemoryTaskService() *MemoryTaskService {
	return &MemoryTaskService{tasks: make(map[string]*Task)}
}

func (s *MemoryTaskService) CreateTask(title string) (*Task, error) {
	if title == "" {
		return nil, ErrEmptyTitle
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	task := &Task{ID: "task-1", Title: title}
	s.tasks[task.ID] = task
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
`
	testGo := `package baseproject

import "testing"

func TestCreate(t *testing.T) {
	svc := NewMemoryTaskService()
	_, _ = svc.CreateTask("hi")
}
`
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte(modelGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(serviceGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service_test.go"), []byte(testGo), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. NextDocSlice discovers package, traits, and targeted questions.
	next, err := NextDocSlice(dir)
	if err != nil {
		t.Fatalf("NextDocSlice failed: %v", err)
	}
	if next.Status != "interview_ready" || next.Slice == nil {
		t.Fatalf("expected interview_ready with slice, got %+v", next)
	}
	if next.Slice.SliceID != "pkg:baseproject" {
		t.Fatalf("unexpected slice_id: %s", next.Slice.SliceID)
	}

	traitCats := map[string]bool{}
	for _, tr := range next.Slice.Traits {
		traitCats[tr.Category] = true
	}
	for _, want := range []string{"interface", "errors", "concurrency", "aliasing", "nondeterminism", "testing"} {
		if !traitCats[want] {
			t.Errorf("expected trait category %q, got traits: %+v", want, next.Slice.Traits)
		}
	}
	if len(next.Slice.Questions) < 4 {
		t.Errorf("expected at least 4 targeted questions, got %d", len(next.Slice.Questions))
	}

	// 2. Dead-symbol check rejects hallucinated symbol.
	_, err = CommitDocSlice(dir, DocAnswer{
		SliceID: next.Slice.SliceID,
		ASTHash: next.Slice.ASTHash,
		Summary: "Supports `DeleteTask()` on `MemoryTaskService`.",
	}, true)
	if err == nil || !strings.Contains(err.Error(), "DeleteTask") {
		t.Fatalf("expected dead-symbol rejection for DeleteTask, got: %v", err)
	}

	// 3. Valid commit succeeds and renders Antora tree.
	out, err := CommitDocSlice(dir, DocAnswer{
		SliceID: next.Slice.SliceID,
		ASTHash: next.Slice.ASTHash,
		Summary: "In-memory task service implementing `TaskService` via `NewMemoryTaskService()`.",
		Answers: map[string]string{
			"errors":              "`CreateTask` returns `ErrEmptyTitle` on empty input; `ErrTaskNotFound` signals missing IDs.",
			"concurrency_caveats": "`MemoryTaskService` uses `sync.RWMutex`, but `ListTasks` returns live `*Task` pointers in non-deterministic map order.",
		},
		UsageExample: "svc := NewMemoryTaskService()\ntask, _ := svc.CreateTask(\"Buy milk\")",
	}, true)
	if err != nil {
		t.Fatalf("CommitDocSlice failed: %v", err)
	}
	if !strings.Contains(out, "docs/antora.yml") {
		t.Errorf("expected Antora files in commit output, got: %s", out)
	}

	pageBytes, err := os.ReadFile(filepath.Join(dir, "docs", "modules", "ROOT", "pages", "baseproject.adoc"))
	if err != nil {
		t.Fatalf("read page adoc: %v", err)
	}
	pageStr := string(pageBytes)
	if !strings.Contains(pageStr, "include::partial$baseproject-facts.adoc[]") {
		t.Errorf("expected partial include in page, got:\n%s", pageStr)
	}
	if !strings.Contains(pageStr, ":gojig-ast-hash: "+next.Slice.ASTHash) {
		t.Errorf("expected ast hash attribute in page, got:\n%s", pageStr)
	}

	// 4. Subsequent NextDocSlice reports up_to_date.
	after, err := NextDocSlice(dir)
	if err != nil {
		t.Fatalf("NextDocSlice after commit failed: %v", err)
	}
	if after.Status != "up_to_date" {
		t.Fatalf("expected up_to_date, got %+v", after)
	}

	// 5. Editing source code marks slice stale automatically.
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte(modelGo+"\n// Priority comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale, err := NextDocSlice(dir)
	if err != nil {
		t.Fatalf("NextDocSlice after edit failed: %v", err)
	}
	if stale.Status != "interview_ready" || stale.Slice == nil || stale.Slice.Status != "stale" {
		t.Fatalf("expected stale slice after edit, got %+v", stale)
	}
}
