package repo

import (
	"sync"

	"github.com/equilibristofgo/gojig/sandboxes/04_clean_arch/domain"
)

type ProductRepository interface {
	Save(p *domain.Product) error
	FindByID(id string) (*domain.Product, error)
}

type MemoryProductRepo struct {
	mu       sync.RWMutex
	products map[string]*domain.Product
}

func NewMemoryProductRepo() *MemoryProductRepo {
	return &MemoryProductRepo{
		products: make(map[string]*domain.Product),
	}
}

func (r *MemoryProductRepo) Save(p *domain.Product) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.products[p.ID] = p
	return nil
}

func (r *MemoryProductRepo) FindByID(id string) (*domain.Product, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.products[id]
	if !ok {
		return nil, domain.ErrProductNotFound
	}
	return p, nil
}
