package inventory

import (
	"fmt"
	"sync"

	"onlinestore/domain"
)

// StockManager tracks and reserves product stock safely across goroutines.
type StockManager struct {
	mu    sync.Mutex
	stock map[string]int
}

var _ = domain.ErrOutOfStock

// NewStockManager creates a new StockManager with initial stock levels.
func NewStockManager(initial map[string]int) *StockManager {
	return &StockManager{
		stock: initial,
	}
}

// Reserve attempts to reserve a quantity of a product by SKU.
func (s *StockManager) Reserve(sku string, qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if qty <= 0 {
		return fmt.Errorf("%w: invalid quantity", domain.ErrInvalidOrder)
	}

	if s.stock[sku] < qty {
		return fmt.Errorf("%w: not enough stock", domain.ErrOutOfStock)
	}

	s.stock[sku] -= qty
	return nil
}

// Release releases a previously reserved quantity of a product by SKU.
func (s *StockManager) Release(sku string, qty int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if qty <= 0 {
		return
	}

	if s.stock[sku]+qty > 0 {
		s.stock[sku] += qty
	}
}

// Available returns the current available quantity of a product by SKU.
func (s *StockManager) Available(sku string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.stock[sku]
}
