package repo

import (
	"fmt"
	"sync"

	"petclinic/domain"
)

// ClinicRepository defines persistence ports for the Pet Clinic.
type ClinicRepository interface {
	SaveOwner(o domain.Owner) error
	GetOwner(id string) (domain.Owner, error)
	SavePet(p domain.Pet) error
	GetPet(id string) (domain.Pet, error)
	SaveVisit(v domain.Visit) error
	ListVisitsByPet(petID string) []domain.Visit
}

// MemoryClinicRepo is a thread-safe in-memory implementation of ClinicRepository.
type MemoryClinicRepo struct {
	mu     sync.RWMutex
	owners map[string]domain.Owner
	pets   map[string]domain.Pet
	visits map[string][]domain.Visit
}

// NewMemoryClinicRepo creates a new instance of MemoryClinicRepo.
func NewMemoryClinicRepo() *MemoryClinicRepo {
	return &MemoryClinicRepo{
		owners: make(map[string]domain.Owner),
		pets:   make(map[string]domain.Pet),
		visits: make(map[string][]domain.Visit),
	}
}

// SaveOwner saves or updates an owner in the repository.
func (r *MemoryClinicRepo) SaveOwner(o domain.Owner) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.owners[o.ID] = o
	return nil
}

// GetOwner retrieves an owner by ID from the repository.
func (r *MemoryClinicRepo) GetOwner(id string) (domain.Owner, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	o, exists := r.owners[id]
	if !exists {
		return domain.Owner{}, fmt.Errorf("owner not found: %w", domain.ErrNotFound)
	}
	return o, nil
}

// SavePet saves or updates a pet in the repository.
func (r *MemoryClinicRepo) SavePet(p domain.Pet) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pets[p.ID] = p
	return nil
}

// GetPet retrieves a pet by ID from the repository.
func (r *MemoryClinicRepo) GetPet(id string) (domain.Pet, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, exists := r.pets[id]
	if !exists {
		return domain.Pet{}, fmt.Errorf("pet not found: %w", domain.ErrNotFound)
	}
	return p, nil
}

// SaveVisit saves a visit in the repository.
func (r *MemoryClinicRepo) SaveVisit(v domain.Visit) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.visits[v.PetID] = append(r.visits[v.PetID], v)
	return nil
}

// ListVisitsByPet lists all visits for a given pet ID.
func (r *MemoryClinicRepo) ListVisitsByPet(petID string) []domain.Visit {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.visits[petID]
}
