package boiler

import (
	"sync"
	"testing"
)

func TestGetBoilerConcurrentSingleton(t *testing.T) {
	const workers = 32
	results := make([]*ChocolateBoiler, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			results[idx] = GetBoiler()
		}(i)
	}
	wg.Wait()

	first := results[0]
	if first == nil {
		t.Fatalf("expected non-nil ChocolateBoiler")
	}
	for i, b := range results {
		if b != first {
			t.Fatalf("worker %d got different instance %p != %p", i, b, first)
		}
	}

	// Verify Fill -> Boil -> Drain lifecycle
	if !first.IsEmpty() || first.IsBoiled() {
		t.Fatalf("expected initial boiler empty=true boiled=false")
	}
	first.Boil() // cannot boil when empty
	if first.IsBoiled() {
		t.Fatalf("empty boiler must not boil")
	}
	first.Fill()
	if first.IsEmpty() || first.IsBoiled() {
		t.Fatalf("after Fill: expected empty=false boiled=false")
	}
	first.Drain() // cannot drain before boiling
	if first.IsEmpty() {
		t.Fatalf("unboiled boiler must not drain")
	}
	first.Boil()
	if first.IsEmpty() || !first.IsBoiled() {
		t.Fatalf("after Boil: expected empty=false boiled=true")
	}
	first.Fill() // cannot refill when not empty
	if !first.IsBoiled() {
		t.Fatalf("refill on full boiler must be ignored")
	}
	first.Drain()
	if !first.IsEmpty() {
		t.Fatalf("after Drain: expected empty=true")
	}
}
