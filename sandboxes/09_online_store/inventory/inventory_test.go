package inventory

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"onlinestore/domain"
)

func TestStockManagerReserveAndRelease(t *testing.T) {
	sm := NewStockManager(map[string]int{"SKU-1": 5})
	if got := sm.Available("SKU-1"); got != 5 {
		t.Fatalf("Available = %d, want 5", got)
	}
	if err := sm.Reserve("SKU-1", 0); !errors.Is(err, domain.ErrInvalidOrder) {
		t.Fatalf("expected ErrInvalidOrder for qty=0, got %v", err)
	}
	if err := sm.Reserve("SKU-1", 3); err != nil {
		t.Fatalf("Reserve(3) failed: %v", err)
	}
	if got := sm.Available("SKU-1"); got != 2 {
		t.Fatalf("after Reserve(3) Available = %d, want 2", got)
	}
	if err := sm.Reserve("SKU-1", 3); !errors.Is(err, domain.ErrOutOfStock) {
		t.Fatalf("expected ErrOutOfStock when requesting 3 with 2 left, got %v", err)
	}
	sm.Release("SKU-1", 2)
	if got := sm.Available("SKU-1"); got != 4 {
		t.Fatalf("after Release(2) Available = %d, want 4", got)
	}
}

func TestStockManagerConcurrentNoOverselling(t *testing.T) {
	sm := NewStockManager(map[string]int{"LIMITED": 5})
	var succeeded atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := sm.Reserve("LIMITED", 1); err == nil {
				succeeded.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := succeeded.Load(); got != 5 {
		t.Fatalf("expected exactly 5 successful reservations, got %d", got)
	}
	if got := sm.Available("LIMITED"); got != 0 {
		t.Fatalf("expected 0 remaining stock, got %d", got)
	}
}
