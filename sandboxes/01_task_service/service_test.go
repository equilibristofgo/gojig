package baseproject

import (
	"errors"
	"fmt"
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

	if _, err := svc.GetTask("missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("expected ErrTaskNotFound, got %v", err)
	}
}

func TestCreateTaskEmptyTitle(t *testing.T) {
	svc := NewMemoryTaskService()

	_, err := svc.CreateTask("")
	if !errors.Is(err, ErrEmptyTitle) {
		t.Errorf("expected ErrEmptyTitle, got %v", err)
	}
}

func TestListAndCompleteTasks(t *testing.T) {
	svc := NewMemoryTaskService()

	t1, err := svc.CreateTask("Write docs")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := svc.CreateTask("Run tests"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	all := svc.ListTasks()
	if len(all) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(all))
	}

	if err := svc.CompleteTask(t1.ID); err != nil {
		t.Fatalf("unexpected error completing task: %v", err)
	}
	got, err := svc.GetTask(t1.ID)
	if err != nil {
		t.Fatalf("unexpected error retrieving task: %v", err)
	}
	if !got.Completed {
		t.Errorf("expected task %s to be completed", t1.ID)
	}

	if err := svc.CompleteTask("unknown"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("expected ErrTaskNotFound, got %v", err)
	}
}

func ExampleNewMemoryTaskService() {
	svc := NewMemoryTaskService()
	task, err := svc.CreateTask("Ship living docs")
	if err != nil {
		panic(err)
	}
	_ = svc.CompleteTask(task.ID)
	fmt.Println(task.Title, task.Completed)
	// Output: Ship living docs true
}
