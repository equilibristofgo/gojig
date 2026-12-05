package simuduck

import (
	"testing"
)

func TestNewTurboDuck(t *testing.T) {
	t.Run("NewTurboDuck should create a duck with rocket-powered flying and squeaking", func(t *testing.T) {
		d := NewTurboDuck("TurboDuck")

		flyResult := d.Fly()
		quackResult := d.Quack()

		if flyResult != "flying with rocket power" {
			t.Errorf("Fly() = %q, want %q", flyResult, "flying with rocket power")
		}
		if quackResult != "squeak" {
			t.Errorf("Quack() = %q, want %q", quackResult, "squeak")
		}
	})

	t.Run("NewTurboDuck should have correct display information", func(t *testing.T) {
		d := NewTurboDuck("TurboDuck")

		displayResult := d.Display()

		expectedDisplay := "TurboDuck (flying with rocket power)"
		if displayResult != expectedDisplay {
			t.Errorf("Display() = %q, want %q", displayResult, expectedDisplay)
		}
	})

	t.Run("NewTurboDuck should allow setting new flying behavior", func(t *testing.T) {
		d := NewTurboDuck("TurboDuck")

		newFlyBehavior := func() string { return "flying with wings" }
		d.SetFlyBehavior(newFlyBehavior)

		flyResult := d.Fly()

		if flyResult != "flying with wings" {
			t.Errorf("Fly() after setting new behavior = %q, want %q", flyResult, "flying with wings")
		}
	})

	t.Run("NewTurboDuck should allow setting new quacking behavior", func(t *testing.T) {
		d := NewTurboDuck("TurboDuck")

		newQuackBehavior := func() string { return "quack" }
		d.SetQuackBehavior(newQuackBehavior)

		quackResult := d.Quack()

		if quackResult != "quack" {
			t.Errorf("Quack() after setting new behavior = %q, want %q", quackResult, "quack")
		}
	})

	// <<<<<<< SEARCH
	// Add new test functions here
	// >>>>>>> REPLACE
}
