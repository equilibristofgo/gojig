package starbuzz

// Beverage is an interface representing a beverage with a description and cost.
type Beverage interface {
	Description() string
	Cost() int
}

// Espresso implements the Beverage interface for an espresso drink.
type Espresso struct{}

func NewEspresso() Beverage {
	return &Espresso{}
}

func (e *Espresso) Description() string {
	return "Espresso"
}

func (e *Espresso) Cost() int {
	return 199
}

// HouseBlend implements the Beverage interface for a house blend drink.
type HouseBlend struct{}

func NewHouseBlend() Beverage {
	return &HouseBlend{}
}

func (hb *HouseBlend) Description() string {
	return "House Blend"
}

func (hb *HouseBlend) Cost() int {
	return 89
}

// Milk is a decorator that adds milk to a beverage.
type Milk struct {
	beverage Beverage
}

func NewMilk(b Beverage) Beverage {
	return &Milk{beverage: b}
}

func (m *Milk) Description() string {
	return m.beverage.Description() + ", Milk"
}

func (m *Milk) Cost() int {
	return m.beverage.Cost() + 20
}

// Mocha is a decorator that adds mocha to a beverage.
type Mocha struct {
	beverage Beverage
}

func NewMocha(b Beverage) Beverage {
	return &Mocha{beverage: b}
}

func (m *Mocha) Description() string {
	return m.beverage.Description() + ", Mocha"
}

func (m *Mocha) Cost() int {
	return m.beverage.Cost() + 30
}

// Whip is a decorator that adds whip to a beverage.
type Whip struct {
	beverage Beverage
}

func NewWhip(b Beverage) Beverage {
	return &Whip{beverage: b}
}

func (w *Whip) Description() string {
	return w.beverage.Description() + ", Whip"
}

func (w *Whip) Cost() int {
	return w.beverage.Cost() + 15
}
