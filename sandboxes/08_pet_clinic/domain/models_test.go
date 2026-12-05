package domain

import "testing"

func TestDomainConstructorsAndValidation(t *testing.T) {
	// Existing test cases remain unchanged
	o, err := NewOwner("o1", "Alice", "alice@example.com")
	if err != nil || o.ID != "o1" || o.Name != "Alice" {
		t.Fatalf("NewOwner valid failed: %+v err=%v", o, err)
	}
	if _, err := NewOwner("", "Alice", "alice@example.com"); err == nil {
		t.Fatalf("expected error for empty owner ID")
	}
	if _, err := NewOwner("o1", "", "alice@example.com"); err == nil {
		t.Fatalf("expected error for empty owner Name")
	}

	p, err := NewPet("p1", "o1", "Rex", "dog")
	if err != nil || p.Name != "Rex" || p.Species != "dog" {
		t.Fatalf("NewPet valid failed: %+v err=%v", p, err)
	}
	if _, err := NewPet("p1", "", "Rex", "dog"); err == nil {
		t.Fatalf("expected error for empty pet OwnerID")
	}
	if _, err := NewPet("p1", "o1", "", "dog"); err == nil {
		t.Fatalf("expected error for empty pet Name")
	}

	v, err := NewVisit("v1", "p1", "Annual checkup", 5000)
	if err != nil || v.TotalCents != 5000 {
		t.Fatalf("NewVisit valid failed: %+v err=%v", v, err)
	}
	if _, err := NewVisit("v2", "p1", "Free follow-up", 0); err != nil {
		t.Fatalf("NewVisit with 0 cents should be allowed: err=%v", err)
	}
	if _, err := NewVisit("v1", "p1", "Annual checkup", -10); err == nil {
		t.Fatalf("expected error for negative visit cost")
	}
	if _, err := NewVisit("v1", "", "Annual checkup", 100); err == nil {
		t.Fatalf("expected error for empty visit PetID")
	}

	// New test cases for the new features
	t.Run("NewOwner with empty Email", func(t *testing.T) {
		_, err := NewOwner("o1", "Alice", "")
		if err == nil {
			t.Fatalf("expected error for empty owner Email")
		}
	})

	t.Run("NewPet with empty Species", func(t *testing.T) {
		_, err := NewPet("p1", "o1", "Rex", "")
		if err == nil {
			t.Fatalf("expected error for empty pet Species")
		}
	})

	t.Run("NewVisit with zero cents", func(t *testing.T) {
		v, err := NewVisit("v1", "p1", "Free follow-up", 0)
		if err != nil {
			t.Fatalf("unexpected error for zero visit cost: %v", err)
		}
		if v.TotalCents != 0 {
			t.Fatalf("expected TotalCents to be 0, got %d", v.TotalCents)
		}
	})
}
