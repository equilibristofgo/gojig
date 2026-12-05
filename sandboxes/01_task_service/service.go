package baseproject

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
