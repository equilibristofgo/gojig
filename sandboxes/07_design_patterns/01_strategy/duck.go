package simuduck

// FlyBehavior interface defines the contract for different flying behaviors.
type FlyBehavior func() string

// QuackBehavior interface defines the contract for different quacking behaviors.
type QuackBehavior func() string

// Duck represents a duck in the SimUDuck pond simulator.
type Duck struct {
	Name          string
	FlyBehavior   FlyBehavior
	QuackBehavior QuackBehavior
}

// Display returns the duck's display name.
func (d *Duck) Display() string {
	flyResult := d.Fly()
	if flyResult == "" {
		flyResult = "no fly"
	}
	return d.Name + " (" + flyResult + ")"
}

// Fly returns the duck's flying behavior.
func (d *Duck) Fly() string {
	return d.FlyBehavior()
}

// Quack returns the duck's quacking behavior.
func (d *Duck) Quack() string {
	return d.QuackBehavior()
}

// FlyWithWings implements the FlyBehavior interface.
func FlyWithWings() string {
	return "flying with wings"
}

// FlyNoWay implements the FlyBehavior interface.
func FlyNoWay() string {
	return "cannot fly"
}

// FlyRocketPowered implements the FlyBehavior interface.
func FlyRocketPowered() string {
	return "flying with rocket power"
}

// QuackSound implements the QuackBehavior interface.
func QuackSound() string {
	return "quack"
}

// Squeak implements the QuackBehavior interface.
func Squeak() string {
	return "squeak"
}

// MuteQuack implements the QuackBehavior interface.
func MuteQuack() string {
	return "mute"
}

// NewMallardDuck creates a new Mallard Duck.
func NewMallardDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   FlyWithWings,
		QuackBehavior: QuackSound,
	}
}

// NewRubberDuck creates a new Rubber Duck.
func NewRubberDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   FlyNoWay,
		QuackBehavior: Squeak,
	}
}

// NewDecoyDuck creates a new Decoy Duck.
func NewDecoyDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   FlyNoWay,
		QuackBehavior: MuteQuack,
	}
}

// NewModelDuck creates a new Model Duck.
func NewModelDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   FlyNoWay,
		QuackBehavior: QuackSound,
	}
}

// NewJetDuck creates a new Jet Duck.
func NewJetDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   FlyRocketPowered,
		QuackBehavior: QuackSound,
	}
}

// SetFlyBehavior sets the duck's flying behavior.
func (d *Duck) SetFlyBehavior(fb FlyBehavior) {
	d.FlyBehavior = fb
}

// SetQuackBehavior sets the duck's quacking behavior.
func (d *Duck) SetQuackBehavior(qb QuackBehavior) {
	d.QuackBehavior = qb
}

// NewTurboDuck creates a new Turbo Duck.
func NewTurboDuck(name string) *Duck {
	return &Duck{
		Name:          name,
		FlyBehavior:   FlyRocketPowered,
		QuackBehavior: Squeak,
	}
}
