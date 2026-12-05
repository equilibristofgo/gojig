package service

import (
	"errors"
	"testing"

	"petclinic/domain"
	"petclinic/pricing"
	"petclinic/repo"
)

type spyObserver struct {
	visits []domain.Visit
}

func (s *spyObserver) OnVisitCompleted(v domain.Visit) {
	s.visits = append(s.visits, v)
}

func TestClinicServiceCheckInAndBill(t *testing.T) {
	r := repo.NewMemoryClinicRepo()
	svc := NewClinicService(r)
	audit := &spyObserver{}
	svc.AddObserver(audit)

	if err := svc.RegisterOwner("o1", "Alice", "alice@example.com"); err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	if err := svc.RegisterPet("p1", "o1", "Rex", "dog"); err != nil {
		t.Fatalf("RegisterPet: %v", err)
	}

	treatment := pricing.NewLabWork(pricing.NewVaccination(&pricing.BaseConsultation{BaseCents: 5000}))
	visit, err := svc.CheckInAndBill("v1", "p1", treatment, pricing.VIPBilling)
	if err != nil {
		t.Fatalf("CheckInAndBill: %v", err)
	}
	if visit.TotalCents != 8800 || visit.Description != "Consultation, Vaccination, LabWork" {
		t.Fatalf("unexpected billed visit: %+v", visit)
	}
	if len(audit.visits) != 1 || audit.visits[0].ID != "v1" {
		t.Fatalf("expected observer to receive visit v1, got %+v", audit.visits)
	}
	if hist := svc.PetHistory("p1"); len(hist) != 1 {
		t.Fatalf("expected 1 visit in history, got %d", len(hist))
	}
}

func TestClinicServiceValidationAndNotFoundErrors(t *testing.T) {
	r := repo.NewMemoryClinicRepo()
	svc := NewClinicService(r)

	if err := svc.RegisterOwner("", "Alice", "a@b.com"); !errors.Is(err, domain.ErrInvalidOwner) {
		t.Fatalf("expected ErrInvalidOwner, got %v", err)
	}
	if err := svc.RegisterPet("p1", "missing_owner", "Rex", "dog"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown owner, got %v", err)
	}
	tmt := &pricing.BaseConsultation{BaseCents: 5000}
	if _, err := svc.CheckInAndBill("v1", "missing_pet", tmt, pricing.StandardBilling); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown pet, got %v", err)
	}
}
