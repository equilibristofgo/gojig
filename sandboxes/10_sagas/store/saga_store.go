package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

// ErrSagaNotFound is returned when no persisted saga exists for an order ID.
var ErrSagaNotFound = errors.New("saga not found")

// SagaStatus represents the lifecycle state of a distributed order saga.
type SagaStatus string

const (
	// StatusPending indicates the saga has been created and is awaiting microservice events.
	StatusPending SagaStatus = "PENDING"
	// StatusCompleted indicates both inventory reservation and payment succeeded.
	StatusCompleted SagaStatus = "COMPLETED"
	// StatusCompensated indicates payment failed and inventory reservation was rolled back.
	StatusCompensated SagaStatus = "COMPENSATED"
)

// SagaState holds the persisted snapshot of an order saga execution.
type SagaState struct {
	OrderID     string     `json:"order_id"`
	SKU         string     `json:"sku"`
	Quantity    int        `json:"quantity"`
	AmountCents int64      `json:"amount_cents"`
	Status      SagaStatus `json:"status"`
	LastStep    string     `json:"last_step"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// SagaStore defines the persistence contract for saga executions (backed by SQL or memory).
type SagaStore interface {
	Upsert(ctx context.Context, state SagaState) error
	Get(ctx context.Context, orderID string) (SagaState, error)
}

// MemorySagaStore is an RWMutex-protected in-memory implementation of SagaStore.
type MemorySagaStore struct {
	mu    sync.RWMutex
	items map[string]SagaState
}

// NewMemorySagaStore returns an empty MemorySagaStore.
func NewMemorySagaStore() *MemorySagaStore {
	return &MemorySagaStore{items: make(map[string]SagaState)}
}

// Upsert saves or updates a saga execution state in memory.
func (s *MemorySagaStore) Upsert(_ context.Context, state SagaState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state.UpdatedAt = time.Now().UTC()
	s.items[state.OrderID] = state
	return nil
}

// Get retrieves the saga state for orderID or returns ErrSagaNotFound.
func (s *MemorySagaStore) Get(_ context.Context, orderID string) (SagaState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.items[orderID]
	if !ok {
		return SagaState{}, ErrSagaNotFound
	}
	return st, nil
}

// SQLSagaStore persists SagaState rows via parameterized database/sql statements matching sql/queries.sql.
type SQLSagaStore struct {
	db *sql.DB
}

// NewSQLSagaStore wraps a *sql.DB connection pool.
func NewSQLSagaStore(db *sql.DB) *SQLSagaStore {
	return &SQLSagaStore{db: db}
}

// Upsert inserts or updates a saga execution row using parameterized placeholders.
func (s *SQLSagaStore) Upsert(ctx context.Context, state SagaState) error {
	const q = `INSERT INTO saga_executions (order_id, sku, quantity, amount_cents, status, last_step, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (order_id) DO UPDATE
SET status = EXCLUDED.status, last_step = EXCLUDED.last_step, updated_at = EXCLUDED.updated_at`
	_, err := s.db.ExecContext(ctx, q, state.OrderID, state.SKU, state.Quantity, state.AmountCents, string(state.Status), state.LastStep, time.Now().UTC())
	return err
}

// Get fetches a single saga execution row with explicit columns and translates sql.ErrNoRows to ErrSagaNotFound.
func (s *SQLSagaStore) Get(ctx context.Context, orderID string) (SagaState, error) {
	const q = `SELECT order_id, sku, quantity, amount_cents, status, last_step, updated_at FROM saga_executions WHERE order_id = $1`
	rows, err := s.db.QueryContext(ctx, q, orderID)
	if err != nil {
		return SagaState{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return SagaState{}, err
		}
		return SagaState{}, ErrSagaNotFound
	}
	var st SagaState
	var statusStr string
	if err := rows.Scan(&st.OrderID, &st.SKU, &st.Quantity, &st.AmountCents, &statusStr, &st.LastStep, &st.UpdatedAt); err != nil {
		return SagaState{}, err
	}
	st.Status = SagaStatus(statusStr)
	return st, nil
}
