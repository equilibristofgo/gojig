package menutree

import (
	"reflect"
	"testing"
)

func TestMenuCompositeTree(t *testing.T) {
	var _ MenuComponent = (*MenuItem)(nil)
	var _ MenuComponent = (*Menu)(nil)

	desserts := NewMenu("Desserts")
	desserts.Add(&MenuItem{Title: "Apple Pie", Price: 350})
	desserts.Add(&MenuItem{Title: "Ice Cream", Price: 250})

	dinner := NewMenu("Dinner")
	dinner.Add(&MenuItem{Title: "Pasta", Price: 1200})
	dinner.Add(desserts)

	if got := desserts.TotalPrice(); got != 600 {
		t.Fatalf("desserts.TotalPrice() = %d, want 600", got)
	}
	if got := dinner.TotalPrice(); got != 1800 {
		t.Fatalf("dinner.TotalPrice() = %d, want 1800", got)
	}

	wantNames := []string{"Dinner", "Pasta", "Desserts", "Apple Pie", "Ice Cream"}
	if got := dinner.ListNames(); !reflect.DeepEqual(got, wantNames) {
		t.Fatalf("dinner.ListNames() = %v, want %v", got, wantNames)
	}
}

