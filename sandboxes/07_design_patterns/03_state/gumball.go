package gumball

// State interface defines methods that all states must implement.
type State interface {
	InsertQuarter(g *GumballMachine) string
	EjectQuarter(g *GumballMachine) string
	TurnCrank(g *GumballMachine) string
	Name() string
}

// NoQuarterState represents the state when no quarter is inserted.
type NoQuarterState struct{}

func (nqs *NoQuarterState) InsertQuarter(g *GumballMachine) string {
	g.State = &HasQuarterState{}
	return "You inserted a quarter."
}

func (nqs *NoQuarterState) EjectQuarter(g *GumballMachine) string {
	return "You haven't inserted a quarter."
}

func (nqs *NoQuarterState) TurnCrank(g *GumballMachine) string {
	return "You turned, but there's no quarter."
}

func (nqs *NoQuarterState) Name() string {
	return "no_quarter"
}

// HasQuarterState represents the state when a quarter is inserted.
type HasQuarterState struct{}

func (hqs *HasQuarterState) InsertQuarter(g *GumballMachine) string {
	return "You can't insert another quarter."
}

func (hqs *HasQuarterState) EjectQuarter(g *GumballMachine) string {
	g.State = &NoQuarterState{}
	return "Quarter returned."
}

func (hqs *HasQuarterState) TurnCrank(g *GumballMachine) string {
	if g.Count > 0 {
		g.Count--
		if g.Count == 0 {
			g.State = &SoldOutState{}
		} else {
			g.State = &NoQuarterState{}
		}
		return "A gumball comes rolling out the slot."
	}
	g.State = &SoldOutState{}
	return "Oops, out of gumballs!"
}

func (hqs *HasQuarterState) Name() string {
	return "has_quarter"
}

// SoldOutState represents the state when the machine is sold out.
type SoldOutState struct{}

func (sos *SoldOutState) InsertQuarter(g *GumballMachine) string {
	return "You can't insert a quarter, the machine is sold out."
}

func (sos *SoldOutState) EjectQuarter(g *GumballMachine) string {
	return "You can't eject, you haven't inserted a quarter yet."
}

func (sos *SoldOutState) TurnCrank(g *GumballMachine) string {
	return "You turned, but there are no gumballs."
}

func (sos *SoldOutState) Name() string {
	return "sold_out"
}

// GumballMachine represents a gumball vending machine.
type GumballMachine struct {
	State State
	Count int
}

// NewGumballMachine initializes a machine with the given gumball count.
func NewGumballMachine(count int) *GumballMachine {
	var state State
	if count > 0 {
		state = &NoQuarterState{}
	} else {
		state = &SoldOutState{}
	}
	return &GumballMachine{
		State: state,
		Count: count,
	}
}

// CurrentState returns the current state name.
func (g *GumballMachine) CurrentState() string {
	return g.State.Name()
}

// InsertQuarter delegates quarter insertion to the current state.
func (g *GumballMachine) InsertQuarter() string {
	return g.State.InsertQuarter(g)
}

// EjectQuarter delegates quarter ejection to the current state.
func (g *GumballMachine) EjectQuarter() string {
	return g.State.EjectQuarter(g)
}

// TurnCrank delegates crank turning to the current state.
func (g *GumballMachine) TurnCrank() string {
	return g.State.TurnCrank(g)
}
