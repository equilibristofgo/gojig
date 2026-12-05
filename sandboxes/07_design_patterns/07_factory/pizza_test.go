package pizzastore

import (
	"errors"
	"testing"
)

func TestUnknownKindPizzaOrder(t *testing.T) {
	tests := []struct {
		name     string
		factory  PizzaFactory
		kind     string
		expected error
	}{
		{
			name:     "unknown kind in NY store",
			factory:  &NYPizzaFactory{},
			kind:     "unknown",
			expected: errors.New("unknown pizza"),
		},
		{
			name:     "unknown kind in Chicago store",
			factory:  &ChicagoPizzaFactory{},
			kind:     "unknown",
			expected: errors.New("unknown pizza"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewPizzaStore(tt.factory)
			_, err := store.OrderPizza(tt.kind)
			if err == nil {
				t.Errorf("Expected error for unknown pizza, got nil")
			} else if err.Error() != tt.expected.Error() {
				t.Errorf("Expected error '%s', but got '%s'", tt.expected, err)
			}
		})
	}
}
