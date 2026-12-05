package service

import (
	"petclinic/domain"
	"petclinic/pricing"
	"petclinic/repo"
)

// VisitObserver receives notifications whenever a visit is completed.
type VisitObserver interface {
	OnVisitCompleted(v domain.Visit)
}

// ClinicService orchestrates owners, pets, visits, billing, and notifications.
type ClinicService struct {
	repo      repo.ClinicRepository
	observers []VisitObserver
}

// NewClinicService creates a ClinicService backed by the given repository port.
func NewClinicService(r repo.ClinicRepository) *ClinicService {
	return &ClinicService{repo: r}
}

// AddObserver registers a VisitObserver for completed visits.
func (s *ClinicService) AddObserver(o VisitObserver) {
	s.observers = append(s.observers, o)
}

// RegisterOwner validates and persists a new pet owner.
func (s *ClinicService) RegisterOwner(id, name, email string) error {
	o, err := domain.NewOwner(id, name, email)
	if err != nil {
		return err
	}
	return s.repo.SaveOwner(o)
}

// RegisterPet verifies the owner exists, validates the pet, and persists it.
func (s *ClinicService) RegisterPet(id, ownerID, name, species string) error {
	if _, err := s.repo.GetOwner(ownerID); err != nil {
		return err
	}
	p, err := domain.NewPet(id, ownerID, name, species)
	if err != nil {
		return err
	}
	return s.repo.SavePet(p)
}

// CheckInAndBill is a Facade coordinating pet lookup, Decorator+Strategy billing,
// persistence, and Observer notifications.
func (s *ClinicService) CheckInAndBill(visitID, petID string, tmt pricing.Treatment, bill pricing.BillingStrategy) (domain.Visit, error) {
	if _, err := s.repo.GetPet(petID); err != nil {
		return domain.Visit{}, err
	}
	total := bill(tmt.CostCents())
	v, err := domain.NewVisit(visitID, petID, tmt.Description(), total)
	if err != nil {
		return domain.Visit{}, err
	}
	if err := s.repo.SaveVisit(v); err != nil {
		return domain.Visit{}, err
	}
	for _, obs := range s.observers {
		obs.OnVisitCompleted(v)
	}
	return v, nil
}

// PetHistory returns all recorded visits for a pet.
func (s *ClinicService) PetHistory(petID string) []domain.Visit {
	return s.repo.ListVisitsByPet(petID)
}
