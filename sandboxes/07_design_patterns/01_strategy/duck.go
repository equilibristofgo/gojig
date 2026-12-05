package simuduck

import "fmt"

// FlyBehavior defines the interface for different flying behaviors.
type FlyBehavior func() string

// QuackBehavior defines the interface for different quacking behaviors.
type QuackBehavior func() string

// Duck represents a duck in the SimUDuck pond simulator.
type Duck struct {
	Name          string
	FlyBehavior   FlyBehavior
	QuackBehavior QuackBehavior
}

// NewTurboDuck creates a new TurboDuck with specific behaviors.
func NewTurboDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   func() string { return "flying with rocket power" },
		QuackBehavior: func() string { return "squeak" },
	}
}

// Fly executes the current flying behavior.
func (d *Duck) Fly() string {
	return d.FlyBehavior()
}

// Quack executes the current quacking behavior.
func (d *Duck) Quack() string {
	return d.QuackBehavior()
}

// Display returns the display information of the duck.
func (d *Duck) Display() string {
	return fmt.Sprintf("%s (%s)", d.Name, d.FlyBehavior())
}

// SetFlyBehavior sets a new flying behavior for the duck.
func (d *Duck) SetFlyBehavior(fb FlyBehavior) {
	d.FlyBehavior = fb
}

// SetQuackBehavior sets a new quacking behavior for the duck.
func (d *Duck) SetQuackBehavior(qb QuackBehavior) {
	d.QuackBehavior = qb
}
