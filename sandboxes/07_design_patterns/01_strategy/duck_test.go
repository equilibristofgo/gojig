package simuduck

import (
	"testing"
)

func TestDuckFlyAndQuack(t *testing.T) {
	tests := []struct {
		name          string
		kind          string
		expectedFly   string
		expectedQuack string
	}{
		{"Mallard Duck", "mallard", "flying with wings", "quack"},
		{"Rubber Duck", "rubber", "cannot fly", "squeak"},
		{"Decoy Duck", "decoy", "cannot fly", "mute"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d *Duck
			switch tt.kind {
			case "mallard":
				d = NewMallardDuck("Duck")
			case "rubber":
				d = NewRubberDuck("Duck")
			case "decoy":
				d = NewDecoyDuck("Duck")
			default:
				t.Fatalf("Unknown duck kind: %s", tt.kind)
			}

			flyResult := d.Fly()
			quackResult := d.Quack()

			if flyResult != tt.expectedFly {
				t.Errorf("Fly() = %q, want %q", flyResult, tt.expectedFly)
			}
			if quackResult != tt.expectedQuack {
				t.Errorf("Quack() = %q, want %q", quackResult, tt.expectedQuack)
			}
		})
	}
}
