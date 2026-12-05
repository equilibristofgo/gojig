package baseproject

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
