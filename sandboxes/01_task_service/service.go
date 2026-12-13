package baseproject

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	// ErrTaskNotFound is returned when no task exists for the requested ID.
	ErrTaskNotFound = errors.New("task not found")
	// ErrEmptyTitle is returned when CreateTask receives an empty title.
	ErrEmptyTitle = errors.New("title cannot be empty")
)

// TaskService defines the contract for creating, retrieving, listing, and completing tasks.
type TaskService interface {
	CreateTask(title string) (*Task, error)
	GetTask(id string) (*Task, error)
	ListTasks() []*Task
	CompleteTask(id string) error
}

// MemoryTaskService is an in-memory, RWMutex-synchronized implementation of TaskService.
type MemoryTaskService struct {
	mu     sync.RWMutex
	tasks  map[string]*Task
	nextID int
}

// NewMemoryTaskService creates an initialized, empty MemoryTaskService.
func NewMemoryTaskService() *MemoryTaskService {
	return &MemoryTaskService{
		tasks:  make(map[string]*Task),
		nextID: 1,
	}
}

// CreateTask creates and stores a new incomplete Task with a sequential ID.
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

// GetTask returns the Task for id, or ErrTaskNotFound if it does not exist.
func (s *MemoryTaskService) GetTask(id string) (*Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	task, exists := s.tasks[id]
	if !exists {
		return nil, ErrTaskNotFound
	}
	return task, nil
}

// ListTasks returns all stored tasks in non-deterministic map iteration order.
func (s *MemoryTaskService) ListTasks() []*Task {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := make([]*Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		list = append(list, task)
	}
	return list
}

// CompleteTask marks the task identified by id as completed, or returns ErrTaskNotFound.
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
