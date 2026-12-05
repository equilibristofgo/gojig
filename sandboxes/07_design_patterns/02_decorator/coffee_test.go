package starbuzz

import "testing"

func TestAddCondiments(t *testing.T) {
	tests := []struct {
		name     string
		beverage Beverage
		expected string
	}{
		{"Espresso", NewEspresso(), "Espresso"},
		{"House Blend", NewHouseBlend(), "House Blend"},
		{"Espresso with Milk", NewMilk(NewEspresso()), "Espresso, Milk"},
		{"House Blend with Double Mocha and Whip", NewWhip(NewMocha(NewMocha(NewHouseBlend()))), "House Blend, Mocha, Mocha, Whip"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.beverage.Description(); got != tt.expected {
				t.Errorf("Description() = %q; want %q", got, tt.expected)
			}
		})
	}
}

func TestCondimentCost(t *testing.T) {
	tests := []struct {
		name     string
		beverage Beverage
		expected int
	}{
		{"Espresso", NewEspresso(), 199},
		{"House Blend", NewHouseBlend(), 89},
		{"Espresso with Milk", NewMilk(NewEspresso()), 219},
		{"House Blend with Double Mocha and Whip", NewWhip(NewMocha(NewMocha(NewHouseBlend()))), 164},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.beverage.Cost(); got != tt.expected {
				t.Errorf("Cost() = %d; want %d", got, tt.expected)
			}
		})
	}
}
