package repo

import (
	"errors"
	"sync"
	"testing"

	"petclinic/domain"
)

func TestMemoryClinicRepoCRUD(t *testing.T) {
	var _ ClinicRepository = (*MemoryClinicRepo)(nil)

	r := NewMemoryClinicRepo()
	o, _ := domain.NewOwner("o1", "Alice", "alice@example.com")
	if err := r.SaveOwner(o); err != nil {
		t.Fatalf("SaveOwner: %v", err)
	}
	gotO, err := r.GetOwner("o1")
	if err != nil || gotO.Name != "Alice" {
		t.Fatalf("GetOwner: %+v err=%v", gotO, err)
	}
	if _, err := r.GetOwner("missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing owner, got %v", err)
	}

	p, _ := domain.NewPet("p1", "o1", "Rex", "dog")
	if err := r.SavePet(p); err != nil {
		t.Fatalf("SavePet: %v", err)
	}
	gotP, err := r.GetPet("p1")
	if err != nil || gotP.Name != "Rex" {
		t.Fatalf("GetPet: %+v err=%v", gotP, err)
	}
	if _, err := r.GetPet("missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing pet, got %v", err)
	}
}

func TestMemoryClinicRepoConcurrency(t *testing.T) {
	r := NewMemoryClinicRepo()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, _ := domain.NewVisit("v", "p1", "Checkup", 5000)
			_ = r.SaveVisit(v)
			_ = r.ListVisitsByPet("p1")
		}()
	}
	wg.Wait()

	if got := len(r.ListVisitsByPet("p1")); got != 16 {
		t.Fatalf("expected 16 visits, got %d", got)
	}
}
