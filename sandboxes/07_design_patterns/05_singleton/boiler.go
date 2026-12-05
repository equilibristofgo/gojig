package boiler

import (
	"sync"
)

// ChocolateBoiler controls the chocolate boiling vat.
type ChocolateBoiler struct {
	mu     sync.Mutex
	empty  bool
	boiled bool
}

var (
	once     sync.Once
	instance *ChocolateBoiler
)

// GetBoiler returns the single ChocolateBoiler instance.
func GetBoiler() *ChocolateBoiler {
	once.Do(func() {
		instance = &ChocolateBoiler{empty: true, boiled: false}
	})
	return instance
}

// IsEmpty reports whether the boiler is empty.
func (b *ChocolateBoiler) IsEmpty() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.empty
}

// IsBoiled reports whether the mixture has been boiled.
func (b *ChocolateBoiler) IsBoiled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.boiled
}

// Fill fills the boiler with chocolate when empty.
func (b *ChocolateBoiler) Fill() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.empty {
		return
	}
	b.empty = false
	b.boiled = false
}

// Boil boils the chocolate in the boiler when full and unboiled.
func (b *ChocolateBoiler) Boil() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.empty || b.boiled {
		return
	}
	b.boiled = true
}

// Drain drains the boiler when full and boiled.
func (b *ChocolateBoiler) Drain() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.empty || !b.boiled {
		return
	}
	b.empty = true
}
