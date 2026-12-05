package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

var (
	ErrUserNotFound = errors.New("user not found")
	ErrInvalidEmail = errors.New("invalid email format")
)

type User struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Age       int       `json:"age"`
	CreatedAt time.Time `json:"created_at"`
	Priority  string    `json:"priority"` // Added Priority field
}

type UserStore interface {
	Create(user *User) error
	Get(id string) (*User, error)
	List() []*User
}

type MemoryUserStore struct {
	mu    sync.RWMutex
	users map[string]*User
}

func NewMemoryUserStore() *MemoryUserStore {
	return &MemoryUserStore{
		users: make(map[string]*User),
	}
}

func (s *MemoryUserStore) Create(user *User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user.Email == "" {
		return ErrInvalidEmail
	}
	if user.Age < 18 {
		return errors.New("age must be at least 18")
	}
	if user.Priority != "low" && user.Priority != "medium" && user.Priority != "high" {
		return errors.New("invalid priority level")
	}
	s.users[user.ID] = user
	return nil
}

func (s *MemoryUserStore) Get(id string) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (s *MemoryUserStore) List() []*User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := make([]*User, 0, len(s.users))
	for _, u := range s.users {
		res = append(res, u)
	}
	return res
}

func (s *MemoryUserStore) FilterByPriority(priority string) ([]*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var filtered []*User
	for _, u := range s.users {
		if u.Priority == priority {
			filtered = append(filtered, u)
		}
	}
	return filtered, nil
}

type Server struct {
	store  UserStore
	router *http.ServeMux
}

func NewServer(store UserStore) *Server {
	s := &Server{
		store:  store,
		router: http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.router.HandleFunc("GET /users", s.handleListUsers)
	s.router.HandleFunc("POST /users", s.handleCreateUser)
	s.router.HandleFunc("GET /users/", s.handleGetUser)
	s.router.HandleFunc("GET /users/priority/", s.handleFilterByPriority) // Added route for filtering by priority
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users := s.store.List()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var u User
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if u.ID == "" {
		u.ID = "usr-1"
	}
	u.CreatedAt = time.Now()

	if err := s.store.Create(&u); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(u)
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Path[len("/users/"):]
	u, err := s.store.Get(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(u)
}

func (s *Server) handleFilterByPriority(w http.ResponseWriter, r *http.Request) {
	priority := r.URL.Query().Get("priority")
	if priority == "" {
		http.Error(w, "missing priority parameter", http.StatusBadRequest)
		return
	}

	filteredUsers, err := s.store.FilterByPriority(priority)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")