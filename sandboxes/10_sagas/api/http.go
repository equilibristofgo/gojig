package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/saga"
	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/store"
)

// Server exposes the OpenAPI-defined HTTP endpoints backed by OrderSagaOrchestrator.
type Server struct {
	orch   *saga.OrderSagaOrchestrator
	router *http.ServeMux
}

// NewServer constructs an HTTP Server matching openapi.yaml paths.
func NewServer(orch *saga.OrderSagaOrchestrator) *Server {
	s := &Server{
		orch:   orch,
		router: http.NewServeMux(),
	}
	s.router.HandleFunc("POST /sagas/orders", s.handleStartOrder)
	s.router.HandleFunc("GET /sagas/orders/", s.handleGetOrder)
	return s
}

// ServeHTTP dispatches HTTP requests to the configured routes.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

func (s *Server) handleStartOrder(w http.ResponseWriter, r *http.Request) {
	var req saga.OrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	state, err := s.orch.StartOrder(r.Context(), req)
	if err != nil {
		if errors.Is(err, saga.ErrInvalidOrderRequest) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(state)
}

func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/sagas/orders/")
	state, err := s.orch.GetOrder(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrSagaNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(state)
}
